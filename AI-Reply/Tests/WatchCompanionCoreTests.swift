import XCTest
@testable import AIReply

/// What the iPhone does with a message from the watch, and the path from
/// that message to a keyboard.
final class WatchCompanionCoreTests: XCTestCase {

    private var root: URL!
    private var store: WatchVoiceStore!
    private var notified = 0
    private var asked = 0
    private var core: WatchCompanionCore!
    private let now = Date()

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent("watch-core-\(UUID().uuidString)", isDirectory: true)
        store = WatchVoiceStore(rootURL: root)
        notified = 0
        asked = 0
        let bump: @Sendable () -> Void = { [weak self] in self?.notified += 1 }
        let ask: @Sendable () -> Void = { [weak self] in self?.asked += 1 }
        core = WatchCompanionCore(store: store,
                                  snapshot: { _ in WatchPhoneSnapshot(isSignedIn: true) },
                                  notifyKeyboard: bump,
                                  notifyPreview: ask,
                                  dictationLimit: { 200 })
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: root)
    }

    private func command(id: String = UUID().uuidString, session: String? = nil, createdAt: Date? = nil) -> WatchVoiceEnvelope {
        .command(requestID: id, instruction: "Скажи, что занят", language: .russian, options: WatchVoiceOptions(),
                 keyboardSessionID: session, createdAt: createdAt ?? now)
    }

    private func liveKeyboard() -> WatchKeyboardSession {
        let session = WatchKeyboardSession(id: UUID().uuidString, documentID: nil, startedAt: now, updatedAt: now,
                                           isActive: true, isWaiting: false, hasFullAccess: true)
        store.writeSession(session)
        return session
    }

    // MARK: Receiving

    func testACommandIsQueuedAndTheKeyboardToldOnce() {
        let envelope = command()
        let answer = core.handle(envelope, now: now)
        XCTAssertEqual(answer.type, .statusUpdate)
        XCTAssertEqual(answer.requestID, envelope.requestID)
        XCTAssertEqual(answer.deliveryStatus, .queued)
        XCTAssertEqual(answer.source, .phone)
        XCTAssertEqual(notified, 1)
        XCTAssertEqual(store.pendingCommands(now: now).map(\.id), [envelope.requestID])
    }

    func testTheAnswerSaysWhetherAKeyboardIsOnScreen() {
        XCTAssertEqual(core.handle(command(), now: now).phone, WatchPhoneSnapshot(isSignedIn: true))
    }

    func testARepeatedDeliveryIsReportedNotRedone() {
        let envelope = command()
        _ = core.handle(envelope, now: now)
        let answer = core.handle(envelope, now: now)
        XCTAssertEqual(answer.deliveryStatus, .queued)
        XCTAssertEqual(notified, 1, "the keyboard is not told twice")
        XCTAssertEqual(store.pendingCommands(now: now).count, 1)
    }

    func testARepeatAfterTheOutcomeTellsTheOutcome() {
        let envelope = command()
        _ = core.handle(envelope, now: now)
        store.write(WatchVoiceOutcome(id: envelope.requestID, status: .inserted, updatedAt: now, expiresAt: now.addingTimeInterval(600)))
        XCTAssertEqual(core.handle(envelope, now: now).deliveryStatus, .inserted)
    }

    func testABadCommandNeverReachesTheQueue() {
        var envelope = command()
        envelope.version = 99
        XCTAssertEqual(core.handle(envelope, now: now).failure, .unsupportedVersion)
        XCTAssertEqual(store.pendingCommands(now: now), [])
        XCTAssertEqual(notified, 0)
    }

    func testAnInstructionDeliveredTooLateIsExpired() {
        let envelope = command(createdAt: now.addingTimeInterval(-WatchVoice.commandLifetime - 1))
        let answer = core.handle(envelope, now: now)
        XCTAssertEqual(answer.deliveryStatus, .failed)
        XCTAssertEqual(answer.failure, .expired)
        XCTAssertEqual(store.pendingCommands(now: now), [])
    }

    func testAMalformedIdentifierIsNotEchoed() {
        let answer = core.handle(command(id: "../../evil"), now: now)
        XCTAssertEqual(answer.failure, .invalidRequest)
        XCTAssertTrue(WatchVoiceIdentifier.isValid(answer.requestID))
    }

    func testAFullQueueIsSaid() {
        for _ in 0..<WatchVoiceStore.maximumInbox { _ = core.handle(command(), now: now) }
        XCTAssertEqual(core.handle(command(), now: now).failure, .storageUnavailable)
    }

    // MARK: Which keyboard

    /// What the watch last saw is often a session that is gone: a keyboard
    /// gets a new one every time it appears, and a suspended app cannot say
    /// so. A command for a gone session would wait for a tap.
    func testTheKeyboardOnScreenIsTheTargetWhateverTheWatchSaw() throws {
        let live = liveKeyboard()
        _ = core.handle(command(session: UUID().uuidString), now: now)
        XCTAssertEqual(store.pendingCommands(now: now).first?.targetSessionID, live.id)
    }

    func testWithoutOneTheKeyboardOnScreenIs() {
        let live = liveKeyboard()
        _ = core.handle(command(), now: now)
        XCTAssertEqual(store.pendingCommands(now: now).first?.targetSessionID, live.id)
    }

    func testAKeyboardThatLeftIsNotATarget() {
        var gone = liveKeyboard()
        gone.isActive = false
        store.writeSession(gone)
        _ = core.handle(command(), now: now)
        XCTAssertNil(store.pendingCommands(now: now).first?.targetSessionID)
    }

    /// Delivered later from the system's queue: whatever field is open by
    /// then is not the one the user was looking at.
    func testALateDeliveryIsForNoKeyboard() {
        _ = liveKeyboard()
        let confirmed = now.addingTimeInterval(-(WatchVoice.liveCommandWindow + 5))
        _ = core.handle(command(session: UUID().uuidString, createdAt: confirmed), now: now)
        XCTAssertNil(store.pendingCommands(now: now).first?.targetSessionID)
    }

    func testNoKeyboardMeansNoTarget() {
        _ = core.handle(command(), now: now)
        XCTAssertNil(store.pendingCommands(now: now).first?.targetSessionID)
    }

    // MARK: A dictation that goes to the keyboard by itself

    /// The first part of a recording, as the watch sends it when the text is
    /// not to be read first.
    private func recording(commandID: String? = UUID().uuidString, options: WatchVoiceOptions? = WatchVoiceOptions(),
                           previewID: String? = nil) -> WatchVoiceEnvelope {
        var envelope = WatchVoiceEnvelope(requestID: UUID().uuidString, type: .transcribe, createdAt: now, source: .watch,
                                          language: .russian, audioMilliseconds: 3_000)
        envelope.commandID = commandID
        envelope.options = options
        envelope.previewID = previewID
        return envelope
    }

    func testADictationIsHandedToTheKeyboardAsSoonAsItIsText() throws {
        let live = liveKeyboard()
        let request = recording()
        XCTAssertNil(WatchVoiceValidator.problem(with: request, now: now))
        let answer = core.transcribed("  Скажи, что занят \n", for: request, now: now)

        XCTAssertEqual(answer.type, .transcript)
        XCTAssertEqual(answer.source, .phone)
        XCTAssertEqual(answer.requestID, request.requestID, "the watch matches it to its recording")
        XCTAssertEqual(answer.commandID, request.commandID, "and follows the command it became")
        XCTAssertEqual(answer.deliveryStatus, .queued)
        XCTAssertEqual(answer.instruction, "Скажи, что занят")
        XCTAssertNotNil(answer.phone)
        XCTAssertEqual(notified, 1)

        let queued = try XCTUnwrap(store.pendingCommands(now: now).first)
        XCTAssertEqual(queued.id, request.commandID)
        XCTAssertEqual(queued.instruction, "Скажи, что занят")
        XCTAssertEqual(queued.instructionLanguage, .russian)
        XCTAssertEqual(queued.isDictated, true, "it has a dictated turn's room")
        XCTAssertEqual(queued.targetSessionID, live.id)
    }

    func testItCarriesWhatTheWatchChose() throws {
        let shown = UUID().uuidString
        let options = WatchVoiceOptions(mode: .newMessage, templateID: "client", responseLanguage: .kazakh, length: .short)
        _ = core.transcribed("Напиши, что опаздываю", for: recording(options: options, previewID: shown), now: now)
        let queued = try XCTUnwrap(store.pendingCommands(now: now).first)
        XCTAssertEqual(queued.options, options)
        XCTAssertEqual(queued.previewID, shown)
    }

    /// "Review before sending" on the watch, or a watch app from before:
    /// the recording names no command, and the text only goes back.
    func testAWatchThatReadsItFirstOnlyGetsTheText() {
        let answer = core.transcribed("Скажи, что занят", for: recording(commandID: nil, options: nil), now: now)
        XCTAssertEqual(answer.type, .transcript)
        XCTAssertEqual(answer.instruction, "Скажи, что занят")
        XCTAssertNil(answer.commandID)
        XCTAssertNil(answer.deliveryStatus)
        XCTAssertEqual(store.pendingCommands(now: now), [])
        XCTAssertEqual(notified, 0)
    }

    func testNothingHeardQueuesNothing() {
        let answer = core.transcribed("  \n", for: recording(), now: now)
        XCTAssertEqual(answer.instruction, "")
        XCTAssertNil(answer.commandID)
        XCTAssertEqual(store.pendingCommands(now: now), [])
        XCTAssertEqual(notified, 0)
    }

    /// Cancel on the watch while the phone is still turning the recording
    /// into text: the text must not reach the keyboard after all.
    func testADictationTakenBackBeforeItIsTextNeverReachesTheKeyboard() throws {
        let request = recording()
        let commandID = try XCTUnwrap(request.commandID)
        XCTAssertEqual(core.handle(.request(.cancel, requestID: commandID, createdAt: now), now: now).deliveryStatus, .cancelled)

        let answer = core.transcribed("Скажи, что занят", for: request, now: now)
        XCTAssertNil(answer.commandID, "nothing for the watch to follow")
        XCTAssertEqual(store.pendingCommands(now: now), [])
        XCTAssertFalse(store.hasCommand(commandID))
    }

    /// The watch sent the recording again because an answer was lost.
    func testTheSameDictationTwiceIsQueuedOnce() {
        let request = recording()
        _ = core.transcribed("Скажи, что занят", for: request, now: now)
        let again = core.transcribed("Скажи, что занят", for: request, now: now)
        XCTAssertEqual(again.commandID, request.commandID)
        XCTAssertEqual(again.deliveryStatus, .queued)
        XCTAssertEqual(store.pendingCommands(now: now).count, 1)
        XCTAssertEqual(notified, 1, "the keyboard is not told twice")
    }

    /// The phone's word about the text can be lost while the wrist is down:
    /// the watch asks after the command by the name it gave it.
    func testTheWatchCanAskAfterTheCommandItNamed() throws {
        let request = recording()
        let commandID = try XCTUnwrap(request.commandID)
        let ask = WatchVoiceEnvelope.request(.statusRequest, requestID: commandID, createdAt: now)
        XCTAssertNil(core.handle(ask, now: now).deliveryStatus, "still being turned into text")
        _ = core.transcribed("Скажи, что занят", for: request, now: now)
        XCTAssertEqual(core.handle(ask, now: now).deliveryStatus, .queued)
    }

    func testAFullQueueLeavesTheTextWithTheWatch() {
        for _ in 0..<WatchVoiceStore.maximumInbox { _ = core.handle(command(), now: now) }
        let answer = core.transcribed("Скажи, что занят", for: recording(), now: now)
        XCTAssertNil(answer.commandID)
        XCTAssertEqual(answer.instruction, "Скажи, что занят", "the watch still has the words")
    }

    /// A wrist has nothing to edit a long text with, so a dictation over the
    /// limit is cut at a word instead of ending in "too long".
    func testADictationOverTheLimitIsCutAtAWord() throws {
        var short = try XCTUnwrap(core)
        short.dictationLimit = { 30 }
        let answer = short.transcribed("Скажи, что я сегодня занят и перезвоню завтра утром", for: recording(), now: now)
        let queued = try XCTUnwrap(store.pendingCommands(now: now).first)
        XCTAssertEqual(queued.instruction, "Скажи, что я сегодня занят и")
        XCTAssertEqual(answer.instruction, queued.instruction, "the watch shows what went")
    }

    func testFittingKeepsWholeWordsWhereItCan() {
        XCTAssertEqual(WatchCompanionCore.fitted(" Скажи, что занят ", limit: 30), "Скажи, что занят")
        XCTAssertEqual(WatchCompanionCore.fitted(String(repeating: "а", count: 50), limit: 30), String(repeating: "а", count: 30))
        // A space near the start would lose most of the text: cut in the word.
        XCTAssertEqual(WatchCompanionCore.fitted("Да " + String(repeating: "а", count: 50), limit: 30).unicodeScalars.count, 30)
        XCTAssertLessThanOrEqual(WatchCompanionCore.fitted("😀 👨‍👩‍👧 " + String(repeating: "я ", count: 40), limit: 30).unicodeScalars.count, 30)
    }

    /// Room is left for what the watch's options add to the words, so a
    /// fitted dictation is never refused as too long by the keyboard.
    func testTheDictationLimitLeavesRoomForTheWatchsNotes() {
        let limit = WatchCompanionCore.currentDictationLimit()
        XCTAssertGreaterThanOrEqual(limit, 40)
        let dictated = AILimits.voiceInstructionCharacters()
        if dictated > 40 + WatchCompanionCore.dictationNotesReserve {
            XCTAssertLessThanOrEqual(limit + WatchCompanionCore.dictationNotesReserve, dictated)
        }
        // The longest notes the watch can add, in any spoken language.
        for language in WatchVoiceLanguage.allCases {
            for target in WatchVoiceLanguage.allCases {
                for length in WatchVoiceLength.allCases {
                    let options = WatchVoiceOptions(mode: .newMessage, responseLanguage: target, length: length)
                    let added = WatchVoiceInstruction.forCompose("я", options: options, spokenIn: language).unicodeScalars.count - 1
                    XCTAssertLessThanOrEqual(added, WatchCompanionCore.dictationNotesReserve, "\(language) \(target) \(length)")
                }
            }
        }
    }

    // MARK: The copied message

    func testWithNoKeyboardThereIsNothingToShow() {
        let answer = core.handle(.request(.previewRequest, createdAt: now), now: now)
        XCTAssertEqual(answer.type, .preview)
        XCTAssertEqual(answer.preview?.state, .noKeyboard)
        XCTAssertEqual(asked, 0)
        XCTAssertNil(store.readPreviewRequest())
    }

    func testTheKeyboardOnScreenIsAskedAndItsAnswerRelayedOnce() throws {
        let live = liveKeyboard()
        let id = UUID().uuidString
        let first = core.handle(.request(.previewRequest, requestID: id, createdAt: now), now: now)
        XCTAssertEqual(first.preview?.state, .pending)
        XCTAssertEqual(asked, 1)
        XCTAssertEqual(store.readPreviewRequest()?.id, id)
        XCTAssertEqual(store.readPreviewRequest()?.sessionID, live.id)

        store.writePreview(WatchPreviewRecord(id: id, sessionID: live.id, createdAt: now, preview: .ready("Можем завтра?")))
        let second = core.handle(.request(.previewRequest, requestID: id, createdAt: now), now: now)
        XCTAssertEqual(second.preview, .ready("Можем завтра?"))
        XCTAssertNil(store.takePreview(id: id, now: now), "relayed, then gone from the phone's disk")
    }

    func testAnAskThatGoesUnansweredIsAskedAgain() {
        _ = liveKeyboard()
        let id = UUID().uuidString
        _ = core.handle(.request(.previewRequest, requestID: id, createdAt: now), now: now)
        let later = now.addingTimeInterval(1)
        _ = core.handle(.request(.previewRequest, requestID: id, createdAt: later), now: later)
        XCTAssertEqual(asked, 2)
        XCTAssertEqual(store.readPreviewRequest()?.createdAt.timeIntervalSince1970 ?? 0, later.timeIntervalSince1970,
                       accuracy: 0.002, "a new ask the keyboard answers once")
    }

    // MARK: Cancel

    func testCancelTakesItBackAndTellsTheKeyboard() {
        let envelope = command()
        _ = core.handle(envelope, now: now)
        let answer = core.handle(.request(.cancel, requestID: envelope.requestID, createdAt: now), now: now)
        XCTAssertEqual(answer.deliveryStatus, .cancelled)
        XCTAssertEqual(notified, 2)
        XCTAssertEqual(store.pendingCommands(now: now), [])
    }

    // MARK: Status

    func testStatusOfAQueuedCommand() {
        let envelope = command()
        _ = core.handle(envelope, now: now)
        XCTAssertEqual(core.handle(.request(.statusRequest, requestID: envelope.requestID, createdAt: now), now: now).deliveryStatus, .queued)
    }

    func testStatusCarriesTheFailure() {
        let id = UUID().uuidString
        store.write(WatchVoiceOutcome(id: id, status: .failed, updatedAt: now, expiresAt: now.addingTimeInterval(600),
                                      failure: .quotaExhausted))
        let answer = core.handle(.request(.statusRequest, requestID: id, createdAt: now), now: now)
        XCTAssertEqual(answer.deliveryStatus, .failed)
        XCTAssertEqual(answer.failure, .quotaExhausted)
    }

    func testStatusOfSomethingUnknownIsNothing() {
        let answer = core.handle(.request(.statusRequest, createdAt: now), now: now)
        XCTAssertNil(answer.deliveryStatus)
        XCTAssertNotNil(answer.phone, "still useful: it says what the keyboard is doing")
    }

    func testTheResultIsOnlyGivenWhileItIsWaiting() {
        let id = UUID().uuidString
        store.write(WatchVoiceOutcome(id: id, status: .ready, updatedAt: now, expiresAt: now.addingTimeInterval(600), text: "Ответ"))
        XCTAssertEqual(core.handle(.request(.resultRequest, requestID: id, createdAt: now), now: now).result, "Ответ")

        store.write(WatchVoiceOutcome(id: id, status: .inserted, updatedAt: now, expiresAt: now.addingTimeInterval(600)))
        XCTAssertNil(core.handle(.request(.resultRequest, requestID: id, createdAt: now), now: now).result)
    }

    func testAStatusRequestDoesNotTouchTheQueue() {
        _ = core.handle(.request(.statusRequest, createdAt: now), now: now)
        XCTAssertEqual(notified, 0)
    }

    func testPingIsAnswered() {
        let ping = WatchVoiceEnvelope.request(.ping, source: .phone, createdAt: now)
        let answer = core.handle(ping, now: now)
        XCTAssertEqual(answer.type, .pong)
        XCTAssertEqual(answer.requestID, ping.requestID)
    }

    // MARK: What the watch is told

    func testThePhonesStateNamesNoSecrets() throws {
        let session = liveKeyboard()
        let snapshot = WatchPhoneSnapshot.current(store: store, now: now)
        XCTAssertEqual(snapshot.keyboardSessionID, session.id)
        XCTAssertEqual(snapshot.keyboardHasFullAccess, true)
        XCTAssertFalse(snapshot.templates.isEmpty)
        XCTAssertEqual(snapshot.voiceInstructionLimit, WatchCompanionCore.currentDictationLimit())

        let json = String(decoding: try WatchVoiceCodec.data(snapshot), as: UTF8.self).lowercased()
        for secret in ["token", "instructions", "password"] {
            XCTAssertFalse(json.contains(secret), secret)
        }
    }

    func testAKeyboardOffScreenIsNotReported() {
        var gone = liveKeyboard()
        gone.isActive = false
        store.writeSession(gone)
        let snapshot = WatchPhoneSnapshot.current(store: store, now: now)
        XCTAssertNil(snapshot.keyboardSessionID)
        XCTAssertNil(snapshot.keyboardHasFullAccess)
    }

    // MARK: Watch, phone, keyboard

    /// The whole relay with no WatchConnectivity: over the wire format, into
    /// the store, out to a keyboard's reading of it.
    func testACommandTravelsFromTheWatchToTheKeyboard() throws {
        let live = liveKeyboard()
        let sent = command(session: live.id)
        let wire = try WatchVoiceCodec.dictionary(sent)

        let received = try XCTUnwrap(WatchVoiceCodec.envelope(from: wire))
        let answer = core.handle(received, now: now)
        XCTAssertEqual(try XCTUnwrap(WatchVoiceCodec.envelope(from: try WatchVoiceCodec.dictionary(answer))).deliveryStatus, .queued)

        let keyboard = WatchVoiceStore(rootURL: root)
        let pending = keyboard.pendingCommands(now: now)
        XCTAssertEqual(pending.map(\.id), [sent.requestID])
        XCTAssertEqual(pending.first?.targetSessionID, live.id)
        XCTAssertTrue(keyboard.claim(sent.requestID, now: now))

        keyboard.write(WatchVoiceOutcome(id: sent.requestID, status: .inserted, updatedAt: now, expiresAt: now.addingTimeInterval(600)))
        XCTAssertEqual(core.handle(.request(.statusRequest, requestID: sent.requestID, createdAt: now), now: now).deliveryStatus, .inserted)
    }

    /// The link dropped after the phone took the command: the watch asks
    /// again and is told where it stands, with nothing done twice.
    func testAfterALostConnectionTheWatchFindsOutWhatHappened() {
        let envelope = command()
        _ = core.handle(envelope, now: now)
        XCTAssertTrue(store.claim(envelope.requestID, now: now))
        store.write(WatchVoiceOutcome(id: envelope.requestID, status: .generating, updatedAt: now, expiresAt: now.addingTimeInterval(600)))

        // The acknowledgement was lost, so the watch queued it as well.
        XCTAssertEqual(core.handle(envelope, now: now).deliveryStatus, .generating)
        XCTAssertEqual(notified, 1)
    }
}
