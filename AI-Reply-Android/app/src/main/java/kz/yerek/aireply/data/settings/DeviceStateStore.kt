package kz.yerek.aireply.data.settings

import android.content.Context
import android.content.SharedPreferences
import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.billing.RecommendationStore
import kz.yerek.aireply.update.UpdateStore

/**
 * State that belongs to THIS phone and must not follow the user to another
 * one.
 *
 * Бұл құрылғының ғана күйі: сақтық көшірмеге түспейді.
 *
 * The keyboard is enabled per device, so a finished onboarding restored from a
 * backup onto a new phone would skip exactly the step that phone still needs.
 * The file is therefore excluded from Auto Backup and device transfer
 * (`res/xml/backup_rules.xml`, `res/xml/data_extraction_rules.xml`), which also
 * makes every "once" flag in it once per install.
 *
 * Nothing secret and no text the user typed is kept here.
 */
class DeviceStateStore internal constructor(private val prefs: SharedPreferences) : UpdateStore, RecommendationStore {

    constructor(context: Context, environment: BackendEnvironment = BackendEnvironment.current) : this(
        context.applicationContext.getSharedPreferences(environment.storageName(NAME), Context.MODE_PRIVATE)
    )

    override var updateLastCheck: Long?
        get() = longOrNull(KEY_UPDATE_LAST_CHECK)
        set(value) = putLong(KEY_UPDATE_LAST_CHECK, value)

    /** The newest version code Google Play reported; kept so a card survives a moment offline. */
    override var updateOfferedVersion: Int?
        get() = intOrNull(KEY_UPDATE_OFFERED)
        set(value) = putInt(KEY_UPDATE_OFFERED, value)

    override var updateDismissedVersion: Int?
        get() = intOrNull(KEY_UPDATE_DISMISSED_VERSION)
        set(value) = putInt(KEY_UPDATE_DISMISSED_VERSION, value)

    override var updateDismissedAt: Long?
        get() = longOrNull(KEY_UPDATE_DISMISSED_AT)
        set(value) = putLong(KEY_UPDATE_DISMISSED_AT, value)

    override fun isRecommendationDismissed(account: String, id: String): Boolean =
        prefs.getBoolean(recommendationKey(account, id), false)

    override fun dismissRecommendation(account: String, id: String) {
        prefs.edit().putBoolean(recommendationKey(account, id), true).apply()
    }

    private fun recommendationKey(account: String, id: String) = "$KEY_RECOMMENDATION_DISMISSED.$account.$id"

    fun isContactLinkOfferDismissed(accountId: String, method: String): Boolean =
        prefs.getBoolean(contactLinkOfferKey(accountId, method), false)

    fun dismissContactLinkOffer(accountId: String, method: String) {
        prefs.edit().putBoolean(contactLinkOfferKey(accountId, method), true).apply()
    }

    private fun contactLinkOfferKey(accountId: String, method: String) = "account.contactLinkDismissed.$accountId.$method"

    private fun longOrNull(key: String): Long? = if (prefs.contains(key)) prefs.getLong(key, 0L) else null

    private fun intOrNull(key: String): Int? = if (prefs.contains(key)) prefs.getInt(key, 0) else null

    private fun putLong(key: String, value: Long?) {
        prefs.edit().apply { if (value == null) remove(key) else putLong(key, value) }.apply()
    }

    private fun putInt(key: String, value: Int?) {
        prefs.edit().apply { if (value == null) remove(key) else putInt(key, value) }.apply()
    }

    /** The onboarding version this device finished; null when it never finished one. */
    val completedOnboardingVersion: Int?
        get() = if (prefs.contains(KEY_ONBOARDING_VERSION)) prefs.getInt(KEY_ONBOARDING_VERSION, 0) else null

    /**
     * The step an unfinished onboarding was on, so a process killed halfway
     * resumes there. A step id, never anything the user typed.
     */
    var onboardingResumeStep: String?
        get() = prefs.getString(KEY_RESUME_STEP, null)
        set(value) {
            prefs.edit().apply {
                if (value == null) remove(KEY_RESUME_STEP) else putString(KEY_RESUME_STEP, value)
            }.apply()
        }

    /**
     * Whether the unfinished onboarding shows the gender step, decided when it
     * started. Kept with [onboardingResumeStep] so a run that comes back has
     * the same steps, and the same "Step 2 of 4", as before it was killed.
     * Null when no run is in progress.
     */
    var onboardingAsksGender: Boolean?
        get() = if (prefs.contains(KEY_ASKS_GENDER)) prefs.getBoolean(KEY_ASKS_GENDER, false) else null
        set(value) {
            prefs.edit().apply {
                if (value == null) remove(KEY_ASKS_GENDER) else putBoolean(KEY_ASKS_GENDER, value)
            }.apply()
        }

    /**
     * The welcome screen's choice for the unfinished run (`try_first` or
     * `setup_first`), kept with [onboardingResumeStep] so a run that comes
     * back has its steps in the same order. Null when no run is in progress.
     */
    var onboardingPath: String?
        get() = prefs.getString(KEY_PATH, null)
        set(value) {
            prefs.edit().apply {
                if (value == null) remove(KEY_PATH) else putString(KEY_PATH, value)
            }.apply()
        }

    /**
     * How the last finished run ended: `completed`, or `skipped` when it was
     * left with «Позже». Null before any run finished, and for one finished
     * by a build that did not record it.
     */
    val onboardingStatus: String?
        get() = prefs.getString(KEY_STATUS, null)

    /**
     * Records a finished onboarding. A version never goes down, and the run in
     * progress is gone. [skipped]: it was left with «Позже»; finishing it later
     * makes it completed.
     */
    fun completeOnboarding(version: Int, skipped: Boolean = false) {
        val stored = completedOnboardingVersion ?: 0
        prefs.edit()
            .putInt(KEY_ONBOARDING_VERSION, maxOf(stored, version))
            .putString(KEY_STATUS, if (skipped) STATUS_SKIPPED else STATUS_COMPLETED)
            .remove(KEY_RESUME_STEP)
            .remove(KEY_ASKS_GENDER)
            .remove(KEY_PATH)
            .apply()
    }

    /** A profile change was saved here but has not reached the server yet. */
    var profilePendingSync: Boolean
        get() = prefs.getBoolean(KEY_PENDING_SYNC, false)
        set(value) = prefs.edit().putBoolean(KEY_PENDING_SYNC, value).apply()

    /** The app language changed (or the account has none yet) and the server has not been told. */
    var languagePendingSync: Boolean
        get() = prefs.getBoolean(KEY_LANGUAGE_PENDING_SYNC, false)
        set(value) = prefs.edit().putBoolean(KEY_LANGUAGE_PENDING_SYNC, value).apply()

    /**
     * The account signed out: a profile change it never received is dropped,
     * so it is never sent to the next account that signs in on this phone,
     * and that account's own choice is taken over again.
     */
    fun accountSignedOut() {
        prefs.edit().remove(KEY_PENDING_SYNC).remove(KEY_LANGUAGE_PENDING_SYNC).apply()
    }

    // ------------------------------------------------------------ evidence
    // What this phone has SEEN work, for the setup screen and the permission
    // diagnostics: times only, never what was pasted or typed.

    /**
     * When copied text last reached AI Reply on the user's own tap - a
     * persona, Paste message, Reply to copied - in epoch milliseconds; null
     * until it has happened on this phone. The proof that the clipboard works
     * for the keyboard here.
     */
    val lastSuccessfulPasteAt: Long?
        get() = prefs.getLong(KEY_LAST_PASTE, 0L).takeIf { it > 0L }

    fun notePaste(at: Long) {
        prefs.edit().putLong(KEY_LAST_PASTE, at).apply()
    }

    /**
     * When the AI Reply keyboard was last on screen over a field - in use,
     * not merely enabled - in epoch milliseconds; null until then. Kept to
     * [KEYBOARD_SHOWN_RESOLUTION_MS]: a chat shows the keyboard many times a
     * minute, and a write each time would be noise.
     */
    val keyboardLastShownAt: Long?
        get() = prefs.getLong(KEY_KEYBOARD_SHOWN, 0L).takeIf { it > 0L }

    /** Records [at] when the stored time is older than the resolution (or in the future); true when it wrote. */
    fun noteKeyboardShown(at: Long): Boolean {
        val stored = prefs.getLong(KEY_KEYBOARD_SHOWN, 0L)
        if (stored in (at - KEYBOARD_SHOWN_RESOLUTION_MS + 1)..at) return false
        prefs.edit().putLong(KEY_KEYBOARD_SHOWN, at).apply()
        return true
    }

    /**
     * When the app last read the keyboard's state from the system - enabled,
     * chosen as default - in epoch milliseconds; null before the first read.
     * Shown as «Последняя проверка» and reported with the diagnostics.
     */
    val lastKeyboardCheckAt: Long?
        get() = prefs.getLong(KEY_KEYBOARD_CHECK, 0L).takeIf { it > 0L }

    fun noteKeyboardCheck(at: Long) {
        prefs.edit().putLong(KEY_KEYBOARD_CHECK, at).apply()
    }

    /** What the last permission diagnostics report said (statuses only), and when it reached the server. */
    val diagnosticsFingerprint: String?
        get() = prefs.getString(KEY_DIAGNOSTICS_FINGERPRINT, null)

    val diagnosticsReportedAt: Long
        get() = prefs.getLong(KEY_DIAGNOSTICS_REPORTED_AT, 0L)

    fun noteDiagnosticsReported(fingerprint: String, at: Long) {
        prefs.edit()
            .putString(KEY_DIAGNOSTICS_FINGERPRINT, fingerprint)
            .putLong(KEY_DIAGNOSTICS_REPORTED_AT, at)
            .apply()
    }

    /** Calls [onChange] on the main thread whenever a value here changes; the returned function stops it. */
    fun observe(onChange: () -> Unit): () -> Unit {
        val listener = SharedPreferences.OnSharedPreferenceChangeListener { _, _ -> onChange() }
        prefs.registerOnSharedPreferenceChangeListener(listener)
        return { prefs.unregisterOnSharedPreferenceChangeListener(listener) }
    }

    /** The backing file, for once-per-install flags such as [kz.yerek.aireply.analytics.ProductEvents]. */
    val sharedPreferences: SharedPreferences get() = prefs

    companion object {
        /** How fine [keyboardLastShownAt] is: ten minutes. */
        const val KEYBOARD_SHOWN_RESOLUTION_MS = 10L * 60 * 1000

        private const val NAME = "aireply_device"

        private const val KEY_RECOMMENDATION_DISMISSED = "purchase.recommendation.dismissed"
        private const val KEY_ONBOARDING_VERSION = "onboarding.completedVersion"
private const val KEY_UPDATE_LAST_CHECK = "update.lastCheck"
private const val KEY_UPDATE_OFFERED = "update.offeredVersion"
private const val KEY_UPDATE_DISMISSED_VERSION = "update.dismissedVersion"
private const val KEY_UPDATE_DISMISSED_AT = "update.dismissedAt"
        private const val KEY_RESUME_STEP = "onboarding.resumeStep"
        private const val KEY_ASKS_GENDER = "onboarding.asksGender"
        private const val KEY_PATH = "onboarding.path"
        private const val KEY_STATUS = "onboarding.status"
        private const val STATUS_COMPLETED = "completed"
        private const val STATUS_SKIPPED = "skipped"
        private const val KEY_PENDING_SYNC = "profile.pendingSync"
        private const val KEY_LANGUAGE_PENDING_SYNC = "profile.languagePendingSync"
        private const val KEY_LAST_PASTE = "diagnostics.lastSuccessfulPasteAt"
        private const val KEY_KEYBOARD_SHOWN = "diagnostics.keyboardLastShownAt"
        private const val KEY_KEYBOARD_CHECK = "diagnostics.lastKeyboardCheckAt"
        private const val KEY_DIAGNOSTICS_FINGERPRINT = "diagnostics.reportFingerprint"
        private const val KEY_DIAGNOSTICS_REPORTED_AT = "diagnostics.reportedAt"
    }
}
