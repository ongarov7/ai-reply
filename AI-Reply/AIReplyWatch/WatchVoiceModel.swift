import Foundation
import Observation
import SwiftUI
import WatchKit

/// Everything the watch app does between the microphone and "ready on iPhone".
///
/// THE SHORT WAY, which is the default: a tap on the microphone, the words,
/// and nothing else. The recording ends by itself after a pause, the phone
/// turns it into text and hands it to the keyboard at once, and the reply
/// appears there. Reading the text first and tapping Send is a setting
/// (`reviewsBeforeSending`), and what happens anyway when the text cannot go
/// as it is.
@MainActor
@Observable
final class WatchVoiceModel {

    enum Stage: Equatable {
        case ready
        /// First use: what happens to the voice, before anything is recorded.
        case voiceConsent
        case listening
        /// The recording is on its way to text.
        case processing
        case review
        case sending
        /// In the system's queue: delivered when the phone can be reached.
        case queuedForLater
        /// On the phone, with no keyboard to take it.
        case waitingForKeyboard
        case sentToPhone
        case generating
        case completed(inserted: Bool)
        case failed(WatchVoiceFailure, limit: Int?)
    }

    /// Where the user is while nothing is being recorded or sent.
    enum Page: Equatable {
        case home
        /// A persona's screen: the copied message, the microphone and quick
        /// replies. What is said there is a reply as this persona.
        case persona(WatchTemplateChoice)
        case newMessage
    }

    /// The copied message on a persona's screen.
    enum Preview: Equatable {
        case loading
        case ready(String, isTruncated: Bool)
        case unavailable(PreviewProblem)
    }

    enum PreviewProblem: Equatable {
        case noPhone
        case noKeyboard
        case nothingCopied
        case pasteDenied
        case fullAccessRequired
        case tooLong
        case failed
    }

    struct RecentResult: Equatable {
        let requestID: String
        var inserted: Bool
        /// Only ever in memory, and only after "View result".
        var text: String?
    }

    private(set) var stage: Stage = .ready {
        didSet {
            #if DEBUG
            NSLog("[WatchVoice] stage %@", String(describing: stage))
            #endif
        }
    }
    /// The instruction: being reviewed and editable before it is sent, or
    /// on its way, for the screens that say so.
    var draft = ""
    /// `draft` was spoken into the microphone: it has a dictated turn's room.
    private(set) var isDraftDictated = false
    private(set) var listeningSeconds = 0
    /// How loud the microphone hears, 0 to 1, for the listening screen.
    private(set) var listeningLevel = 0.0
    private(set) var isReachable = false
    /// Whether `isReachable` is an answer yet. In the first moments after
    /// the app opens the link is simply not up, which is not "unreachable".
    private(set) var isLinkKnown = false
    private(set) var phone: WatchPhoneSnapshot?
    private(set) var recent: RecentResult?
    private(set) var hasVoiceConsent: Bool
    private(set) var page: Page = .home
    private(set) var preview: Preview = .loading
    /// The keyboard has taken a while: iOS may be asking about the paste.
    private(set) var isPreviewSlow = false

    var language: WatchVoiceLanguage {
        didSet {
            // The phone's language is a default, not the user's choice.
            guard !isAdoptingPhoneLanguage else { return }
            hasChosenLanguage = true
            save(language.rawValue, Key.language)
        }
    }
    var responseLanguage: WatchVoiceLanguage? { didSet { save(responseLanguage?.rawValue, Key.responseLanguage) } }
    var length: WatchVoiceLength? { didSet { save(length?.rawValue, Key.length) } }
    /// Read the recognised text and tap Send, as the first versions did.
    /// Off, the default: what is said goes straight to the keyboard.
    var reviewsBeforeSending: Bool { didSet { defaults.set(reviewsBeforeSending, forKey: Key.review) } }
    /// A dictation ends by itself after a pause. Done still ends it sooner.
    var stopsAfterPause: Bool { didSet { defaults.set(stopsAfterPause, forKey: Key.stopsAfterPause) } }

    /// The app's language on the phone, which this app follows.
    var locale: Locale {
        phone?.appLanguage.map { Locale(identifier: $0) } ?? .autoupdatingCurrent
    }

    @ObservationIgnored private let client = WatchConnectivityClient()
    @ObservationIgnored private let recorder = WatchAudioRecorder()
    @ObservationIgnored private let defaults = UserDefaults.standard

    @ObservationIgnored private var currentRequestID: String?
    /// The command a recording becomes on the phone, chosen here before the
    /// text exists, so that Cancel and the status can name it.
    @ObservationIgnored private var pendingCommandID: String?
    /// The phone acknowledged this request, so a new attempt is a new request.
    @ObservationIgnored private var wasAcknowledged = false
    @ObservationIgnored private var currentRecording: WatchRecording?
    @ObservationIgnored private var isForeground = true
    @ObservationIgnored private var pollTask: Task<Void, Never>?
    @ObservationIgnored private var listenTask: Task<Void, Never>?
    @ObservationIgnored private var transcriptionTimeout: Task<Void, Never>?
    @ObservationIgnored private var hasChosenLanguage: Bool
    @ObservationIgnored private var isAdoptingPhoneLanguage = false
    /// Between the tap on Speak and the recorder running: a second tap waits.
    @ObservationIgnored private var isStartingListening = false
    /// How far the current request has got, so a late message cannot move
    /// the screen back (a queued "ready" after a live "inserted").
    @ObservationIgnored private var statusRank = -1
    /// The `.previewRequest` behind what the persona's screen shows.
    @ObservationIgnored private var previewID: String?
    @ObservationIgnored private var previewTask: Task<Void, Never>?
    /// Takes "inserted on iPhone" off the screen by itself.
    @ObservationIgnored private var dismissTask: Task<Void, Never>?
    @ObservationIgnored private var reachabilityTask: Task<Void, Never>?
    /// Hears the pause that ends the recording in progress.
    @ObservationIgnored private var silence = WatchVoiceSilenceDetector()
    /// The dictation on its way is shown before it goes: the user asked for
    /// that, or no voice was heard in it.
    @ObservationIgnored private var reviewsDictation = false

    private enum Key {
        static let language = "watch.language"
        static let responseLanguage = "watch.responseLanguage"
        static let length = "watch.length"
        static let voiceConsent = "watch.voiceConsent"
        static let review = "watch.reviewBeforeSending"
        static let stopsAfterPause = "watch.stopsAfterPause"
    }

    init() {
        let defaults = UserDefaults.standard
        let stored = defaults.string(forKey: Key.language).flatMap(WatchVoiceLanguage.init(rawValue:))
        hasChosenLanguage = stored != nil
        language = stored ?? Self.systemLanguage
        responseLanguage = defaults.string(forKey: Key.responseLanguage).flatMap(WatchVoiceLanguage.init(rawValue:))
        length = defaults.string(forKey: Key.length).flatMap(WatchVoiceLength.init(rawValue:))
        hasVoiceConsent = defaults.string(forKey: Key.voiceConsent) == WatchVoice.voiceConsentVersion
        reviewsBeforeSending = defaults.bool(forKey: Key.review)
        stopsAfterPause = defaults.object(forKey: Key.stopsAfterPause) as? Bool ?? true

        client.onEvent = { [weak self] event in
            Task { @MainActor in self?.handle(event) }
        }
        client.start()
        noteLink()
        #if DEBUG
        runSmokeTestIfRequested()
        #endif
    }

    #if DEBUG
    /// `-AIReplyWatchSmokeTest`: the real microphone path with no taps,
    /// because a Watch simulator cannot be driven from the command line.
    private func runSmokeTestIfRequested() {
        guard CommandLine.arguments.contains("-AIReplyWatchSmokeTest") else { return }
        defaults.set(WatchVoice.voiceConsentVersion, forKey: Key.voiceConsent)
        hasVoiceConsent = true
        // `-AIReplyWatchReview`: the text is read and sent by a tap, as the
        // setting does. Without it a dictation goes by itself.
        reviewsBeforeSending = CommandLine.arguments.contains("-AIReplyWatchReview")
        // Slower with `-AIReplyWatchDemo`, for screenshots of each stage.
        let pause: TimeInterval = CommandLine.arguments.contains("-AIReplyWatchDemo") ? 6 : 3
        // `-AIReplyWatchListen 20`: a longer recording, sent in several parts.
        let listen = CommandLine.arguments.firstIndex(of: "-AIReplyWatchListen")
            .flatMap { CommandLine.arguments.indices.contains($0 + 1) ? TimeInterval(CommandLine.arguments[$0 + 1]) : nil } ?? pause
        // `-AIReplyWatchPersona 0`: that persona's screen first, as a tap.
        // `-AIReplyWatchQuick polite`: a quick reply instead of the microphone.
        let persona = CommandLine.arguments.firstIndex(of: "-AIReplyWatchPersona")
            .flatMap { CommandLine.arguments.indices.contains($0 + 1) ? Int(CommandLine.arguments[$0 + 1]) : nil }
        let quick = CommandLine.arguments.firstIndex(of: "-AIReplyWatchQuick")
            .flatMap { CommandLine.arguments.indices.contains($0 + 1) ? WatchQuickReply(rawValue: CommandLine.arguments[$0 + 1]) : nil }
        Task {
            try? await Task.sleep(for: .seconds(pause + 1))
            if let persona {
                for _ in 0..<20 where !personasAreFromPhone {
                    await refreshStatus()
                    try? await Task.sleep(for: .milliseconds(500))
                }
                guard personas.indices.contains(persona) else {
                    NSLog("[WatchVoice] smoke: no persona %d", persona)
                    return
                }
                openPersona(personas[persona])
                for _ in 0..<40 where preview == .loading {
                    try? await Task.sleep(for: .milliseconds(500))
                }
                switch preview {
                case .ready(let text, _): NSLog("[WatchVoice] smoke: preview ready, %d characters", text.count)
                default: NSLog("[WatchVoice] smoke: preview %@", String(describing: preview))
                }
                // `-AIReplyWatchOnlyOpen`: stays on the persona's screen.
                if CommandLine.arguments.contains("-AIReplyWatchOnlyOpen") { return }
                try? await Task.sleep(for: .seconds(pause))
            }
            if let quick {
                NSLog("[WatchVoice] smoke: quick %@, session %@", quick.rawValue, phone?.keyboardSessionID ?? "none")
                useQuickReply(quick)
                guard reviewsBeforeSending else { return }
                try? await Task.sleep(for: .seconds(pause))
                send()
                return
            }
            startListening()
            try? await Task.sleep(for: .seconds(listen))
            NSLog("[WatchVoice] smoke: stop, session %@", phone?.keyboardSessionID ?? "none")
            stopListening()
            // By itself from here, unless the text is to be read first. A
            // simulator's microphone hears a room with nobody speaking.
            reviewsDictation = reviewsBeforeSending
            guard reviewsBeforeSending else { return }
            for _ in 0..<40 where stage != .review {
                try? await Task.sleep(for: .milliseconds(500))
            }
            try? await Task.sleep(for: .seconds(pause / 3 + (pause > 3 ? 4 : 0)))
            NSLog("[WatchVoice] smoke: send, session %@", phone?.keyboardSessionID ?? "none")
            send()
        }
    }
    #endif

    private static var systemLanguage: WatchVoiceLanguage {
        for identifier in Locale.preferredLanguages {
            if let match = WatchVoiceLanguage(rawValue: String(identifier.prefix(2)).lowercased()) { return match }
        }
        return .english
    }

    private func save(_ value: String?, _ key: String) {
        defaults.set(value, forKey: key)
    }

    // MARK: What the screen offers

    /// The phone can be messaged, or the link is still coming up: only a
    /// phone known to be out of reach is said to be.
    var isPhoneAvailable: Bool { isReachable || !isLinkKnown }

    /// The microphone: the server path, unless the phone said it has none
    /// or is known to be out of reach.
    var canUseMicrophone: Bool {
        isPhoneAvailable && phone?.transcriptionAvailable != false
    }

    /// The personas on the keyboard's row, in its order, or the four the
    /// app starts with while the phone has said nothing yet.
    var personas: [WatchTemplateChoice] {
        if let templates = phone?.templates, !templates.isEmpty { return templates }
        return Self.builtInPersonas
    }

    /// Whether `personas` are the phone's own, custom ones included.
    var personasAreFromPhone: Bool { phone?.templates.isEmpty == false }

    private static var builtInPersonas: [WatchTemplateChoice] {
        [
            WatchTemplateChoice(id: "friend", name: String(localized: "watch.persona.friend"), symbol: "person.2"),
            WatchTemplateChoice(id: "client", name: String(localized: "watch.persona.client"), symbol: "person"),
            WatchTemplateChoice(id: "work", name: String(localized: "watch.persona.work"), symbol: "briefcase"),
            WatchTemplateChoice(id: "business", name: String(localized: "watch.persona.business"),
                                symbol: "person.line.dotted.person"),
        ]
    }

    /// A reply on a persona's screen; a new message on its own screen.
    private var mode: WatchVoiceMode {
        page == .newMessage ? .newMessage : .reply
    }

    /// nil on the home screen: the persona the keyboard last used.
    private var templateID: String? {
        if case .persona(let choice) = page { return choice.id }
        return nil
    }

    private var currentOptions: WatchVoiceOptions {
        WatchVoiceOptions(mode: mode, templateID: templateID, responseLanguage: responseLanguage, length: length)
    }

    /// The message a persona's screen shows is the one to answer, named by
    /// the ask that fetched it.
    private var shownPreviewID: String? {
        if case .ready = preview, mode == .reply { return previewID }
        return nil
    }

    // MARK: Pages

    func openPersona(_ choice: WatchTemplateChoice) {
        guard stage == .ready else { return }
        page = .persona(choice)
        loadPreview()
    }

    func openNewMessage() {
        guard stage == .ready else { return }
        stopPreview()
        page = .newMessage
    }

    func goHome() {
        guard stage == .ready else { return }
        stopPreview()
        page = .home
    }

    // MARK: The copied message

    /// Asks the phone for the copied message, and again every second while
    /// the keyboard reads it or is not open yet, for half a minute, on
    /// screen only. "Refresh" starts over.
    func loadPreview() {
        guard case .persona = page else { return }
        previewTask?.cancel()
        let id = WatchVoiceIdentifier.make()
        previewID = id
        preview = .loading
        isPreviewSlow = false
        previewTask = Task { [weak self] in
            var waited: TimeInterval = 0
            while let self, self.previewID == id, !Task.isCancelled {
                if self.client.isReachable,
                   let reply = try? await self.client.request(.request(.previewRequest, requestID: id)) {
                    guard self.previewID == id, !Task.isCancelled else { return }
                    if let snapshot = reply.phone { self.apply(snapshot) }
                    if let answer = reply.preview {
                        if self.show(answer) { return }
                    } else {
                        // An older phone, or a refusal.
                        self.preview = .unavailable(.failed)
                        return
                    }
                } else {
                    guard self.previewID == id, !Task.isCancelled else { return }
                    if !self.client.isReachable { self.preview = .unavailable(.noPhone) }
                }
                waited += WatchVoiceDelivery.previewPollInterval
                if waited >= 3, self.preview == .loading { self.isPreviewSlow = true }
                guard waited < WatchVoiceDelivery.previewPollLimit, self.isForeground else {
                    if self.preview == .loading { self.preview = .unavailable(.failed) }
                    self.previewTask = nil
                    return
                }
                try? await Task.sleep(for: .seconds(WatchVoiceDelivery.previewPollInterval))
            }
        }
    }

    /// Shows the phone's answer; true when there is nothing more to wait for.
    private func show(_ answer: WatchSourcePreview) -> Bool {
        switch answer.state {
        case .pending:
            return false
        case .ready:
            preview = .ready(answer.text ?? "", isTruncated: answer.isTruncated)
            WKInterfaceDevice.current().play(.click)
            return true
        case .noKeyboard:
            // Asked again: it shows up as soon as the keyboard is opened.
            preview = .unavailable(.noKeyboard)
            return false
        case .nothingCopied:      preview = .unavailable(.nothingCopied)
        case .pasteDenied:        preview = .unavailable(.pasteDenied)
        case .fullAccessRequired: preview = .unavailable(.fullAccessRequired)
        case .tooLong:            preview = .unavailable(.tooLong)
        case .unavailable:        preview = .unavailable(.failed)
        }
        return true
    }

    private func stopPreview() {
        previewTask?.cancel()
        previewTask = nil
        previewID = nil
        preview = .loading
    }

    // MARK: Quick replies

    /// A ready-made instruction: one tap, sent like a dictated one.
    func useQuickReply(_ quick: WatchQuickReply) {
        guard stage == .ready else { return }
        didProduceInstruction(quick.instruction(in: language))
    }

    // MARK: Lifecycle

    func scenePhaseChanged(_ phase: ScenePhase) {
        isForeground = phase == .active
        guard phase == .active else {
            pollTask?.cancel()
            pollTask = nil
            previewTask?.cancel()
            previewTask = nil
            // Lowering the wrist is `.inactive` and keeps recording. Only
            // really leaving the app ends it, keeping what was said: it goes
            // on as a tap on Done would have sent it.
            if phase == .background, stage == .listening { stopListening() }
            return
        }
        noteLink()
        // Also wakes the phone's app, so a recording finds it running.
        Task { await refreshStatus() }
        resumePollingIfNeeded()
        // Back on a persona's screen: what is copied may have changed.
        if stage == .ready, case .persona = page, previewTask == nil {
            if case .ready = preview {} else { loadPreview() }
        }
    }

    private func handle(_ event: WatchConnectivityClient.Event) {
        switch event {
        case .activated, .reachabilityChanged:
            noteLink()
            if phone == nil, let snapshot = client.lastPhoneSnapshot { apply(snapshot) }
            if client.isReachable { Task { await refreshStatus() } }
        case .envelope(let envelope):
            receive(envelope)
        }
    }

    /// Reads the link. "Reachable" is believed at once; "not reachable" only
    /// after it has stayed so for a moment, because the link drops for an
    /// instant whenever the app opens or the wrist comes up, and an error
    /// about that would be about nothing.
    private func noteLink() {
        reachabilityTask?.cancel()
        reachabilityTask = nil
        if client.isReachable {
            isReachable = true
            isLinkKnown = true
            return
        }
        reachabilityTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(1500))
            guard !Task.isCancelled, let self else { return }
            self.reachabilityTask = nil
            self.isReachable = self.client.isReachable
            self.isLinkKnown = self.isReachable || self.client.isActivated
        }
    }

    /// The link to the phone, given a few seconds to come up.
    private func waitForPhone() async -> Bool {
        var waited: TimeInterval = 0
        while !client.isReachable, waited < WatchVoiceDelivery.reachabilityGrace {
            try? await Task.sleep(for: .milliseconds(250))
            waited += 0.25
        }
        return client.isReachable
    }

    /// Asks the phone what is going on, which wakes its app if need be: the
    /// only way to learn about a keyboard on screen. Bounded by its callers.
    func refreshStatus() async {
        guard client.isReachable else { return }
        let id = currentRequestID ?? pendingCommandID ?? WatchVoiceIdentifier.make()
        if let reply = try? await client.request(.request(.statusRequest, requestID: id)) { receive(reply) }
    }

    private func apply(_ snapshot: WatchPhoneSnapshot) {
        phone = snapshot
        if !hasChosenLanguage, let code = snapshot.appLanguage, let match = WatchVoiceLanguage(rawValue: code) {
            isAdoptingPhoneLanguage = true
            language = match
            isAdoptingPhoneLanguage = false
        }
    }

    // MARK: Microphone

    /// Speak: the disclosure comes first, then the system's microphone prompt.
    func speakTapped() {
        guard hasVoiceConsent else {
            stage = .voiceConsent
            return
        }
        startListening()
    }

    /// Explicit permission before a voice goes to a third-party AI.
    func acceptVoiceConsent() {
        defaults.set(WatchVoice.voiceConsentVersion, forKey: Key.voiceConsent)
        hasVoiceConsent = true
        stage = .ready
        startListening()
    }

    func declineVoiceConsent() {
        stage = .ready
    }

    /// Nothing recorded before this may leave the watch afterwards.
    func withdrawVoiceConsent() {
        if stage == .listening { cancelListening() }
        // Also takes back a dictation the phone is still turning into text.
        if stage == .processing { cancel() }
        discardRecording()
        defaults.removeObject(forKey: Key.voiceConsent)
        hasVoiceConsent = false
    }

    /// The user's tap on the microphone. Nothing listens before or after.
    ///
    /// It does not wait for the phone: the recording starts at once, and the
    /// link has until the last word to come up. Only a phone already known
    /// to be out of reach stops it here, before anything is said in vain.
    func startListening() {
        guard stage == .ready || isFailed, !isStartingListening else { return }
        guard isPhoneAvailable else {
            fail(.phoneUnreachable)
            return
        }
        // A new recording: whatever the last request was, it is over here.
        discardRecording()
        dismissTask?.cancel()
        draft = ""
        isDraftDictated = false
        currentRequestID = nil
        pendingCommandID = nil
        statusRank = -1
        isStartingListening = true
        // Wakes the phone's app while the user is still speaking, so that
        // the recording finds it running.
        Task { await refreshStatus() }
        Task {
            defer { isStartingListening = false }
            guard await recorder.requestPermission() else {
                fail(.microphoneDenied)
                return
            }
            do {
                try recorder.start()
            } catch {
                fail(.transcriptionFailed)
                return
            }
            listeningSeconds = 0
            listeningLevel = 0
            stage = .listening
            WKInterfaceDevice.current().play(.start)
            listenTask?.cancel()
            listenTask = Task { await followRecording() }
        }
    }

    /// While recording: the clock and the meter on screen, the 40-second
    /// limit, and the pause that ends a dictation by itself.
    private func followRecording() async {
        silence = WatchVoiceSilenceDetector()
        while stage == .listening, !Task.isCancelled {
            try? await Task.sleep(for: .milliseconds(100))
            guard !Task.isCancelled, stage == .listening else { return }
            let elapsed = recorder.elapsed
            let seconds = Int(elapsed)
            if seconds != listeningSeconds { listeningSeconds = seconds }
            guard recorder.isRecording else {
                // The 40-second limit: the recorder stopped by itself.
                stopListening()
                return
            }
            guard let level = recorder.level else { continue }
            #if DEBUG
            // Every reading, for tuning the pause on a real wrist.
            if CommandLine.arguments.contains("-AIReplyWatchLevels") {
                NSLog("[WatchVoice] level %.1f dB at %.2f s", level, elapsed)
            }
            #endif
            let meter = (WatchVoiceSilenceDetector.meter(level) * 10).rounded() / 10
            if meter != listeningLevel { listeningLevel = meter }
            if silence.add(level: level, at: elapsed), stopsAfterPause {
                stopListening(byItself: true)
                return
            }
        }
    }

    /// Done, the 40-second limit, or the pause after the last word.
    func stopListening() {
        stopListening(byItself: false)
    }

    private func stopListening(byItself: Bool) {
        guard stage == .listening else { return }
        listenTask?.cancel()
        listenTask = nil
        #if DEBUG
        // What the microphone heard, for tuning the pause on a real wrist.
        NSLog("[WatchVoice] recording ends at %.1f s %@: %.1f s of speech, background %.0f dB, loudest %.0f dB",
              recorder.elapsed, byItself ? "after a pause" : "by Done or the limit", silence.spoken,
              silence.background ?? -160, silence.loudest ?? -160)
        #endif
        guard let recording = recorder.stop() else {
            fail(.nothingHeard)
            return
        }
        WKInterfaceDevice.current().play(.stop)
        currentRecording = recording
        reviewsDictation = reviewsBeforeSending || silence.heardOnlyNoise
        stage = .processing
        Task { await upload(recording) }
    }

    func cancelListening() {
        listenTask?.cancel()
        listenTask = nil
        recorder.cancel()
        stage = .ready
    }

    /// Sends the recording in parts on the channel that wakes the phone app.
    /// Every await is followed by a check that this recording is still the
    /// one on screen: Cancel or a new recording ends it.
    ///
    /// Unless the text is to be read first, the recording names the command
    /// it becomes (`pendingCommandID`): the phone hands the text to the
    /// keyboard itself, and from the last part on nothing depends on this
    /// app being awake - the wrist is usually on its way down by then.
    private func upload(_ recording: WatchRecording) async {
        func isCurrent() -> Bool { currentRecording?.requestID == recording.requestID && stage == .processing }
        // Time to hand the recording over even if the wrist goes down now.
        let time = WatchBackgroundTime(reason: "kz.ai-reply.watch.voice-upload")
        defer { time.end() }

        guard await waitForPhone() else {
            if isCurrent() { fail(.phoneUnreachable) }
            return
        }
        guard isCurrent() else { return }
        guard let audio = try? Data(contentsOf: recording.file) else {
            discardRecording()
            fail(.nothingHeard)
            return
        }
        // The same identifier on a retry, so the phone queues it once.
        let commandID = reviewsDictation ? nil : (pendingCommandID ?? WatchVoiceIdentifier.make())
        pendingCommandID = commandID
        let options = currentOptions
        let shown = shownPreviewID

        let parts = WatchVoiceAudioAssembly.split(audio)
        for (index, part) in parts.enumerated() {
            var envelope = WatchVoiceEnvelope(requestID: recording.requestID, type: .transcribe, createdAt: Date(), source: .watch,
                                              language: language, audioMilliseconds: recording.milliseconds,
                                              audioPart: index, audioParts: parts.count)
            if let commandID {
                envelope.commandID = commandID
                envelope.options = options
                envelope.previewID = shown
            }
            var attempt = 1
            while true {
                do {
                    let answer = try await client.sendAudio(try WatchVoiceAudioPacket.encode(envelope, audio: part))
                    guard isCurrent() else { return }
                    if let failure = answer.failure {
                        if !failure.offersRetry { discardRecording() }
                        fail(failure)
                        return
                    }
                    break
                } catch {
                    #if DEBUG
                    NSLog("[WatchVoice] part %d of %d (%d bytes) not delivered: %@", index + 1, parts.count, part.count, String(describing: error))
                    #endif
                    guard isCurrent() else { return }
                    guard attempt < WatchVoiceDelivery.audioPartAttempts, client.isReachable else {
                        fail(client.isReachable ? .transcriptionFailed : .phoneUnreachable)
                        return
                    }
                    attempt += 1
                    try? await Task.sleep(for: .seconds(1))
                    guard isCurrent() else { return }
                }
            }
        }
        // Upload and speech recognition for 40 seconds of audio.
        transcriptionTimeout?.cancel()
        transcriptionTimeout = Task { [weak self] in
            try? await Task.sleep(for: .seconds(60))
            guard !Task.isCancelled, let self, self.currentRecording?.requestID == recording.requestID,
                  self.stage == .processing else { return }
            self.fail(.transcriptionFailed)
        }
        // The phone's word about the text can be lost while the wrist is
        // down. The state of the command it became says the same thing.
        if commandID != nil { startPolling() }
    }

    private func receiveTranscript(_ envelope: WatchVoiceEnvelope) {
        // Followed already, from the command's state: the words are still
        // worth showing.
        if let commandID = envelope.commandID, commandID == currentRequestID, draft.isEmpty,
           let text = envelope.instruction {
            draft = text
        }
        guard envelope.requestID == currentRecording?.requestID, stage == .processing else { return }
        transcriptionTimeout?.cancel()
        if let failure = envelope.failure {
            if !failure.offersRetry { discardRecording() }
            fail(failure)
            return
        }
        let text = (envelope.instruction ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else {
            discardRecording()
            fail(.nothingHeard)
            return
        }
        if let commandID = envelope.commandID, commandID == pendingCommandID, let status = envelope.deliveryStatus {
            // Already with the keyboard: nothing to send, only to follow.
            follow(commandID, text: text)
            applyStatus(.status(requestID: commandID, status: status))
            return
        }
        // An older phone, or one that could not queue it: the text is here,
        // and goes the way typed text does.
        discardRecording()
        pendingCommandID = nil
        didProduceInstruction(text, dictated: true)
    }

    /// The phone queued the dictation for the keyboard: from here it is a
    /// sent command like any other.
    private func follow(_ commandID: String, text: String?) {
        transcriptionTimeout?.cancel()
        discardRecording()
        if let text { draft = text }
        isDraftDictated = true
        currentRequestID = commandID
        pendingCommandID = nil
        wasAcknowledged = true
        statusRank = -1
        stage = .sending
        WKInterfaceDevice.current().play(.success)
        startPolling()
    }

    private func discardRecording() {
        if let currentRecording {
            client.cancelQueued(requestID: currentRecording.requestID)
            try? FileManager.default.removeItem(at: currentRecording.file)
        }
        currentRecording = nil
    }

    /// Text from the server, from typing or Apple's dictation, or a quick
    /// reply. It goes to the keyboard at once. It is shown to be read first
    /// only when the user asked for that, when the microphone heard no voice
    /// in the recording it came from, or when it cannot go as it is.
    func didProduceInstruction(_ text: String, dictated: Bool = false) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        dismissTask?.cancel()
        draft = trimmed
        isDraftDictated = dictated
        currentRequestID = nil
        wasAcknowledged = false
        statusRank = -1
        guard (dictated ? reviewsDictation : reviewsBeforeSending) || isDraftTooLong else {
            send()
            return
        }
        stage = .review
        // So the screen knows the limits in force now.
        Task { await refreshStatus() }
    }

    // MARK: Sending

    /// The longest instruction this request can carry, when known. A
    /// dictated one has a dictated turn's room, with the watch's notes
    /// already taken off by the phone. For a typed one "Long" adds a
    /// sentence of up to 41 characters on the iPhone.
    var instructionLimit: Int? {
        if isDraftDictated, let limit = phone?.voiceInstructionLimit { return limit }
        guard mode == .reply, let limit = phone?.replyInstructionLimit else { return nil }
        return length == .long ? max(40, limit - 42) : limit
    }

    var isDraftTooLong: Bool {
        guard let limit = instructionLimit else { return false }
        return draft.trimmingCharacters(in: .whitespacesAndNewlines).unicodeScalars.count > limit
    }

    func send() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !isDraftTooLong else { return }
        // An attempt the phone may not have seen keeps its identifier, so
        // a duplicate is recognised. Anything else is a new action.
        let id = (currentRequestID != nil && !wasAcknowledged) ? currentRequestID! : WatchVoiceIdentifier.make()
        currentRequestID = id
        wasAcknowledged = false
        stage = .sending
        let envelope = WatchVoiceEnvelope.command(requestID: id, instruction: text, language: language, options: currentOptions,
                                                  keyboardSessionID: phone?.keyboardSessionID, previewID: shownPreviewID,
                                                  dictated: isDraftDictated ? true : nil)
        Task { await deliver(envelope) }
    }

    private func deliver(_ envelope: WatchVoiceEnvelope) async {
        // The link may be an instant away, as when the app has just opened.
        // A phone known to be out of reach is not waited for.
        if !client.isReachable, !isLinkKnown { _ = await waitForPhone() }
        guard currentRequestID == envelope.requestID else { return }
        var attempt = 1
        while client.isReachable {
            do {
                let reply = try await client.request(envelope)
                guard currentRequestID == envelope.requestID else { return }
                wasAcknowledged = true
                WKInterfaceDevice.current().play(.success)
                receive(reply)
                startPolling()
                return
            } catch {
                guard currentRequestID == envelope.requestID else { return }
                guard case .retry(let delay) = WatchVoiceDelivery.step(afterAttempt: attempt, isReachable: client.isReachable) else { break }
                try? await Task.sleep(for: .seconds(delay))
                attempt += 1
            }
        }
        guard currentRequestID == envelope.requestID else { return }
        do {
            try client.enqueue(envelope)
            stage = .queuedForLater
            WKInterfaceDevice.current().play(.click)
        } catch {
            fail(.invalidRequest)
        }
    }

    private func receive(_ envelope: WatchVoiceEnvelope) {
        if let snapshot = envelope.phone { apply(snapshot) }
        if envelope.type == .transcript {
            receiveTranscript(envelope)
            return
        }
        guard envelope.type == .statusUpdate, envelope.deliveryStatus != nil else { return }
        if stage == .processing, let pending = pendingCommandID, envelope.requestID == pending {
            // The phone has the dictation in its queue, and its word about
            // the text never arrived (the wrist was down): follow the command.
            follow(pending, text: nil)
        }
        guard envelope.requestID == currentRequestID else { return }
        // A new instruction is being recorded or reviewed: the old one's news
        // must not take its screen away.
        switch stage {
        case .voiceConsent, .listening, .processing, .review: return
        default: break
        }
        applyStatus(envelope)
    }

    /// Moves the screen to where the request has got to. Only ever forward.
    private func applyStatus(_ envelope: WatchVoiceEnvelope) {
        guard let status = envelope.deliveryStatus else { return }
        let rank = Self.rank(status)
        guard rank >= statusRank else { return }
        statusRank = rank
        switch status {
        case .queued:
            guard stage == .sending || stage == .queuedForLater || stage == .sentToPhone
                    || stage == .waitingForKeyboard else { return }
            stage = phone?.keyboardSessionID == nil ? .waitingForKeyboard : .sentToPhone
        case .received, .generating:
            if stage != .generating {
                stage = .generating
                WKInterfaceDevice.current().play(.click)
            }
        case .ready:
            finishSuccessfully(requestID: envelope.requestID, inserted: false)
        case .inserted:
            finishSuccessfully(requestID: envelope.requestID, inserted: true)
        case .dismissed, .cancelled:
            pollTask?.cancel()
            reset()
        case .expired:
            wasAcknowledged = true
            fail(.expired)
        case .failed:
            wasAcknowledged = true
            fail(envelope.failure ?? .serviceUnavailable, limit: envelope.failureLimit)
        }
    }

    private static func rank(_ status: WatchVoiceDeliveryStatus) -> Int {
        switch status {
        case .queued:     return 0
        case .received:   return 1
        case .generating: return 2
        case .ready:      return 3
        case .inserted, .dismissed, .failed, .expired, .cancelled: return 4
        }
    }

    private func finishSuccessfully(requestID: String, inserted: Bool) {
        guard stage != .completed(inserted: inserted) else { return }
        pollTask?.cancel()
        recent = RecentResult(requestID: requestID, inserted: inserted, text: nil)
        stage = .completed(inserted: inserted)
        WKInterfaceDevice.current().play(.success)
        // Ready for the next instruction without a tap. A reply that waits
        // for Insert on the phone stays up twice as long.
        let delay = WatchVoiceDelivery.completedDismissDelay * (inserted ? 1 : 2)
        dismissTask?.cancel()
        dismissTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(delay))
            guard !Task.isCancelled, let self, case .completed = self.stage else { return }
            self.done()
        }
    }

    /// The user is reading the result: it stays until they leave it.
    func keepResultOnScreen() {
        dismissTask?.cancel()
        dismissTask = nil
    }

    private var isFailed: Bool {
        if case .failed = stage { return true }
        return false
    }

    private func fail(_ failure: WatchVoiceFailure, limit: Int? = nil) {
        pollTask?.cancel()
        transcriptionTimeout?.cancel()
        stage = .failed(failure, limit: limit)
        WKInterfaceDevice.current().play(.failure)
    }

    // MARK: Status while waiting

    /// A suspended phone app cannot push, so the watch asks - every two
    /// seconds, and for 45 without any news, only on screen. News starts the
    /// count again. Running out of patience invents no failure: the phone
    /// still has the request, and a Retry would pay for it twice.
    private func startPolling() {
        pollTask?.cancel()
        pollTask = Task { [weak self] in
            var quiet: TimeInterval = 0
            var seen = self?.stage
            while quiet < WatchVoiceDelivery.statusPollLimit {
                try? await Task.sleep(for: .seconds(WatchVoiceDelivery.statusPollInterval))
                quiet += WatchVoiceDelivery.statusPollInterval
                guard !Task.isCancelled, let self else { return }
                guard self.isForeground else {
                    self.pollTask = nil
                    return
                }
                await self.refreshStatus()
                guard !Task.isCancelled else { return }
                guard self.isAwaitingPhone else {
                    self.pollTask = nil
                    return
                }
                if self.stage != seen {
                    seen = self.stage
                    quiet = 0
                }
            }
            guard !Task.isCancelled, let self else { return }
            self.pollTask = nil
            if self.stage == .sentToPhone { self.stage = .waitingForKeyboard }
        }
    }

    private func resumePollingIfNeeded() {
        if isAwaitingPhone, pollTask == nil || pollTask?.isCancelled == true { startPolling() }
    }

    private var isAwaitingPhone: Bool {
        switch stage {
        case .sentToPhone, .generating, .waitingForKeyboard: return true
        // A dictation the phone hands to the keyboard itself.
        case .processing: return pendingCommandID != nil
        default: return false
        }
    }

    // MARK: The user's other buttons

    /// Stops what is going on. An instruction not yet taken is taken back,
    /// and so is a dictation the phone is still turning into text: it would
    /// otherwise reach the keyboard by itself.
    func cancel() {
        var ids: [String] = []
        if let id = currentRequestID, stage != .review { ids.append(id) }
        if let id = pendingCommandID, !ids.contains(id) { ids.append(id) }
        for id in ids { takeBack(id) }
        if stage == .processing {
            transcriptionTimeout?.cancel()
            discardRecording()
        }
        pollTask?.cancel()
        reset()
    }

    private func takeBack(_ id: String) {
        client.cancelQueued(requestID: id)
        let envelope = WatchVoiceEnvelope.request(.cancel, requestID: id)
        let client = self.client
        if client.isReachable {
            // Not answered: queued, so the phone still hears it.
            Task {
                do { _ = try await client.request(envelope) } catch { try? client.enqueue(envelope) }
            }
        } else {
            try? client.enqueue(envelope)
        }
    }

    func clear() {
        draft = ""
    }

    func retry() {
        guard case .failed(let failure, _) = stage else { return }
        if let recording = currentRecording, failure.offersRetry {
            stage = .processing
            Task { await upload(recording) }
        } else if !draft.isEmpty {
            send()
        } else {
            reset()
        }
    }

    /// Done also lets go of a recording kept for Retry, and goes home.
    func done() {
        pollTask?.cancel()
        transcriptionTimeout?.cancel()
        discardRecording()
        reset()
        stopPreview()
        page = .home
    }

    private func reset() {
        dismissTask?.cancel()
        dismissTask = nil
        draft = ""
        isDraftDictated = false
        currentRequestID = nil
        pendingCommandID = nil
        wasAcknowledged = false
        statusRank = -1
        stage = .ready
    }

    /// The text of the recent result, when it is still on the phone.
    func loadRecentResult() async {
        guard let recent, recent.text == nil, !recent.inserted, client.isReachable else { return }
        let request = WatchVoiceEnvelope.request(.resultRequest, requestID: recent.requestID)
        if let reply = try? await client.request(request), let text = reply.result {
            self.recent?.text = text
        }
    }
}
