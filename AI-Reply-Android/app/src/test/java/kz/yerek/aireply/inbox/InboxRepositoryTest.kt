package kz.yerek.aireply.inbox

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.yield
import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant

class InboxRepositoryTest {
    private class MemoryCache : InboxCache {
        val entries = mutableMapOf<InboxCacheKey, InboxSnapshot>()
        override fun load(key: InboxCacheKey) = entries[key]
        override fun save(key: InboxCacheKey, snapshot: InboxSnapshot) { entries[key] = snapshot }
        override fun clear(key: InboxCacheKey) { entries.remove(key) }
    }

    private class Source : InboxDataSource {
        var page: suspend (String, String?) -> InboxPage = { _, _ -> InboxPage(emptyList(), unreadCount = 0) }
        var detail: suspend (String, String) -> NotificationItem = { _, id -> item(id) }
        var reading: suspend (String, String, Boolean) -> InboxReadResult = { _, _, _ -> InboxReadResult(0) }
        val pages = mutableListOf<Pair<String, String?>>()
        val reads = mutableListOf<Triple<String, String, Boolean>>()
        override suspend fun page(accountId: String, limit: Int, cursor: String?): InboxPage {
            pages += accountId to cursor
            return page(accountId, cursor)
        }
        override suspend fun detail(accountId: String, id: String) = detail.invoke(accountId, id)
        override suspend fun read(accountId: String, id: String): InboxReadResult {
            reads += Triple(accountId, id, false)
            return reading(accountId, id, false)
        }
        override suspend fun readAll(accountId: String, throughId: String): InboxReadResult {
            reads += Triple(accountId, throughId, true)
            return reading(accountId, throughId, true)
        }
    }

    @Test fun `pagination deduplicates ids preserves order and uses account-wide unread count`() = runBlocking {
        val source = Source().apply {
            page = { _, cursor -> if (cursor == null) InboxPage(listOf(item("new"), item("middle")), "cursor", 51)
                else InboxPage(listOf(item("middle", read = true), item("old")), null, 50) }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        assertEquals(51, repository.state.value.unreadCount)
        repository.loadMore()
        assertEquals(listOf("new", "middle", "old"), repository.state.value.items.map { it.id })
        assertTrue(repository.state.value.items[1].isRead)
        assertEquals(50, repository.state.value.unreadCount)
        assertNull(repository.state.value.nextCursor)
        assertEquals(listOf("a" to null, "a" to "cursor"), source.pages)
    }

    @Test fun `offline reads persist once across a process restart and replay before refreshing`() = runBlocking {
        val cache = MemoryCache()
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("n1")), unreadCount = 1) }
            reading = { _, _, _ -> throw ApiException(ApiError.Offline) }
        }
        val repository = repository(source, cache)
        repository.selectAccount("a")
        repository.refresh()
        repository.markRead("n1")
        repository.markRead("n1")
        assertEquals(1, source.reads.size)
        assertEquals(1, repository.state.value.pendingReadCount)
        assertTrue(repository.state.value.items.single().isRead)
        assertTrue(repository.state.value.offline)
        assertEquals(0, repository.state.value.unreadCount)

        val restored = repository(source, cache)
        restored.selectAccount("a")
        assertTrue(restored.state.value.items.single().isRead)
        source.reading = { _, _, _ -> InboxReadResult(0) }
        source.page = { _, _ -> InboxPage(listOf(item("n1", read = true)), unreadCount = 0) }
        restored.refresh()
        assertEquals(2, source.reads.size)
        assertEquals(0, restored.state.value.pendingReadCount)
        assertFalse(restored.state.value.offline)
        assertEquals(0, restored.state.value.unreadCount)
    }

    @Test fun `cached history stays usable offline and unavailable is distinct from an expired session`() = runBlocking {
        val source = Source().apply { page = { _, _ -> InboxPage(listOf(item("n1")), unreadCount = 1) } }
        val cache = MemoryCache()
        val repository = repository(source, cache)
        repository.selectAccount("a")
        repository.refresh()
        source.page = { _, _ -> throw ApiException(ApiError.Offline) }
        repository.refresh()
        assertEquals("n1", repository.state.value.items.single().id)
        assertTrue(repository.state.value.offline)
        assertFalse(repository.state.value.needsSignIn)
        source.page = { _, _ -> throw ApiException(ApiError.NotFound, 404) }
        repository.refresh()
        assertTrue(repository.state.value.unavailable)
        assertFalse(repository.state.value.offline)
        source.page = { _, _ -> throw ApiException(ApiError.Unauthorized, 401) }
        repository.refresh()
        assertTrue(repository.state.value.needsSignIn)
        assertEquals(InboxError.SESSION_EXPIRED, repository.state.value.error)
        assertTrue(repository.state.value.items.isEmpty())
        assertTrue(cache.entries.isEmpty())
    }

    @Test fun `late account responses cannot populate another account or recreate a deleted cache`() = runBlocking {
        val response = CompletableDeferred<InboxPage>()
        val source = Source().apply { page = { user, _ -> if (user == "a") response.await()
            else InboxPage(listOf(item("b-message")), unreadCount = 1) } }
        val cache = MemoryCache()
        val repository = repository(source, cache)
        repository.selectAccount("a")
        val old = launch { repository.refresh() }
        yield()
        repository.selectAccount("b")
        repository.refresh() // b is not blocked behind a's old mutex
        response.complete(InboxPage(listOf(item("private-a")), unreadCount = 99))
        old.join()
        assertEquals(listOf("b-message"), repository.state.value.items.map { it.id })
        assertFalse(cache.entries.keys.any { it.accountId == "a" })
    }

    @Test fun `signing out and back into the same account still rejects the previous session response`() = runBlocking {
        val response = CompletableDeferred<InboxPage>()
        val source = Source().apply { page = { _, _ -> response.await() } }
        val repository = repository(source)
        repository.selectAccount("a")
        val old = launch { repository.refresh() }
        yield()
        repository.selectAccount(null)
        repository.selectAccount("a")
        response.complete(InboxPage(listOf(item("stale")), unreadCount = 1))
        old.join()
        assertTrue(repository.state.value.items.isEmpty())
    }

    @Test fun `read all keeps its tapped boundary and a new message stays unread`() = runBlocking {
        val ack = CompletableDeferred<InboxReadResult>()
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("n2"), item("n1")), "older", 25) }
            reading = { _, _, _ -> ack.await() }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        val reading = launch { repository.markAllRead() }
        yield()
        assertEquals(0, repository.state.value.unreadCount)
        assertTrue(repository.state.value.items.all { it.isRead })
        source.page = { _, _ -> InboxPage(listOf(item("n3"), item("n2", read = true), item("n1", read = true)), unreadCount = 1) }
        val refreshing = launch { repository.refresh() }
        ack.complete(InboxReadResult(1))
        reading.join(); refreshing.join()
        assertEquals(listOf(Triple("a", "n2", true)), source.reads)
        assertEquals(1, repository.state.value.unreadCount)
        assertFalse(repository.state.value.items.first().isRead)
        assertEquals(0, repository.state.value.pendingReadCount)
    }

    @Test fun `logout removes cached messages and deferred reads without sending them for next account`() = runBlocking {
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("private-a")), unreadCount = 1) }
            reading = { _, _, _ -> throw ApiException(ApiError.Offline) }
        }
        val cache = MemoryCache()
        val repository = repository(source, cache)
        repository.selectAccount("a")
        repository.refresh()
        repository.markRead("private-a")
        repository.onSignedOut(true)
        assertTrue(cache.entries.isEmpty())
        assertTrue(repository.state.value.items.isEmpty())
        repository.selectAccount("b")
        source.page = { _, _ -> InboxPage(emptyList(), unreadCount = 0) }
        repository.refresh()
        assertEquals(1, source.reads.size)
        assertEquals(0, repository.state.value.pendingReadCount)
    }

    @Test fun `push detail cannot return after the account changes or use an unverified cached link`() = runBlocking {
        val answer = CompletableDeferred<NotificationItem>()
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("n1")), unreadCount = 1) }
            detail = { _, _ -> answer.await() }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        val lookup = async { repository.lookup("n1") }
        yield()
        repository.selectAccount("b")
        answer.complete(item("n1"))
        assertNull(lookup.await())
        source.detail = { _, _ -> throw ApiException(ApiError.NotFound, 404) }
        assertNull(repository.lookup("n1"))
        assertFalse(repository.state.value.unavailable)
    }

    @Test fun `a lost idempotent read response is replayed and cancelled callers leave a durable queue`() = runBlocking {
        val reached = CompletableDeferred<Unit>()
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("n1")), unreadCount = 1) }
            reading = { _, _, _ -> reached.complete(Unit); CompletableDeferred<InboxReadResult>().await() }
        }
        val cache = MemoryCache()
        val repository = repository(source, cache)
        repository.selectAccount("a")
        repository.refresh()
        val reading = launch { repository.markRead("n1") }
        reached.await()
        reading.cancel(); reading.join()
        assertEquals(1, repository.state.value.pendingReadCount)
        source.reading = { _, _, _ -> InboxReadResult(0) }
        source.page = { _, _ -> InboxPage(listOf(item("n1", true)), unreadCount = 0) }
        val restarted = repository(source, cache)
        restarted.selectAccount("a")
        restarted.refresh()
        assertEquals(0, restarted.state.value.pendingReadCount)
        assertEquals(2, source.reads.size)
    }

    @Test fun `concurrent reads are deduplicated while a newly received unread count stays authoritative`() = runBlocking {
        val firstAck = CompletableDeferred<InboxReadResult>()
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("n2"), item("n1")), unreadCount = 2) }
            reading = { _, id, _ -> if (id == "n1") firstAck.await() else InboxReadResult(1) }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        val first = launch { repository.markRead("n1") }
        yield()
        val duplicate = launch { repository.markRead("n1") }
        val second = launch { repository.markRead("n2") }
        yield()
        assertEquals(2, repository.state.value.pendingReadCount)
        firstAck.complete(InboxReadResult(2)) // n2 and one new message remain on the server
        first.join(); duplicate.join(); second.join()
        assertEquals(listOf("n1", "n2"), source.reads.map { it.second })
        assertEquals(1, repository.state.value.unreadCount)
        assertEquals(0, repository.state.value.pendingReadCount)
    }

    @Test fun `a burst of push refreshes during an inflight page makes one more sync`() = runBlocking {
        val response = CompletableDeferred<InboxPage>()
        var calls = 0
        val source = Source().apply {
            page = { _, _ -> if (calls++ == 0) response.await() else InboxPage(listOf(item("new")), unreadCount = 1) }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        val first = launch { repository.refresh() }
        yield()
        repeat(20) { repository.onPush() }
        yield()
        response.complete(InboxPage(emptyList(), unreadCount = 0))
        first.join()
        yield()
        assertEquals(2, calls)
        assertEquals(listOf("new"), repository.state.value.items.map { it.id })
    }

    @Test fun `read all never discards a deferred read for a push outside the loaded page`() = runBlocking {
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("old-visible")), unreadCount = 2) }
            reading = { _, _, _ -> throw ApiException(ApiError.Offline) }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        repository.markRead("new-push")
        repository.markAllRead()
        assertEquals(2, repository.state.value.pendingReadCount)
        source.reading = { _, _, _ -> InboxReadResult(0) }
        source.page = { _, _ -> InboxPage(listOf(item("new-push", true), item("old-visible", true)), unreadCount = 0) }
        repository.refresh()
        assertTrue(source.reads.any { it.second == "new-push" && !it.third })
        assertTrue(source.reads.any { it.second == "old-visible" && it.third })
        assertEquals(0, repository.state.value.pendingReadCount)
    }

    @Test fun `read all uses the boundary captured by the UI before a newer message loads`() = runBlocking {
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("n2"), item("n1")), unreadCount = 2) }
            reading = { _, _, _ -> InboxReadResult(1) }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        val tappedBoundary = repository.state.value.items.first().id
        // A dispatcher has not started the click's coroutine yet; a push gets
        // loaded first. The user's boundary must still be n2, never n3.
        source.page = { _, _ -> InboxPage(listOf(item("n3"), item("n2"), item("n1")), unreadCount = 3) }
        repository.refresh()
        repository.markAllRead(tappedBoundary)
        assertEquals(listOf(Triple("a", "n2", true)), source.reads)
        assertFalse(repository.state.value.items.first().isRead)
        assertTrue(repository.state.value.items.drop(1).all { it.isRead })
        assertEquals(1, repository.state.value.unreadCount)
    }

    @Test fun `a pending read all keeps a newly returned GET record unread even when its POST fails`() = runBlocking {
        val response = CompletableDeferred<InboxPage>()
        val source = Source().apply {
            page = { _, _ -> InboxPage(listOf(item("n2"), item("n1")), unreadCount = 2) }
            reading = { _, _, _ -> throw ApiException(ApiError.Offline) }
        }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        source.page = { _, _ -> response.await() }
        val refreshing = launch { repository.refresh() }
        yield()
        val reading = launch { repository.markAllRead("n2") }
        yield()
        assertEquals(0, repository.state.value.unreadCount)
        response.complete(InboxPage(listOf(item("n3"), item("n2"), item("n1")), unreadCount = 3))
        refreshing.join(); reading.join()
        assertTrue(repository.state.value.offline)
        assertEquals(1, repository.state.value.pendingReadCount)
        assertFalse(repository.state.value.items.first().isRead)
        assertEquals(1, repository.state.value.unreadCount)
        repository.refresh() // A second failed POST must preserve the known new unread.
        assertEquals(1, repository.state.value.unreadCount)
    }

    @Test fun `a removed captured read all boundary never switches to the latest visible message`() = runBlocking {
        val source = Source().apply { page = { _, _ -> InboxPage(listOf(item("n3")), unreadCount = 1) } }
        val repository = repository(source)
        repository.selectAccount("a")
        repository.refresh()
        repository.markAllRead("n2-removed-by-refresh")
        assertTrue(source.reads.isEmpty())
        assertFalse(repository.state.value.items.single().isRead)
        assertEquals(1, repository.state.value.unreadCount)
    }

    @Test fun `a blocked history page never delays the independent push detail lookup`() = runBlocking {
        val response = CompletableDeferred<InboxPage>()
        val source = Source().apply { page = { _, _ -> response.await() } }
        val repository = repository(source)
        repository.selectAccount("a")
        val refreshing = launch { repository.refresh() }
        yield()
        val verified = withTimeout(1000) { repository.lookup("push-n1") }
        assertEquals("push-n1", verified?.id)
        response.complete(InboxPage(emptyList(), unreadCount = 0))
        refreshing.join()
    }

    @Test fun `confirmed opt out removes marketing from memory and disk despite stale page detail and offline refresh`() = runBlocking {
        val offer = item("offer")
        val plain = item("plain").copy(category = "system")
        val original = InboxPage(listOf(offer, item("seen", read = true), plain), unreadCount = 2)
        val delayedPage = CompletableDeferred<InboxPage>()
        val delayedDetail = CompletableDeferred<NotificationItem>()
        val cache = MemoryCache()
        val source = Source().apply {
            page = { _, _ -> original }
            detail = { _, _ -> delayedDetail.await() }
        }
        val repository = repository(source, cache)
        repository.selectAccount("a")
        repository.refresh()
        source.page = { _, _ -> delayedPage.await() }
        val oldPage = launch { repository.refresh() }
        val oldDetail = async { repository.lookup(offer.id) }
        yield()
        source.page = { _, _ -> throw ApiException(ApiError.Offline) }
        repository.marketingConsentChanged("b", false)
        assertEquals(3, repository.state.value.items.size)
        repository.marketingConsentChanged("a", false)
        assertEquals(listOf(plain), repository.state.value.items)
        assertEquals(1, repository.state.value.unreadCount)
        assertEquals(listOf(plain), cache.entries.values.single().items)
        delayedDetail.complete(offer)
        delayedPage.complete(original)
        oldPage.join()
        assertNull(oldDetail.await())
        assertTrue(repository.state.value.offline)
        assertEquals(listOf(plain), repository.state.value.items)
        assertEquals(listOf(plain), cache.entries.values.single().items)
        source.page = { _, _ -> original }
        repository.marketingConsentChanged("a", true)
        yield()
        assertEquals(original.items, repository.state.value.items)
    }

    private fun kotlinx.coroutines.CoroutineScope.repository(source: Source, cache: MemoryCache = MemoryCache()) =
        InboxRepository(source, cache, BackendEnvironment.PRODUCTION, this) { Instant.parse("2026-12-26T09:01:00Z") }

    companion object {
        private fun item(id: String, read: Boolean = false) = NotificationItem(id, "Title", "Message", "marketing", "campaign",
            link = "https://ai-reply.kz/app", createdAt = "2026-12-26T09:00:00Z", readAt = if (read) "2026-12-26T09:01:00Z" else null)
    }
}
