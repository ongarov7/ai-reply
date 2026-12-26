package kz.yerek.aireply.inbox

import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kz.yerek.aireply.data.account.ApiClient
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.SessionAuth
import kz.yerek.aireply.data.account.raise
import java.net.URLEncoder
import java.time.Instant

/** Replaceable in tests. Production always uses the authenticated server; no sample messages. */
interface InboxDataSource {
    suspend fun page(accountId: String, limit: Int, cursor: String?): InboxPage
    suspend fun detail(accountId: String, id: String): NotificationItem
    suspend fun read(accountId: String, id: String): InboxReadResult
    suspend fun readAll(accountId: String, throughId: String): InboxReadResult
}

class HttpInboxDataSource(
    private val client: () -> ApiClient,
    private val session: SessionAuth,
    private val currentUserId: () -> String?
) : InboxDataSource {
    override suspend fun page(accountId: String, limit: Int, cursor: String?): InboxPage {
        require(limit in 1..100)
        val path = "$PATH?limit=$limit" + (cursor?.let { "&cursor=${encode(it)}" } ?: "")
        return request(accountId, "GET", path, InboxPage.serializer()).also { page ->
            if (page.unreadCount < 0 || page.items.any { !valid(it) }) ApiError.MalformedResponse.raise()
        }
    }

    override suspend fun detail(accountId: String, id: String): NotificationItem =
        request(accountId, "GET", "$PATH/${encode(id)}", NotificationItem.serializer()).also {
            if (!valid(it) || it.id != id) ApiError.MalformedResponse.raise()
        }

    override suspend fun read(accountId: String, id: String): InboxReadResult =
        request(accountId, "POST", "$PATH/${encode(id)}/read", InboxReadResult.serializer()).validated()

    override suspend fun readAll(accountId: String, throughId: String): InboxReadResult {
        require(throughId.isNotBlank())
        val body = json.encodeToString(ReadAllRequest.serializer(), ReadAllRequest(throughId))
        return request(accountId, "POST", "$PATH/read-all", InboxReadResult.serializer(), body).validated()
    }

    private suspend fun <T> request(
        accountId: String,
        method: String,
        path: String,
        serializer: KSerializer<T>,
        body: String? = null
    ): T = session.authenticated { token ->
        // This block runs again after token refresh. A refresh must never replay
        // an old account's write with the next account's credentials.
        if (currentUserId() != accountId) ApiError.Unauthorized.raise()
        val response = client().request(method, path, body, token)
        if (currentUserId() != accountId) ApiError.Unauthorized.raise()
        runCatching { json.decodeFromString(serializer, response) }
            .getOrElse { ApiError.MalformedResponse.raise() }
    }

    companion object {
        private const val PATH = "api/v1/me/notifications"
        internal val json = Json { ignoreUnknownKeys = true; explicitNulls = false }
        private fun encode(value: String): String = URLEncoder.encode(value, "UTF-8").replace("+", "%20")
        private fun valid(item: NotificationItem): Boolean = item.id.isNotBlank() &&
            runCatching { Instant.parse(item.createdAt); item.readAt?.let(Instant::parse) }.isSuccess
        private fun InboxReadResult.validated(): InboxReadResult = also {
            if (unreadCount < 0) ApiError.MalformedResponse.raise()
        }
    }
}

@Serializable
private data class ReadAllRequest(@SerialName("through_id") val throughId: String)
