package kz.yerek.aireply.inbox

import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kz.yerek.aireply.data.account.ApiClient
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import kz.yerek.aireply.data.account.SessionAuth
import kz.yerek.aireply.support.FakeResponse
import kz.yerek.aireply.support.FakeServer
import org.junit.Assert.*
import org.junit.Test

class InboxApiTest {
    private val session = object : SessionAuth {
        override val isSignedIn = true
        override suspend fun <T> authenticated(work: suspend (String) -> T): T = work("access-for-a")
    }

    @Test fun `pages authenticate omit first cursor and encode subsequent cursor without changing it`() = runBlocking {
        val server = FakeServer { FakeResponse(200, """{"items":[$ITEM],"next_cursor":null,"unread_count":7,"future_field":true}""") }
        val api = api(server)
        val page = api.page("a", 20, null)
        assertEquals(7, page.unreadCount)
        assertEquals("2026-12-26T09:00:00.123456789Z", page.items.single().createdAt)
        assertFalse(page.items.single().isRead)
        assertEquals("details", page.items.single().button)
        assertNull(page.items.single().link)
        api.page("a", 20, "opaque+/= &")
        assertEquals("limit=20", server.requests[0].query)
        assertEquals("limit=20&cursor=opaque%2B%2F%3D%20%26", server.requests[1].query)
        assertTrue(server.requests.all { it.header("Authorization") == "Bearer access-for-a" })
    }

    @Test fun `read uses nid and read-all body has only the captured through id`() = runBlocking {
        val server = FakeServer { FakeResponse(200, """{"unread_count":2}""") }
        val api = api(server)
        assertEquals(2, api.read("a", "n/1").unreadCount)
        api.readAll("a", "n1")
        assertEquals("/api/v1/me/notifications/n%2F1/read", server.requests[0].path)
        assertEquals("POST", server.requests[0].method)
        assertEquals("", server.requests[0].body)
        val body = Json.parseToJsonElement(server.requests[1].body).jsonObject
        assertEquals(setOf("through_id"), body.keys)
        assertEquals("n1", body["through_id"]!!.jsonPrimitive.content)
        assertEquals(0, server.count("/api/v1/notifications/opened"))
    }

    @Test fun `detail validates the id and fractional RFC3339 timestamps`() = runBlocking {
        val server = FakeServer { FakeResponse(200, ITEM) }
        assertEquals("n1", api(server).detail("a", "n1").id)
        try {
            api(server).detail("a", "another")
            fail("a response for a different id must be rejected")
        } catch (exception: ApiException) { assertEquals(ApiError.MalformedResponse, exception.error) }
    }

    @Test fun `malformed timestamps and negative counts cannot become cached inbox records`() = runBlocking {
        for (response in listOf(
            """{"items":[$ITEM],"unread_count":-1}""",
            """{"items":[${ITEM.replace("2026-12-26T09:00:00.123456789Z", "yesterday")}],"unread_count":1}""",
            """{"items":[],"unread_count":"one"}"""
        )) {
            val server = FakeServer { FakeResponse(200, response) }
            try { api(server).page("a", 20, null); fail("bad response accepted") }
            catch (exception: ApiException) { assertEquals(ApiError.MalformedResponse, exception.error) }
        }
    }

    @Test fun `session retry checks the expected account before using a replacement token`() = runBlocking {
        var account: String? = "a"
        val server = FakeServer { FakeResponse(401, FakeServer.envelope("TOKEN_EXPIRED")) }
        val refreshing = object : SessionAuth {
            override val isSignedIn = true
            override suspend fun <T> authenticated(work: suspend (String) -> T): T = try {
                work("old-a")
            } catch (_: ApiException) {
                account = "b"
                work("new-b")
            }
        }
        val api = HttpInboxDataSource({ ApiClient("https://example.test", openConnection = server::open) }, refreshing) { account }
        try { api.readAll("a", "n1"); fail("account change must stop the retry") }
        catch (exception: ApiException) { assertEquals(ApiError.Unauthorized, exception.error) }
        assertEquals(1, server.requests.size)
        assertEquals("Bearer old-a", server.requests.single().header("Authorization"))
    }

    private fun api(server: FakeServer) = HttpInboxDataSource(
        { ApiClient("https://example.test", openConnection = server::open) }, session, { "a" }
    )

    companion object {
        private const val ITEM = """{"id":"n1","title":"News","body":"Body","category":"marketing","type":"campaign","link":null,"button":"details","created_at":"2026-12-26T09:00:00.123456789Z","read_at":null}"""
    }
}
