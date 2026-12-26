package kz.yerek.aireply.push

import android.content.Context
import android.content.SharedPreferences
import kz.yerek.aireply.data.BackendEnvironment

/**
 * Push and installation state that belongs to THIS device only.
 *
 * Push күйі — тек осы құрылғыға тиесілі, сақтық көшірмеге кірмейді.
 *
 * A separate preferences file, excluded from backup and device transfer
 * (res/xml/backup_rules.xml, data_extraction_rules.xml): an FCM token or a
 * "last synced" mark restored onto another phone would be wrong there — the
 * token belongs to the old phone, and the mark would stop the new one from
 * registering. The user's own choice (the notifications switch) lives in
 * SettingsStore and does travel with a backup.
 */
class PushStateStore internal constructor(private val prefs: SharedPreferences) {

    constructor(context: Context, environment: BackendEnvironment = BackendEnvironment.current) : this(
        context.applicationContext.getSharedPreferences(environment.storageName(NAME), Context.MODE_PRIVATE)
    )

    /** The current FCM registration token, as Firebase last reported it. */
    var fcmToken: String?
        get() = prefs.getString(KEY_TOKEN, null)
        set(value) = putString(KEY_TOKEN, value)

    /**
     * The signed-in account's user id, for "has the owner changed since the
     * last sync". The server takes the account from the token; this is only
     * ever sent to bind a change of notification categories to its owner.
     */
    var accountUserId: String?
        get() = prefs.getString(KEY_ACCOUNT, null)
        set(value) = putString(KEY_ACCOUNT, value)

    // ------------------------------------------------------ registration

    val lastSyncFingerprint: String? get() = prefs.getString(KEY_SYNC_FINGERPRINT, null)
    val lastSyncAt: Long get() = prefs.getLong(KEY_SYNC_AT, 0L)

    val rejectedFingerprint: String? get() = prefs.getString(KEY_REJECTED_FINGERPRINT, null)
    val rejectedAt: Long get() = prefs.getLong(KEY_REJECTED_AT, 0L)

    val failedFingerprint: String? get() = prefs.getString(KEY_FAILED_FINGERPRINT, null)
    val failureCount: Int get() = prefs.getInt(KEY_FAILURES, 0)
    val nextAttemptAt: Long get() = prefs.getLong(KEY_NEXT_ATTEMPT, 0L)

    fun recordSuccess(fingerprint: String, at: Long) {
        prefs.edit()
            .putString(KEY_SYNC_FINGERPRINT, fingerprint)
            .putLong(KEY_SYNC_AT, at)
            .remove(KEY_REJECTED_FINGERPRINT)
            .remove(KEY_REJECTED_AT)
            .remove(KEY_FAILED_FINGERPRINT)
            .remove(KEY_FAILURES)
            .remove(KEY_NEXT_ATTEMPT)
            .apply()
    }

    /** The server answered, but nothing it said may hold the next sync back. */
    fun forgetSync() {
        prefs.edit()
            .remove(KEY_SYNC_FINGERPRINT)
            .remove(KEY_SYNC_AT)
            .remove(KEY_REJECTED_FINGERPRINT)
            .remove(KEY_REJECTED_AT)
            .remove(KEY_FAILED_FINGERPRINT)
            .remove(KEY_FAILURES)
            .remove(KEY_NEXT_ATTEMPT)
            .apply()
    }

    /** The server refused this exact payload (a 4xx): sending it again cannot help. */
    fun recordRejected(fingerprint: String, at: Long) {
        prefs.edit()
            .putString(KEY_REJECTED_FINGERPRINT, fingerprint)
            .putLong(KEY_REJECTED_AT, at)
            .remove(KEY_FAILED_FINGERPRINT)
            .remove(KEY_FAILURES)
            .remove(KEY_NEXT_ATTEMPT)
            .apply()
    }

    /**
     * One more failure of [fingerprint]; returns the failure count.
     *
     * The request may have reached the server before its answer was lost, so
     * what the server holds is no longer known: the last accepted mark is
     * dropped, and the next sync sends even a payload equal to it (a sign-out
     * after a sign-in whose answer never came must still register anonymously).
     */
    fun recordFailure(fingerprint: String, nextAttemptAt: Long): Int {
        val count = if (failedFingerprint == fingerprint) failureCount + 1 else 1
        prefs.edit()
            .putString(KEY_FAILED_FINGERPRINT, fingerprint)
            .putInt(KEY_FAILURES, count)
            .putLong(KEY_NEXT_ATTEMPT, nextAttemptAt)
            .remove(KEY_SYNC_FINGERPRINT)
            .remove(KEY_SYNC_AT)
            .apply()
        return count
    }

    // -------------------------------------------------------- permission

    /** The app has shown the system notification dialog at least once. */
    var permissionRequested: Boolean
        get() = prefs.getBoolean(KEY_PERMISSION_REQUESTED, false)
        set(value) = prefs.edit().putBoolean(KEY_PERMISSION_REQUESTED, value).apply()

    /** The user answered "Don't allow" at least once (a dismissed dialog does not count). */
    var permissionDeniedOnce: Boolean
        get() = prefs.getBoolean(KEY_PERMISSION_DENIED_ONCE, false)
        set(value) = prefs.edit().putBoolean(KEY_PERMISSION_DENIED_ONCE, value).apply()

    /** Denied with "don't ask again" (or twice): only system settings can change it now. */
    var permissionPermanentlyDenied: Boolean
        get() = prefs.getBoolean(KEY_PERMISSION_BLOCKED, false)
        set(value) = prefs.edit().putBoolean(KEY_PERMISSION_BLOCKED, value).apply()

    /**
     * The Home card was answered: it stays hidden. Kept per account, so another
     * account on this phone still gets its own choice about offers.
     */
    fun isPromptDismissed(userId: String?): Boolean = prefs.getBoolean(promptKey(userId), false)

    fun setPromptDismissed(userId: String?, dismissed: Boolean) {
        prefs.edit().putBoolean(promptKey(userId), dismissed).apply()
    }

    /** Persist before dispatch: recreation, a repeated delivery and process restart consume one tap once. */
    @Synchronized
    fun consumeNotificationTap(notificationId: String, deliveryId: String?): Boolean {
        val key = "${notificationId}:${deliveryId.orEmpty()}"
        val previous = prefs.getString(KEY_OPENED, null).orEmpty().split('\n').filter(String::isNotEmpty)
        if (key in previous) return false
        prefs.edit().putString(KEY_OPENED, (previous.takeLast(127) + key).joinToString("\n")).apply()
        return true
    }

    private fun promptKey(userId: String?): String =
        if (userId == null) KEY_PROMPT_DISMISSED else "$KEY_PROMPT_DISMISSED.$userId"

    private fun putString(key: String, value: String?) {
        prefs.edit().apply {
            if (value.isNullOrEmpty()) remove(key) else putString(key, value)
        }.apply()
    }

    companion object {
        /** Excluded from backup by name in res/xml; keep the two in step. */
        const val NAME = "aireply_push"

        private const val KEY_TOKEN = "push.fcmToken"
        private const val KEY_ACCOUNT = "push.accountUserId"
        private const val KEY_SYNC_FINGERPRINT = "installation.syncFingerprint"
        private const val KEY_SYNC_AT = "installation.syncAt"
        private const val KEY_REJECTED_FINGERPRINT = "installation.rejectedFingerprint"
        private const val KEY_REJECTED_AT = "installation.rejectedAt"
        private const val KEY_FAILED_FINGERPRINT = "installation.failedFingerprint"
        private const val KEY_FAILURES = "installation.failures"
        private const val KEY_NEXT_ATTEMPT = "installation.nextAttemptAt"
        private const val KEY_PERMISSION_REQUESTED = "permission.requested"
        private const val KEY_PERMISSION_BLOCKED = "permission.permanentlyDenied"
        private const val KEY_PERMISSION_DENIED_ONCE = "permission.deniedOnce"
        private const val KEY_PROMPT_DISMISSED = "prompt.dismissed"
        private const val KEY_OPENED = "notification.consumedTaps"
    }
}
