package kz.yerek.aireply

import android.content.Context
import android.os.Build
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.Dispatchers
import kz.yerek.aireply.ai.AIConfiguration
import kz.yerek.aireply.ai.AILimits
import kz.yerek.aireply.ai.AIReplyService
import kz.yerek.aireply.ai.AIReportSender
import kz.yerek.aireply.ai.AccountComposeTransport
import kz.yerek.aireply.ai.AccountReplyTransport
import kz.yerek.aireply.ai.AccountTranscriptionTransport
import kz.yerek.aireply.ai.AppStrings
import kz.yerek.aireply.ai.ComposeService
import kz.yerek.aireply.ai.DebugComposeMock
import kz.yerek.aireply.ai.DebugReplyMock
import kz.yerek.aireply.ai.DebugTranscribeMock
import kz.yerek.aireply.ai.ReplyPromptBuilder
import kz.yerek.aireply.ai.ReplyDraftNormalizer
import kz.yerek.aireply.ai.VoiceTranscriptionService
import kz.yerek.aireply.analytics.ProductEventReporter
import kz.yerek.aireply.analytics.ProductEventsTransport
import kz.yerek.aireply.billing.BillingRepository
import kz.yerek.aireply.update.AppUpdateController
import kz.yerek.aireply.update.PlayUpdateSource
import kz.yerek.aireply.billing.PlayStoreClient
import kz.yerek.aireply.billing.PurchaseApi
import kz.yerek.aireply.core.lang.AppLanguage
import kz.yerek.aireply.core.lang.KeyboardLanguage
import kz.yerek.aireply.core.lang.LocalizedContext
import kz.yerek.aireply.core.lang.TemplateNaming
import kz.yerek.aireply.data.account.AccountCredentials
import kz.yerek.aireply.debug.DebugSamples
import kz.yerek.aireply.data.account.AccountObserver
import kz.yerek.aireply.data.account.AccountService
import kz.yerek.aireply.data.account.AccountSession
import kz.yerek.aireply.data.account.AccountUsageCache
import kz.yerek.aireply.data.account.ApiClient
import kz.yerek.aireply.data.account.DeviceDescriptor
import kz.yerek.aireply.data.account.GoogleSignInClient
import kz.yerek.aireply.data.account.ServerFeaturesDto
import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.inbox.FileInboxCache
import kz.yerek.aireply.inbox.HttpInboxDataSource
import kz.yerek.aireply.inbox.InboxRepository
import kz.yerek.aireply.data.legal.LegalConsentStore
import kz.yerek.aireply.data.profile.ConfigurationRepository
import kz.yerek.aireply.data.profile.PreferredLanguageSync
import kz.yerek.aireply.data.profile.ProfileStore
import kz.yerek.aireply.data.profile.ProfileSync
import kz.yerek.aireply.data.secure.SecureCredentialStore
import kz.yerek.aireply.data.settings.DeviceStateStore
import kz.yerek.aireply.data.settings.SettingsStore
import kz.yerek.aireply.data.support.SupportApi
import kz.yerek.aireply.keyboard.autocorrect.PrefsLearnedWordsStore
import kz.yerek.aireply.keyboard.input.KeyboardStatus
import kz.yerek.aireply.push.ClientContext
import kz.yerek.aireply.push.DiagnosticsReporter
import kz.yerek.aireply.push.HttpPushApi
import kz.yerek.aireply.push.InstallationIdStore
import kz.yerek.aireply.push.PermissionDiagnostics
import kz.yerek.aireply.push.PushCoordinator
import kz.yerek.aireply.push.PushStateStore
import kz.yerek.aireply.ui.feature.account.AccountController
import kz.yerek.aireply.ui.feature.onboarding.onboardingStatus
import kz.yerek.aireply.ui.feature.support.SupportChatController
import kz.yerek.aireply.ui.navigation.PendingNavigation
import kz.yerek.aireply.ui.navigation.NotificationOpenCoordinator
import kz.yerek.aireply.voice.VoiceTranscriber
import java.util.TimeZone

/**
 * The object graph, by hand.
 *
 * WHY NOT Hilt. Half of this app is an input method, and an input method is
 * started at the moment the user has just switched keyboards and is looking at
 * a blank strip waiting for keys. Hilt would add a generated component, a
 * reflective entry point and several hundred classes to the critical path in
 * order to construct seven objects, five of which are lazy anyway. The iOS
 * project uses plain singletons for the same reason.
 *
 * Everything here holds the APPLICATION context. Nothing holds an Activity, a
 * Service or a View, so nothing here can leak one.
 */
class ServiceLocator(context: Context) {

    private val appContext: Context = context.applicationContext

    /**
     * Application-scoped work that must outlive any one screen or keyboard
     * appearance: refreshing the chip-row cache after a save, sending a
     * profile change to the server, and sending product events.
     */
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    val settings: SettingsStore by lazy { SettingsStore(appContext) }

    /** This phone's own state: onboarding progress, unsent profile changes. Not backed up. */
    val deviceState: DeviceStateStore by lazy { DeviceStateStore(appContext) }

    val credentials: SecureCredentialStore by lazy { SecureCredentialStore(appContext) }

    init {
        settings.migrateToBackendOnly()
        credentials.removeLegacySecrets()
    }

    private val profileStore: ProfileStore by lazy { ProfileStore(appContext) }

    val configuration: ConfigurationRepository by lazy {
        ConfigurationRepository(appContext, profileStore, settings, scope)
    }

    /**
     * Ready with an account and the current legal versions accepted on this
     * phone. A CONSENT_REQUIRED answer resets the app's consent state, so the
     * next time the app is opened it asks again.
     */
    val aiConfiguration: AIConfiguration by lazy {
        AIConfiguration(
            hasLegalConsent = { legalConsentStore.hasAcceptedLatest() },
            onConsentRequired = { account.consentRequired() },
            isAccountSignedIn = { accountCredentials.isSignedIn }
        )
    }

    // ------------------------------------------------------------- account

    val accountCredentials: AccountCredentials by lazy {
        AccountCredentials(credentials, settings)
    }

    val usageCache: AccountUsageCache by lazy { AccountUsageCache(settings) }

    val legalConsentStore: LegalConsentStore by lazy { LegalConsentStore(appContext) }

    /**
     * One session object for the whole process: the app screens and the input
     * method share it, so a token is never refreshed twice at once.
     */
    val accountSession: AccountSession by lazy {
        AccountSession(
            credentials = accountCredentials,
            baseUrlProvider = { aiConfiguration.backendBaseUrl },
            deviceDescriptor = ::deviceDescriptor,
            // Named on the logout only, and only once the terms were accepted.
            installationId = {
                if (account.state.value.hasAcceptedLegal) clientContext.installationId else null
            }
        )
    }

    /**
     * "Continue with Google". The OAuth web client id is baked in at build time
     * (see app/build.gradle.kts); an empty one keeps the option hidden.
     */
    val googleSignIn: GoogleSignInClient by lazy {
        GoogleSignInClient(appContext, BuildConfig.GOOGLE_WEB_CLIENT_ID)
    }

    /** UI-facing account state; one instance for the app and the keyboard. */
    val account: AccountController by lazy {
        AccountController(
            service = accountService,
            credentials = accountCredentials,
            usageCache = usageCache,
            legalConsentStore = legalConsentStore,
            google = googleSignIn,
            backgroundScope = scope,
            profileSync = profileSync,
            onSignedOut = { productEvents.discard() },
            observer = accountObserver,
            learnedWords = PrefsLearnedWordsStore(appContext)
        )
    }

    /** Hands account transitions to [push] without constructing it before it is needed. */
    private val accountObserver = object : AccountObserver {
        override fun onServerFeatures(features: ServerFeaturesDto?) {
            push.onServerFeatures(features)
            // At start-up the features arrive after the first resume: purchases Play holds go now,
            // and the chat's badge is read.
            resumePurchases()
            if (supportOffered) support.refreshUnread()
            diagnostics.onResume()
        }
        override fun onLegalAccepted() = push.onLegalAccepted()
        override fun onSignedIn(userId: String) {
            navigation.accountChanged(userId)
            notificationOpens.accountChanged(userId)
            inbox.onSignedIn(userId)
            push.onSignedIn(userId)
        }
        override fun onAccountLoaded(userId: String) {
            navigation.accountChanged(userId)
            notificationOpens.accountChanged(userId)
            inbox.onAccountLoaded(userId)
            push.onAccountLoaded(userId)
        }
        override fun onSignedOut(userInitiated: Boolean) {
            navigation.accountChanged(null)
            notificationOpens.clear()
            inbox.onSignedOut(userInitiated)
            push.onSignedOut(userInitiated)
            if (billingCreated) billing.reset()
            if (supportCreated) support.reset()
        }
    }

    /**
     * The app's product events, on their way to the server. In memory only,
     * and only for a signed-in account on a server that announced them.
     */
    val productEvents: ProductEventReporter by lazy {
        ProductEventReporter(
            transport = ProductEventsTransport { request -> accountService.recordProductEvents(request) },
            appVersion = BuildConfig.VERSION_NAME,
            // The account state in memory: recording runs on the main thread,
            // and reading the stored token would mean a Keystore decryption.
            isSignedIn = { account.state.value.isSignedIn },
            isEnabled = { AILimits.features.productEvents },
            scope = scope
        )
    }

    /**
     * The grammatical gender across devices, the server's copy of the
     * onboarding version, and the language of the account's notifications.
     */
    val profileSync: ProfileSync by lazy {
        ProfileSync(
            service = accountService,
            configuration = configuration,
            device = deviceState,
            isSignedIn = { accountCredentials.isSignedIn },
            features = { AILimits.features },
            scope = scope,
            preferredLanguage = PreferredLanguageSync(
                update = { change -> accountService.updateProfile(change) },
                device = deviceState,
                isSignedIn = { accountCredentials.isSignedIn },
                features = { AILimits.features },
                language = { settings.effectiveAppLanguage.code },
                scope = scope
            )
        )
    }

    val accountService: AccountService by lazy {
        AccountService(
            session = accountSession,
            baseUrlProvider = { aiConfiguration.backendBaseUrl },
            deviceDescriptor = ::deviceDescriptor
        )
    }

    // ---------------------------------------------- push and the installation

    /**
     * Installation id, versions, OS, model, language and time zone: the body
     * of the installation registration. No hardware identifier.
     */
    val clientContext: ClientContext by lazy {
        ClientContext(
            installationIds = InstallationIdStore { appContext.noBackupFilesDir },
            appVersion = BuildConfig.VERSION_NAME,
            appBuild = BuildConfig.VERSION_CODE.toString(),
            osVersion = Build.VERSION.RELEASE.orEmpty(),
            manufacturer = Build.MANUFACTURER.orEmpty(),
            deviceModel = Build.MODEL.orEmpty(),
            language = { settings.effectiveAppLanguage.code }
        )
    }

    val pushState: PushStateStore by lazy { PushStateStore(appContext) }

    /** Push notifications and the installation registration. The keyboard never uses it. */
    val push: PushCoordinator by lazy {
        PushCoordinator(
            appContext = appContext,
            settings = settings,
            store = pushState,
            client = clientContext,
            session = accountSession,
            api = HttpPushApi(client = { ApiClient(aiConfiguration.backendBaseUrl) }, session = accountSession),
            features = { account.state.value.features },
            featuresLoaded = { account.state.value.featuresLoaded },
            bootstrapped = { account.state.value.bootstrapComplete },
            consentGiven = { account.state.value.hasAcceptedLegal },
            loadServerConfig = { account.loadServerConfig() },
            // A fresh Context each time: these are read off the main thread
            // (Firebase's service), where the shared cache below is not safe.
            localized = { LocalizedContext.wrap(appContext, settings.effectiveAppLanguage) },
            // An operator's reply: read in the chat when it is on screen, else the badge and the notification.
            onSupportReply = { support.onReplyPush() },
            onInboxInvalidated = { inbox.onPush() },
            onMarketingConsentChanged = { userId, enabled ->
                inbox.marketingConsentChanged(userId, enabled)
                if (!enabled) notificationOpens.marketingRevoked(userId)
            },
            onNotificationTap = { payload ->
                notificationOpens.enqueue(payload.notificationId, account.state.value.user?.id ?: pushState.accountUserId)
            },
            scope = scope
        )
    }

    /**
     * The permission diagnostics: what this phone has seen of the keyboard,
     * paste and onboarding, reported on every return to the app when it
     * changed or a day passed. Statuses and times only.
     */
    val diagnostics: DiagnosticsReporter by lazy {
        DiagnosticsReporter(
            api = { id, report, token ->
                HttpPushApi(client = { ApiClient(aiConfiguration.backendBaseUrl) }, session = accountSession)
                    .putDiagnostics(id, report, token)
            },
            session = accountSession,
            store = deviceState,
            installationId = { clientContext.installationId },
            // After the terms, on a server that takes it, for an installation the server knows.
            isEnabled = {
                val state = account.state.value
                state.hasAcceptedLegal && state.features?.permissionDiagnostics == true && pushState.lastSyncAt > 0L
            },
            snapshot = {
                val now = System.currentTimeMillis()
                val keyboard = KeyboardStatus.current(appContext)
                deviceState.noteKeyboardCheck(now)
                PermissionDiagnostics.report(keyboard, deviceState.lastSuccessfulPasteAt, onboardingStatus(this), now)
            },
            scope = scope
        )
    }

    /** A screen asked for from outside the navigation graph: a tapped notification. */
    val navigation: PendingNavigation by lazy { PendingNavigation() }

    /** Last verified binding is usable for the offline cache only while this session exists. */
    val inboxAccountId: String?
        get() = if (accountCredentials.isSignedIn) account.state.value.user?.id ?: pushState.accountUserId else null

    val inbox: InboxRepository by lazy {
        InboxRepository(
            source = HttpInboxDataSource(
                client = { ApiClient(aiConfiguration.backendBaseUrl) },
                session = accountSession,
                currentUserId = { inboxAccountId }
            ),
            cache = FileInboxCache(appContext),
            environment = BackendEnvironment.current,
            scope = scope
        ).also { it.selectAccount(inboxAccountId) }
    }

    val notificationOpens: NotificationOpenCoordinator by lazy {
        NotificationOpenCoordinator(
            lookup = inbox::lookup,
            markRead = inbox::markRead,
            navigation = navigation,
            scope = scope
        )
    }

    // ------------------------------------------------------- sample data

    /**
     * DEBUG builds with Settings ▸ Developer ▸ sample account data: the
     * balance, «Докупить ответы» and the support chat without an account,
     * Google Play or the server. Read once, at start.
     */
    val sampleData: Boolean by lazy { BuildConfig.DEBUG && settings.debugSampleData }

    // --------------------------------------------------------- support chat

    /** The chat is offered: the server has it (or the debug sample). */
    val supportOffered: Boolean
        get() = sampleData || (account.state.value.isSignedIn && account.state.value.features?.supportChat == true)

    /** «Чат с оператором» and its unread count. The app only; nothing runs without `features.support_chat`. */
    val support: SupportChatController by lazy {
        supportCreated = true
        SupportChatController(
            api = if (sampleData) DebugSamples.supportApi() else object : SupportApi {
                override suspend fun conversation() = accountService.supportConversation()
                override suspend fun messages(before: String?, after: String?, limit: Int) =
                    accountService.supportMessages(before, after, limit)
                override suspend fun send(text: String, clientMessageId: String) =
                    accountService.sendSupportMessage(text, clientMessageId)
                override suspend fun markRead(upToMessageId: String) = accountService.markSupportRead(upToMessageId)
            },
            isEnabled = { supportOffered },
            scope = scope
        )
    }

    @Volatile
    private var supportCreated = false

    /** Whether a newer version is on Google Play. Off in debug builds, which are not from the store. */
    val updates: AppUpdateController by lazy {
        AppUpdateController(PlayUpdateSource(appContext), deviceState, BuildConfig.VERSION_CODE, enabled = !BuildConfig.DEBUG)
    }

    // ------------------------------------------------------------ purchases

    /** Whether «Докупить ответы» is offered at all: the server sells on Android (or the debug sample). */
    val purchasesOffered: Boolean
        get() = sampleData || account.state.value.features?.iapAndroid == true

    /**
     * Whether purchases Play still holds go to the server: it knows Play
     * purchases (`features.iap_android` sent), even with sales closed.
     */
    private val purchasesDeliverable: Boolean
        get() = sampleData || (account.state.value.isSignedIn && account.state.value.features?.iapAndroid != null)

    /**
     * Buying replies through Google Play. The app only, never the keyboard;
     * Play is not bound on a server that knows no Play purchases.
     */
    val billing: BillingRepository by lazy {
        billingCreated = true
        BillingRepository(
            store = if (sampleData) DebugSamples.storeClient(scope) else PlayStoreClient(appContext),
            api = if (sampleData) DebugSamples.purchaseApi() else object : PurchaseApi {
                override suspend fun catalog() = accountService.iapProducts()
                override suspend fun verify(productId: String, purchaseToken: String) =
                    accountService.verifyGooglePurchase(productId, purchaseToken)
            },
            isOffered = { sampleData || (account.state.value.isSignedIn && purchasesOffered) },
            canDeliver = { purchasesDeliverable },
            onUsage = { usage -> account.applyUsage(usage) },
            refreshUsage = { account.refreshUsage() },
            refreshAccount = { account.refresh() },
            recommendations = deviceState,
            scope = scope
        )
    }

    @Volatile
    private var billingCreated = false

    /** Back in the app: purchases Play still holds go to the server, once billing exists or can deliver. */
    fun resumePurchases() {
        if (billingCreated || purchasesDeliverable) billing.resume()
    }

    /** Platform, version, locale and time zone — nothing that identifies a person. */
    fun deviceDescriptor(): DeviceDescriptor = DeviceDescriptor(
        deviceId = accountCredentials.deviceId,
        platform = "android",
        appVersion = BuildConfig.VERSION_NAME,
        osVersion = android.os.Build.VERSION.RELEASE.orEmpty(),
        locale = settings.effectiveAppLanguage.code,
        timezone = TimeZone.getDefault().id
    )

    val draftNormalizer: ReplyDraftNormalizer by lazy { ReplyDraftNormalizer() }

    /** Reports about AI output, from the keyboard's panel and the app's dialog alike. */
    val aiReportSender: AIReportSender by lazy {
        AIReportSender { request -> accountService.reportAIOutput(request) }
    }

    val replyService: AIReplyService by lazy {
        AIReplyService(
            configuration = aiConfiguration,
            nameTemplate = { template, language ->
                TemplateNaming.displayName(localized(language), template)
            },
            accountTransport = { baseUrl, context ->
                AccountReplyTransport(
                    baseUrl = baseUrl,
                    session = accountSession,
                    usageCache = usageCache,
                    context = context
                )
            },
            // Canned replies exist only in debug builds, and only when the
            // developer switched them on.
            transportOverride = if (BuildConfig.DEBUG) {
                { request: AIReplyService.Request, _: ReplyPromptBuilder.Prompt ->
                    if (settings.debugMockReplies) DebugReplyMock(request.instruction) else null
                }
            } else {
                null
            }
        )
    }

    /** The keyboard's "Create" mode: a message from an instruction, no copied text. */
    val composeService: ComposeService by lazy {
        ComposeService(
            configuration = aiConfiguration,
            accountTransport = { baseUrl ->
                AccountComposeTransport(
                    baseUrl = baseUrl,
                    session = accountSession,
                    usageCache = usageCache,
                    appVersion = BuildConfig.VERSION_NAME,
                    grammaticalGender = { configuration.profile.grammaticalGender }
                )
            },
            transportOverride = if (BuildConfig.DEBUG) {
                { _: ComposeService.Request -> if (settings.debugMockReplies) DebugComposeMock() else null }
            } else {
                null
            }
        )
    }

    /**
     * Voice input: the keyboard records, the server transcribes, the user
     * reads the words before anything else happens. In DEBUG builds the canned
     * stand-in under the developer switch that serves canned replies.
     */
    val voiceTranscriber: VoiceTranscriber by lazy {
        VoiceTranscriptionService(
            configuration = aiConfiguration,
            accountTransport = { baseUrl ->
                AccountTranscriptionTransport(baseUrl = baseUrl, session = accountSession)
            },
            transportOverride = if (BuildConfig.DEBUG) {
                { if (settings.debugMockReplies) DebugTranscribeMock() else null }
            } else {
                null
            }
        )
    }

    /**
     * A Context whose resources resolve in [language].
     *
     * Cached: building one is a Configuration copy and a resource-table lookup,
     * and the keyboard asks for the same two languages over and over.
     */
    fun localized(language: AppLanguage): Context =
        appLanguageContexts.getOrPut(language) { LocalizedContext.wrap(appContext, language) }

    fun localized(language: KeyboardLanguage): Context =
        keyboardLanguageContexts.getOrPut(language) { LocalizedContext.wrap(appContext, language) }

    /** Product strings in the app's chosen language. */
    fun strings(language: AppLanguage): AppStrings =
        stringsCache.getOrPut(language) { AppStrings(localized(language)) }

    private val appLanguageContexts = HashMap<AppLanguage, Context>()
    private val keyboardLanguageContexts = HashMap<KeyboardLanguage, Context>()
    private val stringsCache = HashMap<AppLanguage, AppStrings>()
}
