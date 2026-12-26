package kz.yerek.aireply.push

import android.content.Context
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kz.yerek.aireply.BuildConfig
import kz.yerek.aireply.R
import kz.yerek.aireply.data.account.AccountObserver
import kz.yerek.aireply.data.account.ServerFeaturesDto
import kz.yerek.aireply.data.account.SessionAuth
import kz.yerek.aireply.data.settings.SettingsStore
import kz.yerek.aireply.platform.ReplyLog
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean

/**
 * What the screens show about notifications. Pure data; [showsPrompt] and
 * [isAvailable] are the rules the Home card and Settings follow.
 */
data class PushUiState(
    /** Firebase is configured in this build (google-services.json was present). */
    val supportedInBuild: Boolean = false,
    /** The server can deliver pushes (`features.push_notifications`). */
    val serverDelivers: Boolean = false,
    /** The server has installations and notification preferences (`features.installations`). */
    val serverHasInstallations: Boolean = false,
    /** Android 13+: POST_NOTIFICATIONS is a runtime permission. */
    val runtimePermission: Boolean = false,
    /** The runtime permission is held (always true before Android 13). */
    val granted: Boolean = false,
    /** Notifications would actually show: permission held and not switched off in system settings. */
    val canPost: Boolean = false,
    /** authorized | denied | not_determined | unknown, as registered. */
    val permission: String = NotificationPermission.UNKNOWN,
    val permanentlyDenied: Boolean = false,
    val promptDismissed: Boolean = false,
    /** The in-app switch. */
    val notificationsEnabled: Boolean = true,
    /** Debug builds: show the card and the controls regardless. */
    val debugForced: Boolean = false
) {
    /** Push can work end to end: this build has Firebase and the server can send. */
    val isAvailable: Boolean get() = debugForced || (supportedInBuild && serverDelivers)

    /** The server has notification categories, which the Home card's offers switch is one of. */
    val hasCategories: Boolean get() = serverHasInstallations || debugForced

    /**
     * The Home card: never at first launch, only after sign-in (Home comes
     * after it), never while the in-app switch is off, and never again once
     * this account has answered it. It asks where the system dialog can still
     * be shown, and also where notifications are allowed but [offersOn] is
     * off: the permission may have been given for another account on this
     * phone, and says nothing about offers.
     */
    fun showsPrompt(offersOn: Boolean): Boolean = debugForced || (
        supportedInBuild && serverDelivers && notificationsEnabled && !promptDismissed &&
            (canAskSystem || (canPost && hasCategories && !offersOn))
        )

    /** The system dialog can still be shown; otherwise only system settings can help. */
    val canAskSystem: Boolean get() = runtimePermission && !granted && !permanentlyDenied
}

/**
 * Push notifications and the installation registration, in one place the
 * Activity, the screens and the Firebase service talk to.
 *
 * Push хабарламалары: орнатуды тіркеу, рұқсат, арналар, басылған хабарлама.
 *
 * Every entry point returns at once; network work runs on the application
 * scope and never throws into the caller.
 */
class PushCoordinator(
    private val appContext: Context,
    private val settings: SettingsStore,
    private val store: PushStateStore,
    private val client: ClientContext,
    private val session: SessionAuth,
    private val api: PushApi,
    /** `features` from `GET /api/v1/config`; null before the answer or on an old server. */
    private val features: () -> ServerFeaturesDto?,
    /** Whether `GET /api/v1/config` has answered in this process. */
    private val featuresLoaded: () -> Boolean,
    /** Whether the app's own start-up (which loads the config) has run. */
    private val bootstrapped: () -> Boolean,
    /** The terms are accepted. Before that nothing is registered, fetched or sent. */
    private val consentGiven: () -> Boolean,
    private val loadServerConfig: suspend () -> Unit,
    /** A Context in the app's interface language, for channel names and texts. */
    private val localized: () -> Context,
    /**
     * A `support_reply` push: true when the chat is on screen and read
     * there, so no notification is shown for it.
     */
    private val onSupportReply: (PushPayload) -> Boolean = { false },
    /** Receipt refreshes the server history even when Android or the user suppresses the banner. */
    private val onInboxInvalidated: () -> Unit = {},
    onMarketingConsentChanged: (String, Boolean) -> Unit = { _, _ -> },
    /** Only a real system tap; the app resolves the ID against the current account before navigation. */
    private val onNotificationTap: (PushPayload) -> Unit = {},
    private val scope: CoroutineScope,
    private val clock: () -> Long = System::currentTimeMillis
) : AccountObserver {

    val preferences = NotificationPreferencesRepository(
        api, accountId = { store.accountUserId }, onMarketingConsentChanged = onMarketingConsentChanged
    )

    private val tokenRenewal = InvalidTokenRenewal()
    private val imageRequests = java.util.concurrent.ConcurrentHashMap<String, Long>()
    private val imageSequence = java.util.concurrent.atomic.AtomicLong()

    val registrar = InstallationRegistrar(
        api = api,
        session = session,
        store = store,
        snapshot = ::snapshot,
        isEnabled = { consentGiven() && features()?.installations == true },
        scope = scope,
        clock = clock,
        listener = { request, response ->
            // A signed-in registration answers with the account's categories: the switches follow.
            response.preferences?.let(preferences::adopt)
            if (tokenRenewal.shouldRenew(request, response)) renewToken(request.push?.token)
        }
    )

    /** Firebase is configured in this build. Read once: it cannot change while the process lives. */
    val isSupportedInBuild: Boolean by lazy { PushSupport.isAvailable(appContext) }

    private val _ui = MutableStateFlow(PushUiState())
    val ui: StateFlow<PushUiState> = _ui.asStateFlow()

    /** The Activity is resumed; a token retry waits for the next return otherwise. */
    @Volatile
    private var inForeground = false

    private val tokens = PushTokenFetcher(
        current = { PushSupport.fetchToken(appContext) },
        replacement = { PushSupport.renewToken(appContext) },
        canFetch = { isSupportedInBuild && consentGiven() },
        isForeground = { inForeground },
        onToken = { token ->
            if (store.fcmToken != token) store.fcmToken = token
            registrar.requestSync()
        },
        scope = scope
    )

    @Volatile
    private var lastConfigAttempt = 0L

    /** The language the channels were last named in. */
    @Volatile
    private var channelsLanguage: String? = null

    // --------------------------------------------------------------- app

    /** MainActivity was created (a launch, or a re-creation after a language change). */
    fun onAppLaunched() {
        refreshUi()
        scope.launch {
            ensureChannels()
            // Firebase is told about this install only once the terms are accepted.
            tokens.fetchIfNeeded()
            registrar.requestSync()
        }
    }

    /**
     * The app came back to the front. The permission may have changed in
     * system settings, the language or the time zone may have too, and a day
     * may have passed: the registrar sends only if something did.
     */
    fun onResume() {
        inForeground = true
        // Allowed in system settings after a permanent denial: the app may ask again one day.
        if (NotificationPermission.isGranted(appContext) && store.permissionPermanentlyDenied) {
            store.permissionPermanentlyDenied = false
        }
        refreshUi()
        scope.launch {
            ensureChannels()
            if (bootstrapped()) ensureServerFeatures()
            // A token Firebase could not give earlier, or a replacement still owed.
            tokens.fetchIfNeeded()
            registrar.requestSync()
        }
    }

    /** The app went to the background. */
    fun onBackground() {
        inForeground = false
    }

    fun refreshUi() {
        _ui.value = readUi()
    }

    private fun readUi(): PushUiState {
        val features = features()
        return PushUiState(
            supportedInBuild = isSupportedInBuild,
            serverDelivers = features?.pushNotifications == true,
            serverHasInstallations = features?.installations == true,
            runtimePermission = NotificationPermission.isRuntimePermission,
            granted = NotificationPermission.isGranted(appContext),
            canPost = NotificationPermission.canPost(appContext),
            permission = NotificationPermission.status(appContext, store),
            permanentlyDenied = store.permissionPermanentlyDenied,
            promptDismissed = store.isPromptDismissed(store.accountUserId),
            notificationsEnabled = settings.notificationsEnabled,
            debugForced = BuildConfig.DEBUG && settings.debugForcePushPrompt
        )
    }

    /**
     * Channel names follow the app language. Re-creating an existing channel
     * only renames it, so this runs whenever the language may have changed.
     */
    private fun ensureChannels() {
        val language = client.locale
        if (channelsLanguage == language) return
        NotificationChannels.ensure(appContext, localized())
        channelsLanguage = language
    }

    // ------------------------------------------------------------- token

    /** Firebase issued a new registration token. May run with no screen open. */
    fun onNewToken(token: String) {
        if (token.isBlank()) return
        store.fcmToken = token
        scope.launch {
            ensureServerFeatures()
            registrar.requestSync()
        }
    }

    /**
     * The server found the token it was sent unregistered at FCM: it is
     * deleted and a new one asked for, and the next sync sends that one. The
     * invalid one is never sent again; a replacement that fails is tried
     * again ([PushTokenFetcher]).
     */
    private fun renewToken(invalid: String?) {
        if (!isSupportedInBuild) return
        scope.launch {
            if (invalid != null && store.fcmToken == invalid) store.fcmToken = null
            tokens.fetch(replacing = true)
            registrar.requestSync()
        }
    }

    /** The config is fetched by the app's start-up; this covers a failed or skipped one. */
    private suspend fun ensureServerFeatures() {
        if (featuresLoaded()) return
        val now = clock()
        if (now - lastConfigAttempt < CONFIG_RETRY_MS) return
        lastConfigAttempt = now
        try {
            loadServerConfig()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: Exception) {
            ReplyLog.warn(failure) { "server config not loaded for push" }
        }
    }

    // ---------------------------------------------------------- messages

    /**
     * A push arrived while the app is in the foreground (Firebase called us
     * instead of showing it). Shown exactly like the system would, unless the
     * in-app switch is off. The debug "simulate push" comes through here too.
     */
    fun onMessageReceived(data: Map<String, String>, title: String?, body: String?): Boolean {
        onInboxInvalidated()
        val payload = PushPayload.from(data) ?: return false
        if (payload.isSupportReply && onSupportReply(payload)) return false
        if (!consentGiven() || !settings.notificationsEnabled || !categoryEnabled(payload.category)) return false
        val shown = PushNotifier.show(appContext, localized(), payload, data, title, body)
        val id = payload.notificationId ?: return shown
        val version = imageSequence.incrementAndGet()
        imageRequests[id] = version
        if (shown && payload.marketingImage != null) {
            val owner = store.accountUserId
            scope.launch {
                try {
                    val image = PushImageLoader.load(payload) ?: return@launch
                    if (imageRequests[id] == version && owner == store.accountUserId && consentGiven() &&
                        settings.notificationsEnabled && categoryEnabled(payload.category) && PushNotifier.isShowing(appContext, id)
                    ) {
                        PushNotifier.show(appContext, localized(), payload, data, title, body, image)
                    }
                } finally {
                    imageRequests.remove(id, version)
                }
            }
        } else {
            imageRequests.remove(id, version)
        }
        return shown
    }

    /** FCM dropped pending messages; the server history restores those addressed to this account. */
    fun onMessagesDeleted() = onInboxInvalidated()

    private fun categoryEnabled(category: String?): Boolean {
        if (category == null || category == "security") return true
        val state = preferences.state.value
        return state.pending[category] != false && (!state.isLoaded || state.isOn(category))
    }

    /**
     * A notification was tapped: [data] are its String extras. Tells the
     * server (best effort) and returns where to go, or null when the intent
     * was not a notification of ours.
     */
    fun onNotificationOpened(data: Map<String, String?>): AppLink? {
        val payload = PushPayload.from(data) ?: return null
        if (!store.consumeNotificationTap(requireNotNull(payload.notificationId), payload.deliveryId)) return null
        PushNotifier.cancel(appContext, payload.notificationId)
        onInboxInvalidated()
        onNotificationTap(payload)
        if (consentGiven()) {
            scope.launch {
                // Read here, off the main thread: the first read of the id touches a file.
                val request = payload.openedRequest(client.installationId) ?: return@launch
                try {
                    api.opened(request)
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (failure: Exception) {
                    ReplyLog.warn { "notification open not recorded" }
                }
            }
        }
        return payload.link
    }

    /**
     * DEBUG BUILDS ONLY: the foreground path, with a sample payload, after
     * [delayMillis]. It has no delivery id, so a tap records nothing.
     */
    fun simulatePush(delayMillis: Long) {
        if (!BuildConfig.DEBUG) return
        scope.launch {
            delay(delayMillis)
            val strings = localized()
            onMessageReceived(
                data = mapOf(
                    PushPayload.KEY_NOTIFICATION_ID to UUID.randomUUID().toString(),
                    PushPayload.KEY_TYPE to "debug_sample",
                    PushPayload.KEY_CATEGORY to "subscription",
                    PushPayload.KEY_LINK to "aireply://subscription"
                ),
                title = strings.getString(R.string.debug_push_title),
                body = strings.getString(R.string.debug_push_body)
            )
        }
    }

    // -------------------------------------------------------- permission

    /** The system dialog is about to be shown. */
    fun onPermissionRequested() {
        store.permissionRequested = true
    }

    /**
     * The dialog answered. [rationaleBefore] / [rationaleAfter] are
     * `shouldShowRequestPermissionRationale` just before the request and
     * right after it (see [NotificationPermission.isPermanentDenial]: a
     * dismissed dialog is not a permanent denial). [fromPrompt]: it was the
     * Home card, answered whichever way this went.
     */
    fun onPermissionResult(granted: Boolean, rationaleBefore: Boolean, rationaleAfter: Boolean, fromPrompt: Boolean) {
        if (granted) {
            store.permissionPermanentlyDenied = false
        } else {
            val permanent = NotificationPermission.isPermanentDenial(
                granted = false,
                rationaleBefore = rationaleBefore,
                rationaleAfter = rationaleAfter,
                deniedBefore = store.permissionDeniedOnce
            )
            if (permanent) store.permissionPermanentlyDenied = true
            if (rationaleAfter) store.permissionDeniedOnce = true
        }
        if (fromPrompt) store.setPromptDismissed(store.accountUserId, true)
        refreshUi()
        registrar.requestSync()
    }

    /** "Not now" or "Done" on the Home card. */
    fun dismissPrompt() {
        store.setPromptDismissed(store.accountUserId, true)
        refreshUi()
    }

    // ---------------------------------------------------------- settings

    fun setNotificationsEnabled(enabled: Boolean) {
        settings.notificationsEnabled = enabled
        refreshUi()
        registrar.requestSync()
    }

    /** DEBUG BUILDS ONLY. */
    fun setDebugForcePrompt(enabled: Boolean) {
        if (!BuildConfig.DEBUG) return
        settings.debugForcePushPrompt = enabled
        if (enabled) store.setPromptDismissed(store.accountUserId, false)
        refreshUi()
    }

    // ----------------------------------------------------------- account

    /** The terms were just accepted: fetch the token and register. */
    override fun onLegalAccepted() {
        refreshUi()
        scope.launch {
            tokens.fetchIfNeeded()
            registrar.requestSync()
        }
    }

    override fun onServerFeatures(features: ServerFeaturesDto?) {
        refreshUi()
        registrar.requestSync()
    }

    override fun onSignedIn(userId: String) {
        if (store.accountUserId != null && store.accountUserId != userId) discardNotifications()
        store.accountUserId = userId
        preferences.clear()
        refreshUi()
        registrar.requestSync()
    }

    override fun onAccountLoaded(userId: String) {
        if (store.accountUserId == userId) return
        if (store.accountUserId != null) discardNotifications()
        store.accountUserId = userId
        preferences.clear()
        refreshUi()
        registrar.requestSync()
    }

    /**
     * The logout request already named this installation; registering it
     * anonymously now makes the detachment certain even if that request never
     * arrived.
     */
    override fun onSignedOut(userInitiated: Boolean) {
        discardNotifications()
        store.accountUserId = null
        preferences.clear()
        refreshUi()
        registrar.requestSync()
    }

    private fun discardNotifications() {
        imageRequests.clear()
        runCatching { PushNotifier.cancelAll(appContext) }
    }

    // ------------------------------------------------------ registration

    private fun snapshot(): InstallationRequest = InstallationRequest(
        installationId = client.installationId,
        platform = client.platform,
        appVersion = client.appVersion,
        appBuild = client.appBuild,
        osName = client.osName,
        osVersion = client.osVersion,
        deviceModel = client.deviceModel,
        manufacturer = client.manufacturer,
        locale = client.locale,
        timezone = client.timezone,
        notificationPermission = NotificationPermission.status(appContext, store),
        notificationsEnabled = settings.notificationsEnabled,
        push = store.fcmToken?.takeIf { isSupportedInBuild }?.let { PushTokenDto(PROVIDER, it) }
    )

    companion object {
        const val PROVIDER = "fcm"
        private const val CONFIG_RETRY_MS = 5L * 60 * 1000
    }
}

/**
 * Whether an installation answer calls for a new FCM token: the token that
 * was sent is reported `invalid`. At most once per process, so a phone whose
 * new token is refused as well does not loop.
 *
 * Сервер токенді жарамсыз деді: процесс сайын бір рет қана жаңасы алынады.
 */
class InvalidTokenRenewal {
    private val used = AtomicBoolean(false)

    fun shouldRenew(sent: InstallationRequest, response: InstallationResponse): Boolean =
        sent.push != null && response.pushStatus == STATUS_INVALID && used.compareAndSet(false, true)

    companion object {
        /** `push_status` for a token FCM no longer delivers to. */
        const val STATUS_INVALID = "invalid"
    }
}
