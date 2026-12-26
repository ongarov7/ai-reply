package kz.yerek.aireply.inbox

import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class InboxCacheTest {
    @get:Rule val temporary = TemporaryFolder()

    @Test fun `disk cache separates environments and accounts and persists offline reads`() {
        val directory = temporary.newFolder()
        val cache = FileInboxCache(directory)
        val production = InboxCacheKey("production", "a")
        val sandbox = InboxCacheKey("sandbox", "a")
        val other = InboxCacheKey("production", "b")
        val read = PendingInboxRead("n1", at = "2026-12-26T09:01:00Z", coveredIds = setOf("n1"))
        val snapshot = InboxSnapshot(listOf(NotificationItem("n1", "Private title", "Private body", "system", "campaign",
            createdAt = "2026-12-26T09:00:00Z", readAt = read.at)), "opaque", 0, listOf(read))
        cache.save(production, snapshot)
        cache.save(sandbox, snapshot.copy(nextCursor = "sandbox"))
        val restarted = FileInboxCache(directory)
        assertEquals(snapshot, restarted.load(production))
        assertEquals("sandbox", restarted.load(sandbox)?.nextCursor)
        assertNull(restarted.load(other))
        restarted.clear(production)
        assertNull(restarted.load(production))
        assertNotNull(restarted.load(sandbox))
        assertTrue(directory.listFiles()!!.all { it.extension == "json" })
    }

    @Test fun `damaged cache is ignored and a later successful sync repairs it`() {
        val directory = temporary.newFolder()
        val cache = FileInboxCache(directory)
        val key = InboxCacheKey("production", "a")
        cache.save(key, InboxSnapshot(unreadCount = 2))
        directory.listFiles()!!.single().writeText("not json")
        assertNull(cache.load(key))
        cache.save(key, InboxSnapshot(unreadCount = 1))
        assertEquals(1, cache.load(key)?.unreadCount)
    }
}
