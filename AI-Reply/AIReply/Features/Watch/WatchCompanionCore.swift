import Foundation

/// What the iPhone does with a message from the watch, with no
/// WatchConnectivity in it: `WatchCompanion` is the wire, this is the logic,
/// and the tests drive it directly.
struct WatchCompanionCore: Sendable {

    let store: WatchVoiceStore
    let snapshot: @Sendable (Date) -> WatchPhoneSnapshot
    /// Tells a keyboard on screen to look in the App Group.
    let notifyKeyboard: @Sendable () -> Void
    /// Tells the keyboard on screen the watch asks for the copied message.
    var notifyPreview: @Sendable () -> Void = {}
    /// The longest instruction a dictated command may carry right now, with
    /// room left for what the watch's options add to it.
    var dictationLimit: @Sendable () -> Int = { WatchCompanionCore.currentDictationLimit() }

    /// Handles one envelope and returns the answer to it. The answer is
    /// ready as soon as the store is, so the watch is never kept waiting
    /// for anything slower than a file.
    func handle(_ envelope: WatchVoiceEnvelope, now: Date = Date()) -> WatchVoiceEnvelope {
        if let problem = WatchVoiceValidator.problem(with: envelope, now: now) {
            return .refusal(requestID: Self.correlation(envelope.requestID), failure: problem, createdAt: now)
        }
        store.purge(now: now)
        switch envelope.type {
        case .command:
            return receive(envelope, now: now)
        case .cancel:
            store.cancel(envelope.requestID, now: now)
            notifyKeyboard()
            return .status(requestID: envelope.requestID, status: .cancelled, phone: snapshot(now), createdAt: now)
        case .statusRequest:
            return status(of: envelope.requestID, now: now)
        case .resultRequest:
            var answer = status(of: envelope.requestID, now: now)
            let outcome = store.outcome(for: envelope.requestID)
            if outcome?.status == .ready { answer.result = outcome?.text }
            return answer
        case .ping:
            return .request(.pong, requestID: envelope.requestID, source: .phone, createdAt: now)
        case .previewRequest:
            return preview(envelope.requestID, now: now)
        case .transcribe, .statusUpdate, .transcript, .pong, .preview:
            return .status(requestID: envelope.requestID, status: nil, phone: snapshot(now), createdAt: now)
        }
    }

    /// The recording is text. When the watch asked for it (`commandID`), the
    /// text goes to the keyboard at once, as the command the watch would
    /// have sent after reading it: one trip between the devices less, and
    /// nothing depends on the watch app still being awake - the wrist is
    /// usually down by now. The answer is the `.transcript` for the watch; it
    /// names the command only when it is in the queue, so the watch knows
    /// whether to follow it or to send the text itself.
    func transcribed(_ text: String, for request: WatchVoiceEnvelope, now: Date = Date()) -> WatchVoiceEnvelope {
        var transcript = WatchVoiceEnvelope(requestID: Self.correlation(request.requestID), type: .transcript,
                                            createdAt: now, source: .phone)
        let heard = text.trimmingCharacters(in: .whitespacesAndNewlines)
        transcript.instruction = heard
        transcript.phone = snapshot(now)
        guard !heard.isEmpty, let commandID = request.commandID, let options = request.options,
              let language = request.language else { return transcript }

        // A dictated turn over the limit is cut at a word, as on the iPhone:
        // it must not end in "too long" on a wrist with nothing to edit on.
        let instruction = Self.fitted(heard, limit: dictationLimit())
        let command = WatchVoiceEnvelope.command(requestID: commandID, instruction: instruction, language: language,
                                                 options: options, keyboardSessionID: nil, previewID: request.previewID,
                                                 dictated: true, createdAt: now)
        let answer = handle(command, now: now)
        guard answer.type == .statusUpdate, let status = answer.deliveryStatus, answer.failure == nil else {
            // Not queued (no room, or refused): the watch has the text and
            // decides, as before.
            return transcript
        }
        transcript.instruction = instruction
        transcript.commandID = commandID
        transcript.deliveryStatus = status
        transcript.phone = answer.phone ?? transcript.phone
        return transcript
    }

    /// The start of `text` within `limit` Unicode scalars, ending at a word.
    static func fitted(_ text: String, limit: Int) -> String {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard limit > 0, trimmed.unicodeScalars.count > limit else { return trimmed }
        let head = String(String.UnicodeScalarView(trimmed.unicodeScalars.prefix(limit)))
        if let space = head.lastIndex(where: \.isWhitespace),
           head.distance(from: head.startIndex, to: space) > head.count / 2 {
            return String(head[..<space]).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        return head.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// What the watch's choices can add to the words: a length note and a
    /// language note (`WatchVoiceInstruction`), with a space before each.
    static let dictationNotesReserve = 80

    /// A reply and a new message have their own limits, and a reply with
    /// nothing copied becomes a new message, so the smaller one holds.
    static func currentDictationLimit() -> Int {
        let dictated = AILimits.voiceInstructionCharacters()
        let reply = ReplyInstruction.maximumCharacters(serverLimit: dictated,
                                                       reservesLanguageRule: ReplyInstruction.appendsLanguageRule,
                                                       voice: true)
        return max(40, min(reply, dictated) - dictationNotesReserve)
    }

    private func receive(_ envelope: WatchVoiceEnvelope, now: Date) -> WatchVoiceEnvelope {
        let live = store.readSession().flatMap { $0.isLive(now: now) ? $0 : nil }
        // Which keyboard this is for: the one on screen as it arrives. What
        // the watch last saw is not asked: a keyboard gets a new session
        // every time it appears, and a suspended app cannot tell the watch,
        // so that view is often a session that is gone. This one can be
        // gone too (a keyboard killed with its app says no goodbye), so a
        // keyboard does not wait for a match to start a fresh command: it
        // only offers its own waiting command first. One delivered later
        // from the system's queue is for no field in particular.
        let isLive = now.timeIntervalSince(envelope.createdAt) <= WatchVoice.liveCommandWindow
        let target = isLive ? live?.id : nil
        guard let command = WatchVoiceCommand(envelope: envelope, targetSessionID: target) else {
            return .refusal(requestID: envelope.requestID, failure: .invalidRequest, createdAt: now)
        }
        switch store.enqueue(command) {
        case .queued:
            notifyKeyboard()
            return .status(requestID: command.id, status: .queued, phone: snapshot(now), createdAt: now)
        case .duplicate:
            // Another delivery of what is already here: reported, not redone.
            return status(of: command.id, now: now)
        case .queueFull, .unavailable:
            return .refusal(requestID: command.id, failure: .storageUnavailable, createdAt: now)
        }
    }

    /// The copied message for a persona's screen on the watch. Only the
    /// keyboard can read it, and only while it is on screen: this asks it,
    /// and relays its answer once it is there, deleting it as it goes.
    private func preview(_ id: String, now: Date) -> WatchVoiceEnvelope {
        if let record = store.takePreview(id: id, now: now) {
            return .preview(requestID: id, preview: record.preview, phone: snapshot(now), createdAt: now)
        }
        // A session is published only by a keyboard with Full Access.
        guard let live = store.readSession().flatMap({ $0.isLive(now: now) ? $0 : nil }) else {
            return .preview(requestID: id, preview: WatchSourcePreview(state: .noKeyboard), phone: snapshot(now), createdAt: now)
        }
        // Each ask is answered once. Asked again, because the answer was
        // lost or is late, the keyboard answers from what it already read.
        store.writePreviewRequest(WatchPreviewRequest(id: id, sessionID: live.id, createdAt: now))
        notifyPreview()
        return .preview(requestID: id, preview: WatchSourcePreview(state: .pending), phone: snapshot(now), createdAt: now)
    }

    private func status(of id: String, now: Date) -> WatchVoiceEnvelope {
        let outcome = store.outcome(for: id)
        // The inbox file's existence, not its body: the lock can keep it closed.
        let status = outcome?.status ?? (store.hasCommand(id) ? .queued : nil)
        return .status(requestID: id, status: status, failure: outcome?.failure, failureLimit: outcome?.failureLimit,
                       phone: snapshot(now), createdAt: now)
    }

    /// A malformed identifier cannot be echoed back: it is not ours to trust.
    private static func correlation(_ requestID: String) -> String {
        WatchVoiceIdentifier.isValid(requestID) ? requestID : WatchVoiceIdentifier.make()
    }
}

extension WatchPhoneSnapshot {

    /// The phone's state right now, for the watch.
    static func current(store: WatchVoiceStore = .shared, settings: SharedSettings = .shared,
                        now: Date = Date()) -> WatchPhoneSnapshot {
        let session = store.readSession().flatMap { $0.isLive(now: now) ? $0 : nil }
        let language = settings.effectiveAppLanguage
        let templates: [WatchTemplateChoice]
        if let summaries = settings.templateSummaries {
            templates = summaries.map {
                WatchTemplateChoice(id: $0.id, name: $0.name(for: language), symbol: $0.relationship.symbolName)
            }
        } else {
            templates = ReplyConfiguration.initial.visibleTemplates.map {
                WatchTemplateChoice(id: $0.id, name: $0.displayName(appLanguage: language),
                                    symbol: $0.relationship.symbolName)
            }
        }
        return WatchPhoneSnapshot(
            keyboardSessionID: session?.id,
            keyboardIsWaiting: session?.isWaiting ?? false,
            keyboardHasFullAccess: session?.hasFullAccess,
            isSignedIn: AccountCredentials.isSignedIn,
            templates: templates,
            currentTemplateID: settings.lastTemplateID,
            appLanguage: language.rawValue,
            replyInstructionLimit: ReplyInstruction.maximumCharacters,
            transcriptionAvailable: WatchTranscriber.isAvailable,
            voiceInstructionLimit: WatchCompanionCore.currentDictationLimit()
        )
    }
}
