import AppIntents
import Foundation

extension Notification.Name {
    static let voiceAssistantOpenRequested = Notification.Name("AIReply.voiceAssistant.open")
    static let voiceAssistantControlRequested = Notification.Name("AIReply.voiceAssistant.control")
    static let voiceAssistantConsentWithdrawn = Notification.Name("AIReply.voiceAssistant.consentWithdrawn")
}

/// A short-lived, content-free marker survives a cold app launch. Opening a
/// control is an explicit user action; it never starts capture in the widget.
struct VoiceAssistantLaunchRequest: Codable {
    let startWhenPossible: Bool
    private let requestedAt: Date

    private static var url: URL? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: AppGroup.identifier)?
            .appendingPathComponent("voice-assistant-open.json")
    }

    static func request(startWhenPossible: Bool, now: Date = Date(), at url: URL? = url) {
        let request = Self(startWhenPossible: startWhenPossible, requestedAt: now)
        guard let url, let data = try? JSONEncoder().encode(request) else { return }
        try? data.write(to: url, options: [.atomic, .completeFileProtectionUnlessOpen])
    }

    static func consume(now: Date = Date(), at url: URL? = url) -> Self? {
        guard let url, let data = try? Data(contentsOf: url) else { return nil }
        try? FileManager.default.removeItem(at: url)
        guard let request = try? JSONDecoder().decode(Self.self, from: data),
              (-5...30).contains(now.timeIntervalSince(request.requestedAt)) else { return nil }
        return request
    }
}

enum VoiceAssistantDestination: String, AppEnum {
    case voice

    static var typeDisplayRepresentation: TypeDisplayRepresentation = "Reply AI screen"
    static var caseDisplayRepresentations: [Self: DisplayRepresentation] = [
        .voice: "Voice assistant"
    ]
}

/// Target membership is both app and widget. OpenIntent brings the app to the
/// foreground before the app's permission and recording flow can run.
struct OpenVoiceAssistantIntent: OpenIntent {
    static var title: LocalizedStringResource = "Open Reply AI Voice"
    static var description = IntentDescription("Open Reply AI to dictate an instruction.")

    @Parameter(title: "Screen")
    var target: VoiceAssistantDestination

    init() { target = .voice }

    @MainActor
    func perform() async throws -> some IntentResult {
        VoiceAssistantLaunchRequest.request(startWhenPossible: true)
        NotificationCenter.default.post(name: .voiceAssistantOpenRequested, object: nil)
        return .result()
    }
}

/// A direct, user-triggered recording action. LiveActivityIntent routes it to
/// the containing app; AudioRecordingIntent grants the system recording flow.
/// The app must create the Live Activity and activate capture before perform
/// returns. It never prompts for microphone/provider permission in background.
@available(iOS 18.0, *)
struct StartVoiceAssistantIntent: AudioRecordingIntent, LiveActivityIntent {
    static var title: LocalizedStringResource = "Start Reply AI Voice"
    static var description = IntentDescription("Start a voice instruction without opening Reply AI after first-time setup.")
    static var openAppWhenRun: Bool { false }
    static var authenticationPolicy: IntentAuthenticationPolicy { .requiresLocalDeviceAuthentication }

    @available(iOS 26.0, *)
    static var supportedModes: IntentModes { [.background, .foreground(.dynamic)] }

    @MainActor
    func perform() async throws -> IntentResultContainer<Never, Never, Never, Never> {
        #if AIREPLY_MAIN_APP
        // Directly await the app-owned singleton. Dispatching a notification
        // and returning would leave activation outside this authorized intent.
        let voice = VoiceAssistantController.shared
        do {
            try await voice.startFromControl()
        } catch let failure as VoiceAssistantControlStartError {
            // Control Center may suppress an intent error. Offer to show
            // setup or the failed turn, without silently retrying capture.
            guard #available(iOS 26.0, *), !Task.isCancelled,
                  systemContext.currentMode.canContinueInForeground else { throw failure }
            // The Control Center runner cannot present a second confirmation
            // dialog on some releases of iOS 26. The original tap already
            // authenticated the user. Only navigate; recording requires Start.
            do {
                try await continueInForeground(IntentDialog(stringLiteral: failure.message), alwaysConfirm: false)
            } catch {
                throw failure
            }
            guard !Task.isCancelled, !voice.isBusy else { return .result() }
            voice.open()
        }
        return .result()
        #else
        // This body is metadata-only in the widget. An unexpected execution
        // target must never try to open hardware or claim capture has begun.
        throw VoiceAssistantIntentSetupRequired()
        #endif
    }
}

private struct VoiceAssistantIntentSetupRequired: LocalizedError {
    var errorDescription: String? {
        String(localized: "Open Reply AI once to allow microphone access and voice processing.")
    }
}

struct StopVoiceAssistantIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Cancel voice session"
    static var isDiscoverable = false

    @Parameter(title: "Voice session")
    var sessionID: String

    init() { sessionID = "" }
    init(sessionID: String) { self.sessionID = sessionID }

    @MainActor
    func perform() async throws -> some IntentResult {
        // The private snapshot is intentionally unreadable while locked.
        // The session-bound, text-free command remains writable so Stop also
        // works from the Lock Screen; the app validates the session identity.
        guard !sessionID.isEmpty else { return .result() }
        _ = VoiceAssistantStore.shared.send(.init(kind: .stop, sessionID: sessionID))
        NotificationCenter.default.post(name: .voiceAssistantControlRequested, object: nil)
        return .result()
    }
}

struct PauseVoiceAssistantIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Pause recording"
    static var isDiscoverable = false

    @Parameter(title: "Voice session")
    var sessionID: String

    init() { sessionID = "" }
    init(sessionID: String) { self.sessionID = sessionID }

    @MainActor
    func perform() async throws -> some IntentResult {
        guard !sessionID.isEmpty else { return .result() }
        _ = VoiceAssistantStore.shared.send(.init(kind: .pause, sessionID: sessionID))
        NotificationCenter.default.post(name: .voiceAssistantControlRequested, object: nil)
        return .result()
    }
}

struct FinishVoiceAssistantIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Finish and generate response"
    static var isDiscoverable = false

    @Parameter(title: "Voice session")
    var sessionID: String

    init() { sessionID = "" }
    init(sessionID: String) { self.sessionID = sessionID }

    @MainActor
    func perform() async throws -> some IntentResult {
        guard !sessionID.isEmpty else { return .result() }
        _ = VoiceAssistantStore.shared.send(.init(kind: .finish, sessionID: sessionID))
        NotificationCenter.default.post(name: .voiceAssistantControlRequested, object: nil)
        return .result()
    }
}

@available(iOS 18.0, *)
struct AIReplyVoiceShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: StartVoiceAssistantIntent(),
            phrases: ["Start voice in \(.applicationName)", "Dictate with \(.applicationName)"],
            shortTitle: "Reply AI Voice",
            systemImageName: "mic.fill"
        )
        AppShortcut(
            intent: OpenVoiceAssistantIntent(),
            phrases: ["Open voice in \(.applicationName)"],
            shortTitle: "Set up Reply AI Voice",
            systemImageName: "mic.fill"
        )
    }
}
