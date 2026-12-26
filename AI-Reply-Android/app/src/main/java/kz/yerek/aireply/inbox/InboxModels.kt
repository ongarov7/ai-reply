package kz.yerek.aireply.inbox

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** One account-level message. Its ID is the `nid`, never the delivery's `did`. */
@Serializable
data class NotificationItem(
    val id: String,
    val title: String,
    val body: String,
    val category: String,
    val type: String,
    val link: String? = null,
    val button: String? = null,
    @SerialName("created_at") val createdAt: String,
    @SerialName("read_at") val readAt: String? = null
) {
    val isRead: Boolean get() = readAt != null

    /** The account API rechecks the opt-in and whether the giveaway is still public. */
    val requiresConsentCheck: Boolean
        get() = category == "marketing" || link?.trim()?.substringBefore('?')?.endsWith("/giveaway") == true
}

@Serializable
data class InboxPage(
    val items: List<NotificationItem>,
    @SerialName("next_cursor") val nextCursor: String? = null,
    @SerialName("unread_count") val unreadCount: Int
)

@Serializable
data class InboxReadResult(@SerialName("unread_count") val unreadCount: Int)

enum class InboxError { OFFLINE, NETWORK, UNAVAILABLE, SESSION_EXPIRED, REQUEST_FAILED }

data class InboxState(
    val items: List<NotificationItem> = emptyList(),
    val unreadCount: Int = 0,
    val isLoading: Boolean = false,
    val isRefreshing: Boolean = false,
    val isLoadingMore: Boolean = false,
    val nextCursor: String? = null,
    val error: InboxError? = null,
    val offline: Boolean = false,
    val unavailable: Boolean = false,
    val needsSignIn: Boolean = true,
    val pendingReadCount: Int = 0
)

/** An offline read is replayed only for the account and environment that made it. */
@Serializable
data class PendingInboxRead(
    val id: String,
    val through: Boolean = false,
    val at: String,
    /** Captured at the tap: a subsequently received message is never covered. */
    val coveredIds: Set<String> = emptySet(),
    /** Remaining unread messages covered by this boundary when the tap was captured. */
    val coveredUnreadCount: Int = 0
)

@Serializable
data class InboxSnapshot(
    val items: List<NotificationItem> = emptyList(),
    val nextCursor: String? = null,
    val unreadCount: Int = 0,
    val pendingReads: List<PendingInboxRead> = emptyList()
)
