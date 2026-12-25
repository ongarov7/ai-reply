import ActivityKit
import AVFoundation
import Observation
import OSLog
import UIKit

/// The main app is the sole microphone and snapshot owner. Extensions can
/// finish/stop a turn. Only the user-triggered AudioRecordingIntent can start
/// capture without presenting the app after foreground permission setup.
@MainActor @Observable
final class VoiceAssistantController {
    static let shared = VoiceAssistantController()
    var isPresented = false
    var snapshot = VoiceAssistantSnapshot(sessionID: UUID().uuidString, phase: .stopped)
    var level = 0.0
    var elapsed = 0.0
    var sourceMessage = ""
    var templateID: String?
    var languageCode = "auto"
    private(set) var isStarting = false
    var copy: VoiceAssistantCopy { .init(language: SharedSettings.shared.effectiveAppLanguage) }
    var isCapturing: Bool { snapshot.phase == .listening || snapshot.phase == .speechDetected }
    var isBusy: Bool { isStarting || isCapturing || snapshot.phase == .transcribing || snapshot.phase == .generating }
    var hasVoiceConsent: Bool { UserDefaults.standard.bool(forKey: "voiceAssistant.audioConsent.v1") }
    private(set) var microphoneAccessDenied = false

    @ObservationIgnored private let capture = VoiceAudioCapture()
    @ObservationIgnored private let store: VoiceAssistantStore
    @ObservationIgnored private let protectedDataAvailable: @MainActor () -> Bool
    @ObservationIgnored private let recordPermission: @MainActor () -> AVAudioApplication.recordPermission
    @ObservationIgnored private var needsRestore = false
    @ObservationIgnored private var client: VoiceTranscriptionClient?
    @ObservationIgnored private var connectionTask: Task<Void, Never>?
    @ObservationIgnored private var startTask: Task<Void, Never>?
    @ObservationIgnored private var captureTask: Task<Void, Never>?
    @ObservationIgnored private var recognitionTask: Task<String, Error>?
    @ObservationIgnored private var processingTask: Task<Void, Never>?
    @ObservationIgnored private var timer: Timer?
    @ObservationIgnored private var observers: [NSObjectProtocol] = []
    @ObservationIgnored private var audioObservers: [NSObjectProtocol] = []
    @ObservationIgnored private var signal: VoiceAssistantSignalObserver?
    @ObservationIgnored private var activity: Activity<VoiceAssistantAttributes>?
    @ObservationIgnored private var activityTask: Task<Void, Never>?
    @ObservationIgnored private var activityUpdateTask: Task<Void, Never>?
    @ObservationIgnored private let logger = Logger(subsystem: "kz.ai-reply", category: "VoiceAssistant")
    @ObservationIgnored private var lastActivityUpdate = Date.distantPast
    @ObservationIgnored private var startedAt = Date()
    @ObservationIgnored private var lastSpeechAt: Date?
    @ObservationIgnored private var processingDeadline: Date?
    @ObservationIgnored private var pcm = Data()
    @ObservationIgnored private var streamedPCMBytes = 0
    @ObservationIgnored private var backgroundTask = UIBackgroundTaskIdentifier.invalid
    /// Words recognized before a pause. A continued turn shows and sends
    /// them in front of the new speech.
    @ObservationIgnored private var transcriptPrefix = ""
    @ObservationIgnored private var liveTranscript = ""

    var isProcessing: Bool { snapshot.phase == .transcribing || snapshot.phase == .generating }
    var hasTranscript: Bool { !snapshot.transcript.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    /// A paused turn the user can continue or turn into a reply.
    var canContinuePausedTurn: Bool { snapshot.phase == .paused && hasTranscript && !isBusy }

    init(store: VoiceAssistantStore = .shared,
         recordPermission: @escaping @MainActor () -> AVAudioApplication.recordPermission = { AVAudioApplication.shared.recordPermission },
         protectedDataAvailable: @escaping @MainActor () -> Bool = { UIApplication.shared.isProtectedDataAvailable }) {
        self.store = store
        self.recordPermission = recordPermission
        self.protectedDataAvailable = protectedDataAvailable
        templateID = SharedSettings.shared.lastTemplateID
        if protectedDataAvailable() {
            if let saved = store.readSnapshot(), saved.phase == .responseReady {
                snapshot = saved
                sourceMessage = saved.sourceMessage
                templateID = saved.templateID
            } else {
                store.writeSnapshot(snapshot)
            }
            store.purge()
        } else {
            // Class B files cannot be reopened while locked. A failed read is
            // not evidence of an empty store: defer restore and all cleanup.
            needsRestore = true
        }
        // A terminated app never silently resumes microphone capture.
        let oldActivities = Activity<VoiceAssistantAttributes>.activities
        Task {
            for old in oldActivities { await old.end(nil, dismissalPolicy: .immediate) }
        }
        signal = VoiceAssistantSignalObserver(signals: [.command]) { [weak self] _ in
            Task { @MainActor in self?.readCommands() }
        }
        observers.append(NotificationCenter.default.addObserver(forName: UIApplication.protectedDataDidBecomeAvailableNotification,
                                                               object: nil, queue: .main) { [weak self] _ in
            Task { @MainActor in self?.refreshPublishedState() }
        })
        observers.append(NotificationCenter.default.addObserver(forName: .voiceAssistantConsentWithdrawn,
                                                               object: nil, queue: .main) { [weak self] _ in
            Task { @MainActor in self?.stop(clearPrivateContext: true) }
        })
    }

    // The audio session is process-wide. Bind notifications to the turn
    // that owns it, including events queued as the app leaves suspension.
    private func observeAudioSession(id: String) {
        let center = NotificationCenter.default
        for name in [AVAudioSession.interruptionNotification, AVAudioSession.mediaServicesWereResetNotification,
                     AVAudioSession.routeChangeNotification] {
            audioObservers.append(center.addObserver(forName: name, object: nil, queue: nil) { [weak self] note in
                let began = (note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt) == AVAudioSession.InterruptionType.began.rawValue
                let removed = (note.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt) == AVAudioSession.RouteChangeReason.oldDeviceUnavailable.rawValue
                if began || removed || note.name == AVAudioSession.mediaServicesWereResetNotification {
                    Task { @MainActor in self?.audioInterrupted(sessionID: id) }
                }
            })
        }
    }

    func audioInterrupted(sessionID: String) {
        guard snapshot.sessionID == sessionID, isCapturing || (isStarting && snapshot.phase == .ready) else { return }
        stop(phase: .paused, message: copy.interrupted)
    }

    private func stopCapture() {
        for observer in audioObservers { NotificationCenter.default.removeObserver(observer) }
        audioObservers.removeAll()
        capture.stop()
    }

    func open(startWhenPossible: Bool = false) {
        // A blocked Control Center intent opens this sheet without running
        // begin(). Show the way to Settings even on that first presentation.
        microphoneAccessDenied = recordPermission() == .denied
        isPresented = true
        if startWhenPossible && !isBusy {
            // A system shortcut is a new conversation context. Never reuse a
            // message pasted for a preceding turn without another paste.
            sourceMessage = ""
            templateID = SharedSettings.shared.lastTemplateID
        }
        if startWhenPossible && hasVoiceConsent && !microphoneAccessDenied && !isBusy { start() }
    }

    func start(onVoiceConsentRequired: (() -> Void)? = nil) {
        guard !isBusy, UIApplication.shared.applicationState == .active else { return }
        let id = prepareSession()
        startTask = Task { [weak self] in
            await self?.begin(id: id, onVoiceConsentRequired: onVoiceConsentRequired)
        }
    }

    func acceptVoiceConsentAndStart() {
        UserDefaults.standard.set(true, forKey: "voiceAssistant.audioConsent.v1")
        start()
    }

    /// Continues a paused turn as a new user-started recording: the words
    /// already recognized stay in front of the new ones and Done sends both.
    func continuePausedTurn() {
        guard canContinuePausedTurn, hasVoiceConsent, UIApplication.shared.applicationState == .active else { return }
        let id = prepareSession(continuing: snapshot.transcript)
        startTask = Task { [weak self] in await self?.begin(id: id) }
    }

    /// A paused turn becomes the instruction without recording more.
    func createReplyFromPausedTurn() {
        guard canContinuePausedTurn else { return }
        generateAgain(regeneration: false)
    }

    /// Cancel discards the turn: what was heard and any response go away;
    /// the message context entered for it stays for another try.
    func cancel() {
        stop(discardTurn: true)
    }

    /// Awaited directly by AudioRecordingIntent.perform(), within its system
    /// authorization context. No keyboard mailbox or generic background task
    /// can call this path or grant permission on the user's behalf.
    func startFromControl() async throws {
        let permission = recordPermission()
        guard hasVoiceConsent, permission == .granted else {
            if permission == .denied { throw VoiceAssistantControlStartError(message: copy.permission) }
            throw VoiceAssistantControlStartError(message: copy.controlSetupRequired)
        }
        guard AIReplyService.preflight(isSignedIn: AccountCredentials.isSignedIn,
                                       hasConsent: LegalConsentStore.hasAcceptedCurrentVersions()) == nil else {
            throw VoiceAssistantControlStartError(message: copy.signIn)
        }
        if isCapturing { finish(); return }
        guard !isBusy else { return }
        sourceMessage = ""
        templateID = SharedSettings.shared.lastTemplateID
        let id = prepareSession()
        await begin(id: id, systemControl: true)
        // A second tap or a keyboard command can finish the turn while
        // its first Activity update is still being delivered. Only surface
        // a failure that belongs to this start, including a system pause.
        guard snapshot.sessionID == id, snapshot.phase == .error || snapshot.phase == .paused,
              let message = snapshot.error else { return }
        throw VoiceAssistantControlStartError(message: message)
    }

    private func prepareSession(continuing prefix: String = "") -> String {
        needsRestore = false
        stop()
        let id = UUID().uuidString
        transcriptPrefix = prefix.trimmingCharacters(in: .whitespacesAndNewlines)
        liveTranscript = ""
        snapshot = VoiceAssistantSnapshot(sessionID: id, phase: .ready, transcript: transcriptPrefix,
                                          requestID: UUID().uuidString,
                                          sourceMessage: sourceMessage, templateID: templateID)
        isStarting = true
        startedAt = Date()
        publish(.ready)
        return id
    }

    private func begin(id: String, systemControl: Bool = false, onVoiceConsentRequired: (() -> Void)? = nil) async {
        defer {
            if snapshot.sessionID == id {
                isStarting = false
                startTask = nil
                // A cancelled system intent can stop awaiting setup without
                // delivering a keyboard Stop command. Close its preparation
                // activity and socket instead of leaving a stale ready task.
                if snapshot.phase == .ready { stop() }
            }
        }
        guard AIReplyService.preflight(isSignedIn: AccountCredentials.isSignedIn,
                                       hasConsent: LegalConsentStore.hasAcceptedCurrentVersions()) == nil else {
            fail(copy.signIn, id: id); return
        }
        let needsVoiceConfiguration = !AILimits.hasCachedVoiceConfiguration
        let supportsRealtime = AILimits.serverSupportsVoiceRealtimeTranscription
        guard needsVoiceConfiguration || supportsRealtime || AILimits.serverSupportsVoiceTranscription else {
            fail(copy.unavailable, id: id); return
        }
        var permission = recordPermission()
        if !systemControl, permission == .undetermined {
            let granted = await AVAudioApplication.requestRecordPermission()
            permission = granted ? .granted : .denied
            if granted {
                guard await returnedToForegroundAfterPermissionPrompt() else { return }
            }
        }
        guard !Task.isCancelled, snapshot.sessionID == id, isStarting else { return }
        guard permission == .granted else {
            if permission == .denied && !systemControl {
                stop()
                microphoneAccessDenied = true
            } else {
                fail(copy.permission, id: id)
            }
            return
        }
        // A permission dialog may outlive foreground activation.
        guard systemControl || UIApplication.shared.applicationState == .active else { stop(); return }
        // Device access and consent to send audio to OpenAI are separate choices.
        guard hasVoiceConsent else {
            onVoiceConsentRequired?()
            return
        }
        // AudioRecordingIntent requires a Live Activity throughout capture.
        // Request it BEFORE audio activation and before perform() returns.
        if let failure = beginActivity(), systemControl { fail(failure, id: id); return }
        observeAudioSession(id: id)
        do {
            // Activate while the recording intent is handling the system tap.
            // Token refresh and provider setup can take several seconds on mobile data.
            let stream = try capture.start(mixingWithOtherAudio: systemControl)
            pcm = Data(); elapsed = 0; startedAt = Date(); lastSpeechAt = nil
            streamedPCMBytes = 0
            publish(.listening)
            isStarting = false
            startTimer()
            if needsVoiceConfiguration || supportsRealtime {
                connectForRecognition(id: id, needsVoiceConfiguration: needsVoiceConfiguration)
            }
            captureTask = Task { [weak self] in
                guard let self else { return }
                do {
                    for try await chunk in stream {
                        guard snapshot.sessionID == id, !Task.isCancelled else { return }
                        let remaining = 40 * 48_000 - pcm.count
                        guard remaining > 0 else { break }
                        let audio = Data(chunk.pcm.prefix(remaining))
                        pcm.append(audio)
                        level = chunk.level
                        if chunk.level > 0.10 {
                            lastSpeechAt = Date()
                            if isCapturing { publish(.speechDetected, write: false) }
                        }
                        if connectionTask == nil, let client { try await sendPendingAudio(to: client, id: id) }
                    }
                } catch {
                    if !Task.isCancelled { fail(message(for: error), id: id) }
                }
            }
            // The Control Center action must not return with the old
            // Preparing state still displayed while capture is already live.
            await activityUpdateTask?.value
        } catch {
            let failure = error as NSError
            logger.error("voice microphone start failed domain=\(failure.domain, privacy: .public) code=\(failure.code)")
            fail(copy.interrupted, id: id)
        }
    }

    private func returnedToForegroundAfterPermissionPrompt() async -> Bool {
        let application = UIApplication.shared
        // The system can return permission before dismissing its alert.
        guard application.applicationState == .inactive else { return application.applicationState == .active }

        let (events, continuation) = AsyncStream<Bool>.makeStream()
        let center = NotificationCenter.default
        let activation = center.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { _ in
            continuation.yield(true)
            continuation.finish()
        }
        let background = center.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in
            continuation.yield(false)
            continuation.finish()
        }
        defer {
            center.removeObserver(activation)
            center.removeObserver(background)
        }
        var iterator = events.makeAsyncIterator()
        return await iterator.next() == true
    }

    private func connectForRecognition(id: String, needsVoiceConfiguration: Bool) {
        let requestID = snapshot.requestID ?? UUID().uuidString
        let languages = self.languages
        connectionTask = Task { [weak self] in
            guard let self else { return }
            defer {
                if !Task.isCancelled, snapshot.sessionID == id { connectionTask = nil }
            }
            do {
                // A fresh install can have no feature cache if bootstrap's
                // public config request was interrupted. Retry during capture.
                if needsVoiceConfiguration {
                    let config = try await AccountService().serverConfig()
                    guard !Task.isCancelled, snapshot.sessionID == id else { return }
                    AILimits.apply(config)
                    guard LegalConsentStore.hasAcceptedCurrentVersions() else { fail(copy.signIn, id: id); return }
                    guard AILimits.serverSupportsVoiceRealtimeTranscription else {
                        if !AILimits.serverSupportsVoiceTranscription { fail(copy.unavailable, id: id) }
                        return
                    }
                }
                let connection = VoiceTranscriptionClient()
                client = connection
                try await connection.connect(requestID: requestID, languages: languages)
                guard !Task.isCancelled, snapshot.sessionID == id, client === connection else {
                    await connection.close()
                    return
                }
                recognitionTask = Task { [self] in
                    do {
                        return try await connection.events { [weak self] delta in
                            await self?.received(delta: delta, id: id)
                        }
                    } catch {
                        if !Task.isCancelled { self.fail(self.message(for: error), id: id) }
                        throw error
                    }
                }
            } catch {
                // Only servers without the realtime feature use WAV. Do not
                // turn a streaming failure into a second transcription request.
                guard !Task.isCancelled, snapshot.sessionID == id else { return }
                fail(message(for: error), id: id)
            }
        }
    }

    private func sendPendingAudio(to connection: VoiceTranscriptionClient, id: String) async throws {
        while !Task.isCancelled, snapshot.sessionID == id, client === connection, streamedPCMBytes < pcm.count {
            // The backend accepts up to 64 KiB of decoded audio in one frame.
            let end = min(streamedPCMBytes + 64 * 1024, pcm.count)
            try await connection.append(pcm.subdata(in: streamedPCMBytes..<end))
            guard !Task.isCancelled, snapshot.sessionID == id, client === connection else { return }
            streamedPCMBytes = end
        }
    }

    private var languages: [String] {
        let allowed = ["ru", "kk", "en"]
        return allowed.contains(languageCode) ? [languageCode] + allowed.filter { $0 != languageCode } : allowed
    }

    private func received(delta: String, id: String) {
        guard snapshot.sessionID == id, isCapturing || snapshot.phase == .transcribing else { return }
        liveTranscript = String((liveTranscript + delta).prefix(4000))
        snapshot.transcript = Self.joined(transcriptPrefix, liveTranscript)
        if isCapturing && !delta.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            // Real recognition also counts as speech when a quiet microphone
            // falls below the local level threshold.
            lastSpeechAt = Date()
            if snapshot.phase == .listening { publish(.speechDetected, write: false) }
        }
        // Live Activity deliberately contains no recognized or copied text.
    }

    func finish() {
        guard isCapturing else { return }
        let id = snapshot.sessionID
        // Obtain processing time before releasing the background-audio reason
        // for execution; otherwise iOS can suspend between these operations.
        beginBackgroundWork()
        stopCapture()
        processingDeadline = Date().addingTimeInterval(70)
        publish(.transcribing)
        let pendingCapture = captureTask
        processingTask = Task { [weak self] in
            guard let self else { return }
            await pendingCapture?.value
            guard !Task.isCancelled, snapshot.sessionID == id, snapshot.phase == .transcribing else { return }
            do {
                let text: String
                if pcm.count < 24_000 {
                    // Nothing new after a pause: the words already recognized
                    // are the instruction. Close the unused turn uncommitted.
                    guard !transcriptPrefix.isEmpty else { throw VoiceTranscriptionClient.Failure.empty }
                    connectionTask?.cancel()
                    connectionTask = nil
                    recognitionTask?.cancel()
                    recognitionTask = nil
                    if let client {
                        self.client = nil
                        await client.close()
                    }
                    text = ""
                } else {
                    // Done can arrive before the socket is ready or before
                    // the next audio chunk gets a chance to flush the buffer.
                    await connectionTask?.value
                    guard !Task.isCancelled, snapshot.sessionID == id, snapshot.phase == .transcribing else { return }
                    if let client {
                        guard let recognitionTask else { throw VoiceTranscriptionClient.Failure.unavailable }
                        try await sendPendingAudio(to: client, id: id)
                        try Task.checkCancellation()
                        try await client.commit()
                        text = try await recognitionTask.value
                        await client.close()
                    } else {
                        text = try await VoiceTranscriptionClient.transcribe(pcm: pcm,
                            requestID: snapshot.requestID ?? UUID().uuidString, languages: languages)
                    }
                }
                guard !Task.isCancelled, snapshot.sessionID == id else { return }
                pcm.removeAll(keepingCapacity: false)
                snapshot.transcript = Self.joined(transcriptPrefix, text)
                try await generate(id: id, regeneration: false)
            } catch {
                if !Task.isCancelled { fail(message(for: error), id: id) }
            }
        }
    }

    func regenerate() {
        guard !isBusy, hasTranscript else { return }
        generateAgain(regeneration: true)
    }

    /// Generates from the instruction already on screen, under a new request
    /// identity, so a late answer to the previous request cannot replace it.
    private func generateAgain(regeneration: Bool) {
        processingTask?.cancel()
        releaseWork()
        let id = snapshot.sessionID
        snapshot.requestID = UUID().uuidString
        snapshot.response = ""
        snapshot.error = nil
        beginBackgroundWork()
        processingDeadline = Date().addingTimeInterval(45)
        startTimer()
        publish(.generating)
        processingTask = Task { [weak self] in
            guard let self else { return }
            do { try await generate(id: id, regeneration: regeneration) }
            catch { if !Task.isCancelled { fail(message(for: error), id: id) } }
        }
    }

    /// The instruction within `limit` Unicode scalars (what the server
    /// counts): whole when it fits, otherwise up to the last whole word.
    nonisolated static func fitted(_ text: String, limit: Int) -> String {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard limit > 0, trimmed.unicodeScalars.count > limit else { return trimmed }
        let head = String(String.UnicodeScalarView(trimmed.unicodeScalars.prefix(limit)))
        if let space = head.lastIndex(where: \.isWhitespace),
           head.distance(from: head.startIndex, to: space) > head.count / 2 {
            return String(head[..<space]).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        return head.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// The text before a pause and the text after it, one space apart.
    nonisolated static func joined(_ first: String, _ second: String) -> String {
        let head = first.trimmingCharacters(in: .whitespacesAndNewlines)
        let tail = second.trimmingCharacters(in: .whitespacesAndNewlines)
        if head.isEmpty { return tail }
        if tail.isEmpty { return head }
        return head + " " + tail
    }

    private func generate(id: String, regeneration: Bool) async throws {
        publish(.generating)
        let configuration = ProfileStore.shared.load()
        let language = SharedSettings.shared.effectiveAppLanguage
        let reply: GeneratedReply
        // A 40-second turn fits a voice-aware server whole; an older server's
        // typed limit cuts it after the last whole word instead of refusing it.
        let instruction = Self.fitted(snapshot.transcript, limit: AILimits.voiceInstructionCharacters())
        if snapshot.sourceMessage.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            reply = try await ComposeService().compose(.init(instruction: instruction, uiLanguage: language,
                isRegeneration: regeneration, inputLanguage: language.keyboardLanguage,
                grammaticalGender: configuration.profile.grammaticalGender, actionID: snapshot.requestID, isVoice: true))
        } else {
            guard let template = configuration.templates.first(where: { $0.id == snapshot.templateID }) ?? configuration.visibleTemplates.first else {
                throw AIReplyError.serviceUnavailable
            }
            reply = try await AIReplyService().generate(.init(message: snapshot.sourceMessage, template: template,
                configuration: configuration, uiLanguage: language, instruction: instruction,
                inputLanguage: language.keyboardLanguage, actionID: snapshot.requestID, isVoice: true))
        }
        guard !Task.isCancelled, snapshot.sessionID == id else { return }
        snapshot.response = reply.text
        publish(.responseReady)
        timer?.invalidate(); timer = nil
        processingDeadline = nil
        let completedRequest = snapshot.requestID
        await activityUpdateTask?.value
        // Brief, finite delivery confirmation. The processing background task
        // stays owned until this ends; the microphone is already released.
        try await Task.sleep(for: .seconds(3))
        guard !Task.isCancelled, snapshot.sessionID == id,
              snapshot.requestID == completedRequest, snapshot.phase == .responseReady else { return }
        releaseWork()
        endActivity()
    }

    func stop(phase: VoiceAssistantPhase = .stopped, message: String? = nil, clearPrivateContext: Bool = false,
              discardTurn: Bool = false) {
        startTask?.cancel(); startTask = nil; isStarting = false
        stopCapture()
        captureTask?.cancel(); captureTask = nil
        connectionTask?.cancel(); connectionTask = nil
        recognitionTask?.cancel(); recognitionTask = nil
        processingTask?.cancel(); processingTask = nil
        if let client { Task { await client.close() } }
        client = nil
        pcm.removeAll(keepingCapacity: false)
        level = 0
        elapsed = 0
        if clearPrivateContext {
            needsRestore = false
            sourceMessage = ""
            templateID = nil
            snapshot = VoiceAssistantSnapshot(sessionID: UUID().uuidString, phase: phase)
        } else if discardTurn {
            snapshot.transcript = ""
            snapshot.response = ""
        }
        if clearPrivateContext || discardTurn {
            transcriptPrefix = ""
            liveTranscript = ""
        }
        snapshot.error = message
        publish(phase)
        releaseWork()
        endActivity()
    }

    private func fail(_ message: String, id: String) {
        guard snapshot.sessionID == id else { return }
        stop(phase: .error, message: message)
    }

    private func readCommands() {
        for command in store.pendingCommands(sessionID: snapshot.sessionID) {
            defer { store.removeCommand(command) }
            switch command.kind {
            case .stop: stop(discardTurn: true)
            case .pause:
                guard isCapturing || isStarting else { continue }
                stop(phase: .paused)
            case .finish:
                guard isCapturing else { continue }
                // Done from a keyboard binds the result to that field for a
                // one-tap Insert, unless a copied message was already attached
                // from another field: that reply belongs to the other chat.
                if let keyboard = command.keyboardSessionID,
                   snapshot.keyboardSessionID == nil || snapshot.keyboardSessionID == keyboard {
                    snapshot.keyboardSessionID = keyboard
                }
                finish()
            case .regenerate:
                guard command.requestID == snapshot.requestID,
                      command.keyboardSessionID == snapshot.keyboardSessionID else { continue }
                regenerate()
            case .request, .context:
                guard isCapturing else { continue }
                snapshot.keyboardSessionID = command.keyboardSessionID
                if let source = command.sourceMessage { snapshot.sourceMessage = source; sourceMessage = source }
                if let template = command.templateID { snapshot.templateID = template; templateID = template }
                publish(snapshot.phase)
            }
        }
    }

    private func startTimer() {
        timer?.invalidate()
        let pulse = Timer(timeInterval: 0.5, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.tick() }
        }
        RunLoop.main.add(pulse, forMode: .common)
        timer = pulse
    }

    private func tick() {
        readCommands()
        if isCapturing {
            // A route reconfiguration can stop the engine without a
            // corresponding interruption. Never advertise a dead microphone.
            guard capture.isRunning else { audioInterrupted(sessionID: snapshot.sessionID); return }
            elapsed = Date().timeIntervalSince(startedAt)
            switch VoiceAssistantRecordingPolicy.decision(elapsed: elapsed, hasSpeech: lastSpeechAt != nil) {
            case .finish: finish(); return
            case .noSpeech:
                // A continued turn with nothing new keeps what was said.
                if transcriptPrefix.isEmpty { fail(copy.nothingHeard, id: snapshot.sessionID) }
                else { stop(phase: .paused) }
                return
            case .keepRecording: break
            }
            publish(snapshot.phase)
        }
        if let processingDeadline, Date() > processingDeadline { fail(copy.timedOut, id: snapshot.sessionID) }
    }

    private func publish(_ phase: VoiceAssistantPhase, write: Bool = true) {
        let changed = snapshot.phase != phase
        if changed { logger.info("voice phase \(phase.rawValue, privacy: .public)") }
        snapshot.phase = phase
        snapshot.updatedAt = Date()
        snapshot.expiresAt = Date().addingTimeInterval(180)
        if write && !needsRestore { store.writeSnapshot(snapshot) }
        guard changed || Date().timeIntervalSince(lastActivityUpdate) >= 1, let activity else { return }
        lastActivityUpdate = Date()
        let state = activityState
        let previous = activityUpdateTask
        activityUpdateTask = Task { [weak self] in
            await previous?.value
            guard !Task.isCancelled, self?.activity?.id == activity.id else { return }
            await activity.update(ActivityContent(state: state, staleDate: state.deadline))
        }
    }

    private var activityState: VoiceAssistantAttributes.ContentState {
        .init(phase: snapshot.phase.rawValue, level: level,
              deadline: isCapturing ? startedAt.addingTimeInterval(40) : (processingDeadline ?? Date().addingTimeInterval(45)),
              recordingStartedAt: isCapturing ? startedAt : nil)
    }

    func refreshPublishedState() {
        guard protectedDataAvailable() else { return }
        // Permission is device state, independent of the last turn. Changing
        // it must neither discard a ready reply nor restart the microphone.
        if isPresented { microphoneAccessDenied = recordPermission() == .denied }
        if needsRestore {
            needsRestore = false
            if let saved = store.readSnapshot(), saved.phase == .responseReady {
                snapshot = saved
                sourceMessage = saved.sourceMessage
                templateID = saved.templateID
            } else {
                // An interrupted/orphaned recording is never resumed on unlock.
                snapshot = VoiceAssistantSnapshot(sessionID: UUID().uuidString, phase: .stopped)
                sourceMessage = ""
                templateID = SharedSettings.shared.lastTemplateID
            }
        }
        store.purge()
        readCommands()
        guard snapshot.isFresh() else { stop(clearPrivateContext: true); return }
        store.writeSnapshot(snapshot)
    }

    /// A foreground session can still record without a Live Activity.
    /// The system recording intent must stop before opening the microphone.
    @discardableResult
    private func beginActivity() -> String? {
        guard ActivityAuthorizationInfo().areActivitiesEnabled else { return copy.liveActivityRequired }
        let activity: Activity<VoiceAssistantAttributes>
        do {
            let attributes = VoiceAssistantAttributes(sessionID: snapshot.sessionID, startedAt: startedAt,
                language: SharedSettings.shared.effectiveAppLanguage.rawValue)
            activity = try Activity.request(attributes: attributes,
                content: ActivityContent(state: activityState, staleDate: startedAt.addingTimeInterval(115)), pushType: nil)
        } catch {
            let failure = error as NSError
            logger.error("voice activity start failed domain=\(failure.domain, privacy: .public) code=\(failure.code)")
            return copy.activityStartFailed
        }
        self.activity = activity
        lastActivityUpdate = .distantPast
        let id = snapshot.sessionID
        activityTask = Task { [weak self] in
            for await state in activity.activityStateUpdates {
                guard !Task.isCancelled, let self, self.snapshot.sessionID == id else { return }
                if state == .dismissed || state == .ended {
                    self.audioInterrupted(sessionID: id)
                    return
                }
            }
        }
        return nil
    }

    private func endActivity() {
        activityTask?.cancel(); activityTask = nil
        activityUpdateTask?.cancel(); activityUpdateTask = nil
        guard let activity else { return }
        self.activity = nil
        let state = activityState
        Task { await activity.end(ActivityContent(state: state, staleDate: Date()), dismissalPolicy: .immediate) }
    }

    private func beginBackgroundWork() {
        guard backgroundTask == .invalid else { return }
        let requestID = snapshot.requestID
        backgroundTask = UIApplication.shared.beginBackgroundTask(withName: "Voice reply") { [weak self] in
            Task { @MainActor in
                guard let self, self.backgroundTask != .invalid, self.snapshot.requestID == requestID else { return }
                if self.snapshot.phase == .responseReady {
                    self.releaseWork()
                    self.endActivity()
                } else {
                    self.stop(phase: .error, message: self.copy.timedOut)
                }
            }
        }
    }

    private func releaseWork() {
        timer?.invalidate(); timer = nil
        processingDeadline = nil
        if backgroundTask != .invalid { UIApplication.shared.endBackgroundTask(backgroundTask); backgroundTask = .invalid }
    }

    private func message(for error: Error) -> String {
        let failure = error as NSError
        logger.error("voice failure domain=\(failure.domain, privacy: .public) code=\(failure.code) audioBytes=\(self.pcm.count)")
        if error is VoiceAudioCapture.Failure { return copy.interrupted }
        if let error = error as? AIReplyError {
            return AIReplyStrings.forLanguage(SharedSettings.shared.effectiveAppLanguage).message(for: error)
        }
        if let error = error as? APIError {
            // A Pro refusal says why, as a reply would: not "could not recognise".
            switch AccountReplyTransport.map(error) {
            case let pro where pro.isProAccess:
                return AIReplyStrings.forLanguage(SharedSettings.shared.effectiveAppLanguage).message(for: pro)
            default:
                return WatchVoiceStrings.forLanguage(SharedSettings.shared.effectiveAppLanguage).message(for: WatchTranscriber.failure(for: error))
            }
        }
        if case VoiceTranscriptionClient.Failure.empty = error { return copy.nothingHeard }
        if case VoiceTranscriptionClient.Failure.provider(let code) = error {
            if code == "VOICE_LIMIT_REACHED" { return copy.voiceLimit }
            if code == "UNAUTHORIZED" || code == "CONSENT_REQUIRED" { return copy.signIn }
        }
        if (error as? URLError)?.code == .notConnectedToInternet { return copy.offline }
        return copy.recordingFailed
    }
}

#if DEBUG
extension VoiceAssistantController {
    /// `-AIReplyDebugScreen voice -AIReplyDebugVoice <phase>`: the screen in
    /// that state with sample text, for design review in every language.
    /// `-AIReplyDebugVoiceActivity` also shows the Live Activity. Nothing
    /// records, nothing reaches the server, and only DEBUG builds have it.
    func showDebugState(_ phase: VoiceAssistantPhase, activity: Bool) {
        let russian = SharedSettings.shared.effectiveAppLanguage == .russian
        let instruction = russian ? "Ответь, что сегодня не получится, но завтра после обеда я свободен и могу встретиться"
            : "Say I can't make it today, but I'm free tomorrow afternoon and can meet"
        let reply = russian ? "Привет! Сегодня, к сожалению, не получится. Завтра после обеда я свободен — давай встретимся?"
            : "Hi! Sorry, today doesn't work for me. I'm free tomorrow afternoon — shall we meet then?"
        stop()
        var next = VoiceAssistantSnapshot(sessionID: "debug-" + phase.rawValue, phase: phase,
                                          requestID: "debug-request", sourceMessage: sourceMessage, templateID: templateID)
        switch phase {
        case .listening, .speechDetected, .transcribing, .generating, .paused: next.transcript = instruction
        case .responseReady: next.transcript = instruction; next.response = reply
        case .error: next.error = copy.recordingFailed
        case .ready, .stopped: break
        }
        if phase == .listening, DebugScreen.value(after: "-AIReplyDebugVoiceText") == "empty" { next.transcript = "" }
        snapshot = next
        elapsed = phase.isRecording ? 12 : 0
        level = phase.isRecording ? 0.6 : 0
        startedAt = Date().addingTimeInterval(-elapsed)
        if activity { beginActivity() }
    }
}
#endif

struct VoiceAssistantControlStartError: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

/// Silence is an utterance boundary, never permission to end the user's
/// recording session. Done/Cancel and the bounded safety limits own that flow.
enum VoiceAssistantRecordingPolicy {
    enum Decision: Equatable { case keepRecording, finish, noSpeech }
    static let maximumDuration: TimeInterval = 40
    static let initialSilenceLimit: TimeInterval = 20

    static func decision(elapsed: TimeInterval, hasSpeech: Bool) -> Decision {
        if !hasSpeech && elapsed >= initialSilenceLimit { return .noSpeech }
        if elapsed >= maximumDuration { return .finish }
        return .keepRecording
    }
}
