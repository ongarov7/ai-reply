package kz.yerek.aireply

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import kz.yerek.aireply.inbox.NotificationItem
import kz.yerek.aireply.ui.navigation.NotificationOpenCoordinator
import kz.yerek.aireply.ui.navigation.PendingNavigation
import kz.yerek.aireply.ui.navigation.Routes
import org.junit.Assert.*
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class NotificationOpenCoordinatorTest {
    private class Fixture(scope: CoroutineScope) {
        var now = 1_800_000_000_000L
        val navigation = PendingNavigation { now }
        val lookups = mutableListOf<String>()
        val reads = mutableListOf<String>()
        var lookup: suspend (String) -> NotificationItem? = { item(it) }
        var read: suspend (String) -> Unit = {}
        val opens = NotificationOpenCoordinator(
            lookup = { id -> lookups += id; lookup(id) },
            markRead = { id -> reads += id; read(id) },
            navigation = navigation,
            scope = scope,
            clock = { now }
        )
        fun account(user: String) {
            navigation.accountChanged(user)
            opens.accountChanged(user)
        }
        fun enqueue(id: String? = "n1", owner: String? = "account-a"): NotificationOpenCoordinator.Request {
            opens.enqueue(id, owner, ++now)
            return opens.pending.value!!
        }
    }

    @Test
    fun `bound and anonymous taps cannot navigate after account changes during lookup`() = runTest {
        for (owner in listOf("account-a", null)) {
            val f = Fixture(backgroundScope)
            // Simulate an already restored account whose callback preceded
            // construction/enqueue of the tap coordinator.
            f.navigation.accountChanged("account-a")
            val answer = CompletableDeferred<NotificationItem?>()
            f.lookup = { answer.await() }
            val request = f.enqueue(owner = owner)
            val processing = launch { f.opens.process(request, "account-a") }
            runCurrent()
            assertEquals("binding must happen before GET suspends", "account-a", f.opens.pending.value?.owner)
            f.account("account-b")
            answer.complete(item("n1", "https://ai-reply.kz/app"))
            processing.join()
            runCurrent()
            assertNull(f.navigation.route.value)
            assertNull(f.navigation.pendingWeb.value)
            assertNull(f.opens.pending.value)
            assertNull(f.opens.message.value)
            assertTrue(f.reads.isEmpty())
        }
    }

    @Test
    fun `an earlier account callback still binds a later anonymous tap`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        val request = f.enqueue(owner = null)
        assertEquals("account-a", request.owner)
        f.account("account-b")
        f.opens.process(request, "account-b")
        assertTrue(f.lookups.isEmpty())
        assertNull(f.navigation.route.value)
    }

    @Test
    fun `a canceled Activity lookup can resume but a consumed tap cannot replay`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        val answer = CompletableDeferred<NotificationItem?>()
        f.lookup = { answer.await() }
        val request = f.enqueue()
        val firstActivity = launch { f.opens.process(request, "account-a") }
        runCurrent()
        firstActivity.cancelAndJoin()
        assertNotNull(f.opens.pending.value)
        assertNull(f.navigation.route.value)
        answer.complete(item("n1"))
        f.opens.process(f.opens.pending.value!!, "account-a")
        runCurrent()
        assertEquals(Routes.Subscription, f.navigation.route.value)
        assertTrue(f.navigation.consume(Routes.Subscription))
        f.opens.process(request, "account-a")
        f.opens.enqueue(request.notificationId, request.owner, request.at)
        runCurrent()
        assertNull(f.opens.pending.value)
        assertNull(f.navigation.route.value)
        assertEquals(listOf("n1"), f.reads)
    }

    @Test
    fun `a newer tap replaces a suspended older tap`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        val oldAnswer = CompletableDeferred<NotificationItem?>()
        f.lookup = { if (it == "n1") oldAnswer.await() else item(it, "aireply://inbox") }
        val oldRequest = f.enqueue("n1")
        val oldProcessing = launch { f.opens.process(oldRequest, "account-a") }
        runCurrent()
        f.opens.process(f.enqueue("n2"), "account-a")
        oldAnswer.complete(item("n1"))
        oldProcessing.join()
        runCurrent()
        assertEquals(Routes.Inbox, f.navigation.route.value)
        assertEquals(listOf("n2"), f.reads)
    }

    @Test
    fun `missing id opens history without a detail request or read`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        f.opens.process(f.enqueue(null), "account-a")
        runCurrent()
        assertEquals(Routes.Inbox, f.navigation.route.value)
        assertNull(f.opens.problem.value)
        assertTrue(f.lookups.isEmpty())
        assertTrue(f.reads.isEmpty())
    }

    @Test
    fun `unavailable or wrong detail opens history and never another message link`() = runTest {
        for (response in 0..2) {
            val f = Fixture(backgroundScope)
            f.account("account-a")
            f.lookup = {
                when (response) {
                    0 -> null
                    1 -> throw ApiException(ApiError.NotFound)
                    else -> item("another-id", "https://ai-reply.kz/app")
                }
            }
            f.opens.process(f.enqueue(), "account-a")
            runCurrent()
            assertEquals(Routes.Inbox, f.navigation.route.value)
            assertEquals(NotificationOpenCoordinator.Problem.UNAVAILABLE, f.opens.problem.value)
            assertNull(f.navigation.pendingWeb.value)
            assertTrue(f.reads.isEmpty())
        }
    }

    @Test
    fun `a message without link is shown and read without opening browser`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        val message = item("n1", null)
        f.lookup = { message }
        f.opens.process(f.enqueue(), "account-a")
        assertEquals(message, f.opens.message.value)
        assertEquals(Routes.Inbox, f.navigation.route.value)
        assertNull(f.opens.problem.value)
        assertNull(f.navigation.pendingWeb.value)
        runCurrent()
        assertEquals(listOf("n1"), f.reads)
    }

    @Test
    fun `unsafe links stay in the message and cannot produce browser requests`() = runTest {
        for (url in listOf("javascript:alert(1)", "https://ai-reply.kz.evil.test/app",
            "https://ai-reply.kz/payment", "https://ai-reply.kz/app?redirect=/payment")) {
            val f = Fixture(backgroundScope)
            f.account("account-a")
            f.lookup = { item(it, url) }
            f.opens.process(f.enqueue(), "account-a")
            assertEquals(NotificationOpenCoordinator.Problem.UNSAFE_LINK, f.opens.problem.value)
            assertEquals(url, f.opens.message.value?.link)
            assertEquals(Routes.Inbox, f.navigation.route.value)
            assertNull(f.navigation.pendingWeb.value)
        }
    }

    @Test
    fun `web navigation remains pending until gates and one consumption`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        f.lookup = { item(it, "https://ai-reply.kz/app?lang=ru") }
        f.opens.process(f.enqueue(), "account-a")
        val target = f.navigation.pendingWeb.value!!
        assertEquals("account-a", target.owner)
        assertFalse(PendingNavigation.canApply(Routes.Onboarding))
        assertNotNull(f.navigation.pendingWeb.value)
        assertTrue(PendingNavigation.canApply(Routes.Home))
        assertTrue(f.navigation.consumeWeb(target))
        assertFalse(f.navigation.consumeWeb(target))
    }

    @Test
    fun `suspended or failed read POST does not delay navigation`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        val readAnswer = CompletableDeferred<Unit>()
        f.read = { readAnswer.await(); throw ApiException(ApiError.Offline) }
        f.opens.process(f.enqueue(), "account-a")
        assertEquals(Routes.Subscription, f.navigation.route.value)
        assertTrue(f.reads.isEmpty())
        runCurrent()
        assertEquals(listOf("n1"), f.reads)
        assertEquals(Routes.Subscription, f.navigation.route.value)
        readAnswer.complete(Unit)
        runCurrent()
        assertNull(f.opens.problem.value)
    }

    @Test
    fun `account leaves before queued read starts so the read is discarded`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        f.opens.process(f.enqueue(), "account-a")
        f.account("account-b")
        runCurrent()
        assertTrue(f.reads.isEmpty())
    }

    @Test
    fun `history links repeat without system-tap lookup or opened side effects`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        val message = item("n1", "https://ai-reply.kz/privacy")
        f.opens.openHistoryLink(message, "account-a")
        val first = f.navigation.pendingWeb.value!!
        assertTrue(f.navigation.consumeWeb(first))
        f.opens.openHistoryLink(message, "account-a")
        val second = f.navigation.pendingWeb.value!!
        assertNotEquals(first.id, second.id)
        assertTrue(f.navigation.consumeWeb(second))
        runCurrent()
        assertTrue(f.lookups.isEmpty())
        assertTrue(f.reads.isEmpty())
        assertNull(f.opens.pending.value)
        f.opens.clear()
        f.opens.openHistoryLink(message, "account-a")
        assertNull(f.navigation.pendingWeb.value)
    }

    @Test
    fun `marketing and giveaway history taps recheck eligibility each time and only open the verified target`() = runTest {
        for (cached in listOf(
            item("n1", "aireply://home").copy(category = "marketing"),
            item("n1", "https://ai-reply.kz/giveaway?lang=ru")
        )) {
            val f = Fixture(backgroundScope)
            f.account("account-a")
            f.lookup = { cached.copy(link = "https://ai-reply.kz/offer") }
            f.opens.openHistoryLink(cached, "account-a")
            assertNull(f.navigation.route.value)
            assertNull(f.navigation.pendingWeb.value)
            f.opens.process(f.opens.pending.value!!, "account-a")
            val verified = f.navigation.pendingWeb.value!!
            assertEquals("https://ai-reply.kz/offer", verified.url)
            assertTrue(f.navigation.consumeWeb(verified))
            runCurrent()
            assertEquals(listOf("n1"), f.reads)
            f.lookup = { null }
            f.opens.openHistoryLink(cached, "account-a")
            f.opens.process(f.opens.pending.value!!, "account-a")
            runCurrent()
            assertEquals(listOf("n1", "n1"), f.lookups)
            assertEquals(listOf("n1"), f.reads)
            assertEquals(NotificationOpenCoordinator.Problem.UNAVAILABLE, f.opens.problem.value)
            assertNull(f.navigation.pendingWeb.value)
            assertNull(f.navigation.route.value)
        }
    }

    @Test
    fun `revoking consent cancels an offer lookup and clears an opened marketing message`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        val cached = item("n1").copy(category = "marketing")
        val answer = CompletableDeferred<NotificationItem?>()
        f.lookup = { answer.await() }
        f.opens.openHistoryLink(cached, "account-a")
        val old = launch { f.opens.process(f.opens.pending.value!!, "account-a") }
        runCurrent()
        f.opens.marketingRevoked("account-a")
        answer.complete(cached)
        old.join()
        runCurrent()
        assertNull(f.navigation.route.value)
        assertTrue(f.reads.isEmpty())
        f.lookup = { cached.copy(link = null) }
        f.opens.openHistoryLink(cached, "account-a")
        f.opens.process(f.opens.pending.value!!, "account-a")
        assertEquals(cached.id, f.opens.message.value?.id)
        f.opens.marketingRevoked("account-a")
        assertNull(f.opens.message.value)
    }

    @Test
    fun `expired saved tap is not accepted`() = runTest {
        val f = Fixture(backgroundScope)
        f.account("account-a")
        f.opens.enqueue("n1", "account-a", f.now - PendingNavigation.LIFETIME_MS - 1)
        assertNull(f.opens.pending.value)
        assertTrue(f.lookups.isEmpty())
    }

    companion object {
        private fun item(id: String, link: String? = "aireply://subscription") = NotificationItem(
            id = id, title = "A title", body = "A body", category = "system", type = "campaign",
            link = link, createdAt = "2026-12-26T09:00:00Z"
        )
    }
}
