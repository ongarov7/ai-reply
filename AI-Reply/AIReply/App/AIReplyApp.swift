import SwiftUI

@main
struct AIReplyApp: App {

    /// UIKit's push callbacks (launch, APNs token) have no SwiftUI
    /// equivalent; the delegate hands them to `AppServices`.
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate

    @State private var settings: AppSettings
    @State private var configuration: ReplyConfigurationModel
    @State private var account: AccountModel
    @State private var keyboardStatus: KeyboardStatusMonitor
    @State private var updates: AppUpdateModel
    @State private var voice: VoiceAssistantController
    @Environment(\.scenePhase) private var scenePhase

    private let services = AppServices.shared

    init() {
        #if DEBUG
        AIConfiguration.applyDebugLaunchArguments()
        // `-AIReplyDebugLanguage kk`: the app and its keyboard in one language.
        if let code = DebugScreen.value(after: "-AIReplyDebugLanguage"), let language = AppLanguage(rawValue: code) {
            SharedSettings.shared.setAppLanguage(language)
        }
        #endif
        // Crashes of earlier runs reach the server's alert channel (MetricKit, anonymous).
        CrashDiagnostics.shared.start()
        // Sends only for a signed-in user of a server that asks for events.
        ProductEvents.sink = ProductEventReporter.shared

        let settings = AppSettings()
        let configuration = ReplyConfigurationModel()
        let voice = VoiceAssistantController.shared
        // The keyboard draws its first frame from a summary with the names
        // resolved; one written before the built-ins were renamed is
        // rewritten once, so the row does not show the old names.
        SharedSettings.shared.refreshTemplateSummariesIfOutdated(from: configuration.configuration)
        let account = AccountModel()
        // A gender chosen on another device is taken the moment the profile
        // arrives, before the first-run onboarding decides its steps: a
        // returning user is not asked again.
        account.didReceiveProfile = { [weak configuration, weak account] profile in
            guard let configuration, let account else { return }
            ProfileSync(configuration: configuration, account: account).adoptServerChoice(profile?.gender)
        }
        account.installationIDForSignOut = { AppServices.shared.installationIDForSignOut }
        account.willEndSession = {
            voice.stop(clearPrivateContext: true)
            AppServices.shared.accountWillSignOut()
        }
        account.didDeleteAccount = { [weak configuration] in
            configuration?.forgetAccountProfile()
            ProductEventReporter.shared.discardWaiting()
        }
        AppServices.shared.appLanguage = { settings.effectiveLanguage.rawValue }
        // A quota or plan notification opens on current numbers.
        AppServices.shared.onNotificationOpened = { [weak account] in
            Task { await account?.refresh() }
        }
        // A purchase was granted: the new balance at once.
        AppServices.shared.purchases.onGrant = { [weak account] usage in
            guard let account else { return }
            if let usage {
                account.receiveUsage(usage)
            }
            Task { await account.refresh() }
        }
        let keyboardStatus = KeyboardStatusMonitor()
        // What the server's reminders may rely on: what the keyboard was
        // seen doing and how this device's onboarding stands.
        AppServices.shared.diagnosticsReport = { [weak keyboardStatus, weak configuration] in
            guard let keyboardStatus, let configuration else { return nil }
            keyboardStatus.refresh()
            return PermissionDiagnosticsReport.make(
                keyboard: keyboardStatus.status,
                onboarding: OnboardingStatus.current(completedVersion: configuration.profile.completedOnboardingVersion)
            )
        }
        _settings = State(initialValue: settings)
        _configuration = State(initialValue: configuration)
        _account = State(initialValue: account)
        _voice = State(initialValue: voice)
        _keyboardStatus = State(initialValue: keyboardStatus)
        #if DEBUG
        _updates = State(initialValue: AppUpdateModel.debugPreviewIfRequested() ?? AppUpdateModel())
        #else
        _updates = State(initialValue: AppUpdateModel())
        #endif
    }

    var body: some Scene {
        WindowGroup {
            Group {
                #if DEBUG
                // Screenshot / inspection hook. `-AIReplyDebugScreen keyboard`
                // opens straight onto a focused field, which is the only way to
                // get the keyboard extension on screen without a human tapping;
                // the other values open one screen directly so each can be
                // reviewed in each language without stepping through the flow.
                // DEBUG only, so none of it can exist in a shipping build.
                if let screen = DebugScreen.requested {
                    DebugScreenHost(screen: screen)
                } else {
                    AccountGateView { root }
                }
                #else
                AccountGateView { root }
                #endif
            }
            // Google Sign-In's redirect back into the app.
            .onOpenURL { url in
                if url.scheme == "aireply", url.host == "voice" {
                    // A Live Activity link opens the current turn. Only an explicit
                    // recording action should replace a ready reply with a new turn.
                    VoiceAssistantLaunchRequest.request(startWhenPossible: false)
                    NotificationCenter.default.post(name: .voiceAssistantOpenRequested, object: nil)
                } else {
                    GoogleSignInProvider.handle(url)
                }
            }
            .environment(settings)
            .environment(configuration)
            .environment(account)
            .environment(keyboardStatus)
            .environment(services.router)
            .environment(services.notifications)
            .environment(services.inbox)
            .environment(services.purchases)
            .environment(services.support)
            .environment(updates)
            .environment(voice)
            // A gender picked on another device arrives with /me; one picked
            // here and not yet confirmed is retried on every return.
            .onChange(of: account.profile) {
                Task { await profileSync.reconcile() }
            }
            // An account without a notification language gets this app's.
            .onChange(of: account.user) {
                Task { await languageSync.reconcile() }
            }
            // Sign-in, sign-out and the server's features decide whether and
            // how this install is registered for notifications.
            .onChange(of: accountState, initial: true) { previous, state in
                services.accountDidChange(state)
                if state.isBootstrapComplete && (!state.isSignedIn || !state.hasAcceptedLegal
                    || (previous.userID != nil && previous.userID != state.userID)) {
                    voice.stop(clearPrivateContext: true)
                }
            }
            // The installation carries the app's language.
            .onChange(of: settings.effectiveLanguage) {
                services.registerNotificationActions()
                services.requestInstallationSync()
            }
            .onChange(of: scenePhase, initial: true) { _, phase in
                if phase == .active {
                    Self.removeLegacyScreenshotData()
                    Task { await MetaAppEvents.sceneDidBecomeActive() }
                }
            }
            .onChange(of: scenePhase) { _, phase in
                services.scenePhaseDidChange(phase)
                switch phase {
                case .active:
                    voice.refreshPublishedState()
                    keyboardStatus.refresh()
                    // A website payment can change the shared balance while
                    // the app is away. Read /me when the user returns.
                    if account.isSignedIn {
                        Task { await account.refresh() }
                    }
                    // The keyboard may have dropped a consent the server no longer has.
                    account.revalidateLegalConsent()
                    Task { await profileSync.reconcile() }
                    Task { await languageSync.reconcile() }
                case .background:
                    ProductEventReporter.shared.flushBeforeSuspension()
                default:
                    break
                }
            }
            // Drives both the interface language and every localized string in
            // the subtree, so switching language takes effect without a restart.
            .environment(\.locale, settings.locale)
            .preferredColorScheme(settings.colorScheme)
            .tint(.accentColor)
        }
    }

    private static func removeLegacyScreenshotData() {
        let files = FileManager.default
        guard UIApplication.shared.isProtectedDataAvailable,
              let container = files.containerURL(forSecurityApplicationGroupIdentifier: AppGroup.identifier) else { return }
        try? files.removeItem(at: container.appendingPathComponent("Screenshot", isDirectory: true))
        try? files.removeItem(at: container.appendingPathComponent("screenshot-open.json"))
        for key in ["screenshot.consent.introSeen", "screenshot.consent.imageVersion", "screenshot.feature.enabled",
                    "screenshot.feature.image", "screenshot.feature.consentVersion", "screenshot.feature.shortcutURL",
                    "screenshot.feature.unlimitedImagesPerDay"] {
            AppGroup.defaults.removeObject(forKey: key)
        }
    }

    /// Signed in: the current onboarding once per device, then Home. The
    /// completed version is stored with the profile, so it survives
    /// relaunches, and an unfinished first run resumes where it stopped.
    @ViewBuilder
    private var root: some View {
        if configuration.needsOnboarding {
            OnboardingView(flow: .firstRun(profileHasGender: ProfileSync.knowsGender(
                local: configuration.profile.grammaticalGender,
                server: account.profile?.gender
            )))
        } else {
            RootNavigationView()
        }
    }

    private var profileSync: ProfileSync {
        ProfileSync(configuration: configuration, account: account)
    }

    private var languageSync: PreferredLanguageSync {
        PreferredLanguageSync(account: account, settings: settings)
    }

    private var accountState: AppServices.AccountState {
        AppServices.AccountState(
            isBootstrapComplete: account.isBootstrapComplete,
            hasAcceptedLegal: account.hasAcceptedLegal,
            isSignedIn: account.isSignedIn,
            userID: account.user?.id,
            features: account.features
        )
    }
}

#if DEBUG
/// Which screen `-AIReplyDebugScreen <name>` should open.
enum DebugScreen: String {
    case keyboard, home, settings, profile, templates, compose
    /// «Настройка клавиатуры и разрешений» ("setup" is the old name).
    case permissions, setup
    case pasteHelp = "paste_help"
    /// Settings, scrolled to its notifications section.
    case notifications
    /// The first-run onboarding, whatever was completed: from its first step,
    /// or from the one `-AIReplyDebugStep` names.
    case onboarding
    /// Sign-in screens, for review in each language.
    case signIn, email, code, whatsapp, whatsappCode
    /// Home with sample numbers: free, purchased and pass replies.
    case balance
    /// «Докупить ответы» over a sample catalogue (no App Store, no server).
    case purchase
    /// «Лимит ответов исчерпан» over «Создать ответ»; `-AIReplyDebugOffer
    /// plans` shows it without «Докупить ответы».
    case exhausted
    /// «Чат с оператором» over sample messages; `-AIReplyDebugChat empty`
    /// shows a chat with none yet.
    case support
    /// Settings ▸ Apple Watch.
    case watch, voice
    /// A chat with the keyboard up, for the Apple Watch screenshots;
    /// `-AIReplyDebugMessage` is the message on screen.
    case chat

    static var requested: DebugScreen? {
        let arguments = CommandLine.arguments
        guard let index = arguments.firstIndex(of: "-AIReplyDebugScreen") else { return nil }
        let value = index + 1 < arguments.count ? arguments[index + 1] : "keyboard"
        return DebugScreen(rawValue: value) ?? .keyboard
    }

    /// `-AIReplyDebugStep <step id>` next to `onboarding`: the step it opens
    /// on, so each one can be reviewed in each language without tapping there.
    static var onboardingStep: OnboardingFlow.Step? {
        value(after: "-AIReplyDebugStep").flatMap(OnboardingFlow.Step.init(saved:))
    }

    /// `-AIReplyDebugPath setup_first | try_first`: the welcome screen's
    /// choice the opened step sits on (try_first when absent).
    static var onboardingPath: OnboardingFlow.Path {
        value(after: "-AIReplyDebugPath").flatMap(OnboardingFlow.Path.init(rawValue:)) ?? .tryFirst
    }

    /// `-AIReplyDebugGender male | female | unspecified`: the gender the
    /// opened guide has already (no question then), or the exhausted
    /// sheet speaks to.
    static var onboardingGender: GrammaticalGender? {
        value(after: "-AIReplyDebugGender").flatMap(GrammaticalGender.init(rawValue:))
    }

    static func value(after name: String) -> String? {
        let arguments = CommandLine.arguments
        guard let index = arguments.firstIndex(of: name), index + 1 < arguments.count else { return nil }
        return arguments[index + 1]
    }
}

private struct DebugScreenHost: View {
    let screen: DebugScreen

    var body: some View {
        switch screen {
        case .keyboard:  DebugKeyboardHost()
        case .permissions, .setup: NavigationStack { PermissionsView() }
        case .pasteHelp: NavigationStack { PasteHelpView() }
        case .compose:   NavigationStack { ComposeView() }
        // The router's own stack, so `-AIReplyOpenLink` can be tried here.
        case .home:      RootNavigationView()
        case .settings:  NavigationStack { SettingsView() }
        case .watch:     NavigationStack { AppleWatchSettingsView() }
        case .voice:     DebugVoiceHost()
        case .chat:      DebugChatHost()
        case .notifications: NavigationStack { SettingsView(focus: .notifications) }
        case .profile:   NavigationStack { ProfileEditorView() }
        case .templates: NavigationStack { TemplateEditorView(templateID: "client") }
        case .onboarding:
            DebugOnboardingHost()
        case .signIn:    SignInView { _ in }
        case .email:     SignInAddressView(method: .email)
        case .code:
            VerifyCodeView(challenge: .init(destination: .email("aigerim@example.kz"),
                                            resendAvailableAt: Date().addingTimeInterval(32))) { _ in }
        case .whatsapp:  SignInAddressView(method: .whatsApp)
        case .whatsappCode:
            VerifyCodeView(challenge: .init(destination: .whatsApp("+77011234567"),
                                            resendAvailableAt: Date().addingTimeInterval(32))) { _ in }
        case .balance:   DebugBalanceHost()
        case .purchase:  DebugPurchaseHost()
        case .support:   DebugSupportHost(isEmpty: DebugScreen.value(after: "-AIReplyDebugChat") == "empty")
        case .exhausted: DebugExhaustedHost(offersPurchase: DebugScreen.value(after: "-AIReplyDebugOffer") != "plans")
        }
    }
}

/// AI Reply Voice in the state `-AIReplyDebugVoice <phase>` names, with
/// sample text and no microphone (see `showDebugState`).
private struct DebugVoiceHost: View {
    @Environment(VoiceAssistantController.self) private var voice

    var body: some View {
        VoiceAssistantView()
            .task {
                // After the signed-out bootstrap, which clears voice context.
                try? await Task.sleep(for: .seconds(1))
                if let message = DebugScreen.value(after: "-AIReplyDebugVoiceMessage") { voice.sourceMessage = message }
                guard let raw = DebugScreen.value(after: "-AIReplyDebugVoice"),
                      let phase = VoiceAssistantPhase(rawValue: raw) else { return }
                voice.showDebugState(phase, activity: CommandLine.arguments.contains("-AIReplyDebugVoiceActivity"))
            }
    }
}

/// The first-run guide on the step and path the launch arguments name.
private struct DebugOnboardingHost: View {
    @Environment(ReplyConfigurationModel.self) private var model

    var body: some View {
        OnboardingView(flow: OnboardingFlow(mode: .firstRun, asksGender: DebugScreen.onboardingGender == nil,
                                            path: DebugScreen.onboardingPath,
                                            resumingAt: DebugScreen.onboardingStep))
            .onAppear {
                if let gender = DebugScreen.onboardingGender {
                    model.updateProfile { $0.grammaticalGender = gender }
                }
            }
    }
}

/// A conversation with its input field focused, to photograph the keyboard
/// the way it is used.
private struct DebugChatHost: View {
    @State private var text = ""
    @FocusState private var isFocused: Bool

    var body: some View {
        VStack(spacing: 0) {
            Text(verbatim: "Aigerim").font(.headline).padding(.vertical, DS.Spacing.m)
            Divider()
            ScrollView {
                HStack {
                    Text(verbatim: DebugScreen.value(after: "-AIReplyDebugMessage") ?? "")
                        .padding(DS.Spacing.m)
                        .background(RoundedRectangle(cornerRadius: 18, style: .continuous).fill(Color(.secondarySystemBackground)))
                    Spacer(minLength: 60)
                }
                .padding(DS.Spacing.l)
            }
            HStack(alignment: .bottom, spacing: DS.Spacing.s) {
                TextField("", text: $text, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .focused($isFocused)
                Image(systemName: "paperplane.fill").foregroundStyle(Color.accentColor).padding(.bottom, 6)
            }
            .padding(DS.Spacing.m)
        }
        .task {
            try? await Task.sleep(for: .milliseconds(400))
            isFocused = true
        }
    }
}

/// A bare focused text field, so the keyboard extension can be seen and
/// photographed during development.
private struct DebugKeyboardHost: View {
    @State private var text = ""
    @FocusState private var isFocused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: DS.Spacing.m) {
            Text(verbatim: "Host field").font(.headline)
            TextField("", text: $text, axis: .vertical)
                .textFieldStyle(.roundedBorder)
                .focused($isFocused)
            Spacer()
        }
        .padding(DS.Spacing.l)
        .task {
            // A beat, so the field exists before focus is requested.
            try? await Task.sleep(for: .milliseconds(400))
            isFocused = true
        }
    }
}
#endif
