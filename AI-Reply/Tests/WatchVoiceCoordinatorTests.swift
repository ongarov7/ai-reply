import XCTest
@testable import AIReply

/// Watch Voice in the keyboard, from a command in the App Group to text in
/// the field, with a stand-in for everything UIKit.
@MainActor
final class WatchVoiceCoordinatorTests: XCTestCase {

    /// The coordinator's clock: one moment throughout, unless something in
    /// a test takes time.
    private final class Clock: @unchecked Sendable {
        var now: Date
        init(_ now: Date) { self.now = now }
    }

    private final class Host: WatchVoiceHost {
        var watchHasFullAccess = true
        var watchComposerState: WatchComposerState = .idle
        var watchComposerStamp = 0
        var clock: Clock?
        /// How long iOS's "Allow Paste" question stays up before the read of
        /// the clipboard returns. 0: nobody is asked.
        var asking: TimeInterval = 0
        var document: UUID? = UUID()
        var before = ""
        var after = ""
        var copied: Result<ReplyContext, AIReplyError> = .failure(.noSourceMessage)
        var existing: String?
        var selection = ""
        var pasteboardChanges = 0
        var draft: String?

        private(set) var reads = 0
        private(set) var started: [(plan: WatchGenerationPlan, id: String)] = []
        private(set) var typedMessageOpens: [String] = []
        private(set) var inserted: [String] = []
        /// What each insert took back first: the keyboard's own last answer.
        private(set) var replaced: [String?] = []
        private(set) var shown: [WatchVoiceOutcome] = []
        private(set) var cancels = 0
        private(set) var discards = 0
        private(set) var closes = 0
        private(set) var ui = WatchVoiceUI()

        func watchInsertContext(sessionID: String) -> WatchInsertContext {
            WatchInsertContext(sessionID: sessionID, documentID: document, textBeforeCaret: before, textAfterCaret: after,
                               selectedText: selection)
        }
        var watchPasteboardChangeCount: Int { pasteboardChanges }
        func watchCurrentDraft() -> String? { draft }
        func watchReadCopiedMessage() -> Result<ReplyContext, AIReplyError> {
            reads += 1
            clock?.now += asking
            return copied
        }
        func watchExistingText() -> String? { existing }
        func watchStart(_ plan: WatchGenerationPlan, command: WatchVoiceCommand) { started.append((plan, command.id)) }
        /// The composer, as the real one would be left: open on the
        /// instruction, with a card for the message.
        func watchOpenReplyForTypedMessage(instruction: String, command: WatchVoiceCommand) {
            typedMessageOpens.append(instruction)
            watchComposerState = .busy
            watchComposerStamp = instruction.hashValue
        }
        func watchCancelGeneration() { cancels += 1 }
        /// The field, as the real one would be left.
        func watchInsert(_ text: String, replacing own: String?) {
            inserted.append(text)
            replaced.append(own)
            if let own, before.hasSuffix(own) { before.removeLast(own.count) }
            before += text
        }
        func watchShow(_ saved: WatchVoiceOutcome) { shown.append(saved) }
        func watchDiscardComposer() { discards += 1 }
        func watchCloseComposer() {
            closes += 1
            watchComposerState = .idle
            watchComposerStamp = 0
        }
        func watchUIDidChange(_ ui: WatchVoiceUI) { self.ui = ui }
    }

    private var root: URL!
    private var store: WatchVoiceStore!
    private var defaults: UserDefaults!
    private var suite: String!
    private var host: Host!
    private var clock: Clock!
    private var coordinator: WatchVoiceCoordinator!
    private let now = Date()
    private let message = ReplyContext(text: "Можем встретиться завтра?", source: .clipboard)

    override func setUp() async throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent("watch-coordinator-\(UUID().uuidString)", isDirectory: true)
        store = WatchVoiceStore(rootURL: root)
        suite = "watch.coordinator.\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suite)
        host = Host()
        let clock = Clock(now)
        self.clock = clock
        host.clock = clock
        coordinator = WatchVoiceCoordinator(
            store: store,
            settings: SharedSettings(defaults: defaults),
            limits: {
                WatchVoiceRouter.Limits(replyInstruction: 280, composeInstruction: 400,
                                        dictatedReplyInstruction: 900, dictatedComposeInstruction: 1000)
            },
            now: { clock.now },
            post: { _ in },
            observe: { _ in nil },
            sleep: { _ in try? await Task.sleep(for: .milliseconds(5)) }
        )
        coordinator.host = host
        pairWatch()
    }

    override func tearDown() async throws {
        coordinator.keyboardWillDisappear()
        try? FileManager.default.removeItem(at: root)
        defaults.removePersistentDomain(forName: suite)
    }

    private func pairWatch(contactAgo: TimeInterval? = 5) {
        store.writeLink(WatchLinkSnapshot(isSupported: true, isActivated: true, isPaired: true, isWatchAppInstalled: true,
                                          isReachable: true, updatedAt: now,
                                          lastWatchContactAt: contactAgo.map { now.addingTimeInterval(-$0) }))
    }

    @discardableResult
    private func send(target: String?, mode: WatchVoiceMode = .reply, id: String = UUID().uuidString,
                      instruction: String = "Скажи, что занят", previewID: String? = nil, dictated: Bool? = nil,
                      createdAt: Date? = nil) -> String {
        let command = WatchVoiceCommand(
            envelope: .command(requestID: id, instruction: instruction, language: .russian,
                               options: WatchVoiceOptions(mode: mode), keyboardSessionID: nil,
                               previewID: previewID, dictated: dictated, createdAt: createdAt ?? now),
            targetSessionID: target
        )!
        XCTAssertEqual(store.enqueue(command), .queued)
        return id
    }

    private var sessionID: String { coordinator.session?.id ?? "" }

    /// Waits for what happens off this test's own steps: the session file
    /// is written off the main thread. It waits for the thing itself, not
    /// for a guess at how long a busy machine takes.
    private func eventually(_ isTrue: () -> Bool) async {
        let deadline = Date().addingTimeInterval(5)
        while !isTrue(), Date() < deadline {
            try? await Task.sleep(for: .milliseconds(10))
        }
    }

    private func status(_ id: String) -> WatchVoiceDeliveryStatus? { store.outcome(for: id)?.status }

    // MARK: TEST 1: active keyboard, instruction arrives, text inserted

    func testAnInstructionForTheOpenKeyboardEndsUpInTheField() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()

        XCTAssertEqual(host.started.count, 1)
        guard case .reply(let plan)? = host.started.first?.plan else { return XCTFail("not a reply") }
        XCTAssertEqual(plan.source, message.text)
        XCTAssertEqual(plan.instruction, "Скажи, что занят")
        XCTAssertEqual(status(id), .generating)
        XCTAssertEqual(host.ui.indicator, .generating)

        coordinator.generationDidFinish(.success("Сегодня занят, давайте в среду."))
        XCTAssertEqual(host.inserted, ["Сегодня занят, давайте в среду."])
        XCTAssertEqual(status(id), .inserted)
        XCTAssertNil(store.outcome(for: id)?.text, "nothing of it stays on disk")
        XCTAssertNil(store.command(id: id), "nor the instruction")
    }

    func testTheCopiedMessageIsReadOnceForACommand() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1)
    }

    // MARK: TEST 2: arrives with the keyboard closed

    /// No keyboard was on screen when the phone took it: the user spoke to
    /// the watch first and opened the chat after. It is for the first
    /// keyboard to open while it is fresh, with nothing more to tap.
    func testAFreshInstructionStartsInTheKeyboardThatOpensNext() async {
        host.copied = .success(message)
        let id = send(target: nil)
        await coordinator.keyboardDidAppear()

        XCTAssertEqual(host.started.map(\.id), [id])
        XCTAssertEqual(host.reads, 1)
        XCTAssertEqual(status(id), .generating)

        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, ["Ответ"], "into the field it started in, still empty")
        XCTAssertEqual(status(id), .inserted)
    }

    func testAFreshInstructionArrivingInAnOpenKeyboardStartsToo() async {
        await coordinator.keyboardDidAppear()
        let id = send(target: nil)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.map(\.id), [id])
    }

    func testAFreshInstructionDoesNotTakeUnfinishedWorkAway() async {
        host.watchComposerState = .busy
        await coordinator.keyboardDidAppear()
        let id = send(target: nil)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)
        XCTAssertNil(status(id))
    }

    /// Delivered late from the system's queue, or the keyboard opened long
    /// after: whatever field is open now is not where it was asked for.
    func testAnOldInstructionForNoKeyboardWaitsForATap() async {
        await coordinator.keyboardDidAppear()
        let id = send(target: nil, createdAt: now.addingTimeInterval(-(WatchVoice.liveCommandWindow + 5)))
        await coordinator.reconcile()

        XCTAssertEqual(host.started.count, 0, "no reply spent and no clipboard read without a tap")
        XCTAssertEqual(host.reads, 0)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)
        XCTAssertEqual(host.ui.strip, .instructionReceived(preview: "Скажи, что занят"))
        XCTAssertNil(status(id))

        host.copied = .success(message)
        coordinator.stripPrimaryTapped()
        XCTAssertEqual(host.started.count, 1)
        coordinator.generationDidFinish(.success("Ответ"))

        XCTAssertEqual(host.inserted, [], "never by itself: it was not asked for in this field")
        XCTAssertEqual(status(id), .ready)
    }

    func testAReplyForAnotherFieldIsSavedForInsertResponse() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()

        host.document = UUID()
        coordinator.hostFieldDidChange()
        coordinator.generationDidFinish(.success("Ответ"))
        coordinator.keyboardWillDisappear()

        XCTAssertEqual(host.inserted, [])
        XCTAssertEqual(host.discards, 1)
        XCTAssertEqual(store.outcome(for: id)?.text, "Ответ")
        XCTAssertEqual(status(id), .ready)

        await coordinator.keyboardDidAppear()
        XCTAssertEqual(host.ui.strip, .responseReady(preview: "Ответ"))
        XCTAssertEqual(host.ui.indicator, .responseReady)

        coordinator.stripPrimaryTapped()
        XCTAssertEqual(host.inserted, ["Ответ"])
        XCTAssertEqual(status(id), .inserted)
        XCTAssertNil(store.outcome(for: id)?.text, "gone once it is used")
        XCTAssertNil(host.ui.strip)
    }

    func testLeavingDuringARequestPutsTheInstructionBack() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 1)

        coordinator.keyboardWillDisappear()
        XCTAssertFalse(coordinator.hasGenerationInFlight, "no request outlives the keyboard")
        XCTAssertEqual(host.cancels, 1)
        XCTAssertEqual(host.discards, 1)
        XCTAssertEqual(status(id), .queued)
        XCTAssertNotNil(store.command(id: id), "the instruction is still there")

        // The cancelled request ending late changes nothing.
        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, [])
        XCTAssertEqual(status(id), .queued)

        // Back in a new keyboard a moment later (the phone locked, a call
        // came): it goes on by itself.
        await coordinator.keyboardDidAppear()
        await coordinator.reconcile()
        XCTAssertEqual(host.started.map(\.id), [id, id], "the same command, and so the same key")
        XCTAssertEqual(status(id), .generating)
        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, ["Ответ"])
        XCTAssertEqual(status(id), .inserted)
    }

    /// Started with a tap long after it was asked, and left in the middle:
    /// the next keyboard offers it again and still starts nothing by itself.
    func testAnOldInstructionLeftDuringItsRequestIsOfferedAgain() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: nil, createdAt: now.addingTimeInterval(-(WatchVoice.liveCommandWindow + 5)))
        await coordinator.reconcile()
        coordinator.stripPrimaryTapped()
        XCTAssertEqual(host.started.count, 1)

        coordinator.keyboardWillDisappear()
        XCTAssertEqual(status(id), .queued)

        await coordinator.keyboardDidAppear()
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 1)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)

        coordinator.stripPrimaryTapped()
        XCTAssertEqual(host.started.map(\.id), [id, id], "the same command, and so the same key")
        XCTAssertEqual(status(id), .generating)
    }

    func testAnEditedAnswerIsWhatIsKept() async {
        host.copied = .success(message)
        host.before = "Уже написано"
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(status(id), .ready, "a field with text is not written over")

        host.draft = "Ответ, исправленный вручную"
        coordinator.keyboardWillDisappear()
        XCTAssertEqual(store.outcome(for: id)?.text, "Ответ, исправленный вручную")
    }

    func testAnOtherComposerClosesTheCommand() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()

        coordinator.composerReplaced()
        XCTAssertFalse(coordinator.hasGenerationInFlight)
        XCTAssertEqual(status(id), .cancelled)
        XCTAssertNil(store.command(id: id))
        XCTAssertNil(host.ui.strip)
    }

    func testAnInstructionDeliveredLateWaitsForATap() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let command = WatchVoiceCommand(
            envelope: .command(requestID: UUID().uuidString, instruction: "Скажи, что занят", language: .russian,
                               options: WatchVoiceOptions(mode: .reply), keyboardSessionID: nil,
                               createdAt: now.addingTimeInterval(-(WatchVoice.liveCommandWindow + 5))),
            targetSessionID: sessionID
        )!
        XCTAssertEqual(store.enqueue(command), .queued)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0, "confirmed too long ago for this field")
        XCTAssertEqual(host.reads, 0)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)
    }

    func testASavedReplyDoesNotGoOverWhatIsInTheField() async {
        let id = UUID().uuidString
        store.write(WatchVoiceOutcome(id: id, status: .ready, updatedAt: now, expiresAt: now.addingTimeInterval(600),
                                      text: "Ответ", instruction: "Скажи", kind: .reply))
        host.before = "Уже написано"
        await coordinator.keyboardDidAppear()
        coordinator.stripPrimaryTapped()
        XCTAssertEqual(host.inserted, [])
        XCTAssertEqual(host.shown.map(\.id), [id], "the composer asks Replace, Add or Cancel")
    }

    func testASavedReplyCanBeDismissed() async {
        let id = UUID().uuidString
        store.write(WatchVoiceOutcome(id: id, status: .ready, updatedAt: now, expiresAt: now.addingTimeInterval(600), text: "Ответ"))
        await coordinator.keyboardDidAppear()
        coordinator.stripDismissTapped()
        XCTAssertEqual(status(id), .dismissed)
        XCTAssertNil(store.outcome(for: id)?.text)
        XCTAssertNil(host.ui.strip)
    }

    // MARK: TEST 3: another chat or field

    func testAnotherFieldGetsNothingByItself() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()

        host.document = UUID()
        coordinator.hostFieldDidChange()
        coordinator.generationDidFinish(.success("Ответ"))

        XCTAssertEqual(host.inserted, [])
        XCTAssertEqual(status(id), .ready)
    }

    func testTheSameFieldWithOtherTextGetsNothingByItself() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        host.before = "Текст другого чата"
        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, [])
    }

    /// A keyboard killed with its app never ends its session, and the phone
    /// binds the next command to it. The keyboard the user then opens is
    /// the one on screen: the answer is written there with no tap.
    func testAnInstructionBoundToAKeyboardThatIsGoneStartsInTheOneOnScreen() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: "AAAAAAAA-0000-0000-0000-000000000000")
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 1)
        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, ["Ответ"])
        XCTAssertEqual(status(id), .inserted)
    }

    func testAnOldInstructionBoundToAnotherKeyboardWaitsForATap() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        send(target: "AAAAAAAA-0000-0000-0000-000000000000",
             createdAt: now.addingTimeInterval(-(WatchVoice.liveCommandWindow + 5)))
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.reads, 0)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)
    }

    func testTheAutoInsertSwitchIsHonoured() async {
        SharedSettings(defaults: defaults).setWatchAutoInsertEnabled(false)
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, [])
        XCTAssertEqual(status(id), .ready)
        XCTAssertTrue(coordinator.ownsComposer, "the composer shows it, with Insert")

        coordinator.composerDidInsert("Ответ")
        XCTAssertEqual(status(id), .inserted)
        XCTAssertFalse(coordinator.ownsComposer)
    }

    func testAFieldWithTextIsLeftAlone() async {
        host.before = "Мой черновик"
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, [])
    }

    func testClosingTheComposerDismissesTheResult() async {
        SharedSettings(defaults: defaults).setWatchAutoInsertEnabled(false)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.success("Ответ"))
        coordinator.composerDidClose()
        XCTAssertEqual(status(id), .dismissed)
        XCTAssertNil(store.outcome(for: id)?.text)
    }

    // MARK: Asked again

    /// One command from start to answer, in the keyboard on screen.
    @discardableResult
    private func ask(_ instruction: String, answer: String) async -> String {
        let id = send(target: sessionID, instruction: instruction)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.success(answer))
        return id
    }

    /// The first answer went in by itself and was not sent. Asked again on
    /// the watch, the new one takes its place: nothing is tapped on the phone.
    func testAskedAgainTheNewAnswerReplacesTheLastOne() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        await ask("Скажи, что занят", answer: "Сегодня занят, давайте в среду.")
        XCTAssertEqual(host.before, "Сегодня занят, давайте в среду.")

        let second = await ask("Короче", answer: "Занят, давайте в среду.")
        XCTAssertEqual(host.started.count, 2)
        XCTAssertEqual(host.inserted, ["Сегодня занят, давайте в среду.", "Занят, давайте в среду."])
        XCTAssertEqual(host.replaced, [nil, "Сегодня занят, давайте в среду."])
        XCTAssertEqual(host.before, "Занят, давайте в среду.")
        XCTAssertEqual(status(second), .inserted)
        XCTAssertFalse(coordinator.ownsComposer)

        // And once more: it is the last answer that gives way, not the first.
        await ask("Вежливее", answer: "К сожалению, занят. Может, в среду?")
        XCTAssertEqual(host.replaced.last, "Занят, давайте в среду.")
        XCTAssertEqual(host.before, "К сожалению, занят. Может, в среду?")
    }

    /// One character of the user's own, and it is their text.
    func testAnAnswerTheUserChangedIsNotReplaced() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        await ask("Скажи, что занят", answer: "Сегодня занят.")

        host.before = "Сегодня занят. Позвоню завтра"
        let second = await ask("Короче", answer: "Занят.")
        XCTAssertEqual(host.inserted, ["Сегодня занят."], "nothing is typed over what the user added")
        XCTAssertEqual(status(second), .ready)
        XCTAssertEqual(store.outcome(for: second)?.text, "Занят.")
        XCTAssertTrue(coordinator.ownsComposer, "the composer shows it, with Insert")
    }

    func testAnAnswerWithTheCaretInsideOrASelectionIsNotReplaced() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        await ask("Скажи, что занят", answer: "Сегодня занят.")

        // The caret was moved into it: something is about to be edited.
        host.before = "Сегодня"
        host.after = " занят."
        let second = await ask("Короче", answer: "Занят.")
        XCTAssertEqual(host.inserted.count, 1)
        XCTAssertEqual(status(second), .ready)
        coordinator.composerDidClose()

        // A selection would be replaced by typing.
        host.before = "Сегодня занят."
        host.after = ""
        host.selection = "занят."
        let third = await ask("Короче", answer: "Занят.")
        XCTAssertEqual(host.inserted.count, 1)
        XCTAssertEqual(status(third), .ready)
    }

    /// The same words in another field are not this keyboard's answer there.
    func testAnAnswerIsOnlyReplacedWhereItWasTyped() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        await ask("Скажи, что занят", answer: "Сегодня занят.")

        host.document = UUID()
        host.before = "Сегодня занят."
        coordinator.hostFieldDidChange()
        let second = await ask("Короче", answer: "Занят.")
        XCTAssertEqual(host.inserted, ["Сегодня занят."])
        XCTAssertEqual(status(second), .ready)
    }

    /// Insert in the composer, with Replace: the field holds the answer and
    /// nothing else, as after an automatic insert.
    func testAnAnswerPutInWithInsertIsReplacedToo() async {
        host.before = "Мой черновик"
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let first = await ask("Скажи, что занят", answer: "Сегодня занят.")
        XCTAssertEqual(status(first), .ready, "a field with text is not written over")

        host.before = "Сегодня занят."
        coordinator.composerDidInsert("Сегодня занят.")
        XCTAssertEqual(status(first), .inserted)

        let second = await ask("Короче", answer: "Занят.")
        XCTAssertEqual(host.inserted, ["Занят."])
        XCTAssertEqual(host.replaced, ["Сегодня занят."])
        XCTAssertEqual(status(second), .inserted)
    }

    /// Insert with Add: the answer follows the user's own words, and the
    /// field is theirs.
    func testAnAnswerAddedToTheUsersTextIsNotReplaced() async {
        host.before = "Мой черновик"
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        await ask("Скажи, что занят", answer: "Сегодня занят.")

        host.before = "Мой черновик Сегодня занят."
        coordinator.composerDidInsert(" Сегодня занят.")
        let second = await ask("Короче", answer: "Занят.")
        XCTAssertEqual(host.inserted, [])
        XCTAssertEqual(status(second), .ready)
    }

    func testTheAutoInsertSwitchAlsoStopsReplacing() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        await ask("Скажи, что занят", answer: "Сегодня занят.")
        SharedSettings(defaults: defaults).setWatchAutoInsertEnabled(false)
        let second = await ask("Короче", answer: "Занят.")
        XCTAssertEqual(host.inserted, ["Сегодня занят."])
        XCTAssertEqual(status(second), .ready)
    }

    /// An answer is in the composer waiting for Insert, and the user asks
    /// again on the watch instead of tapping it.
    func testAskedAgainAnAnswerWaitingForInsertGivesWay() async {
        host.before = "Мой черновик"
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let first = await ask("Скажи, что занят", answer: "Сегодня занят.")
        XCTAssertTrue(coordinator.ownsComposer)
        // Its answer is on screen, which is what the composer reports.
        host.watchComposerState = .busy

        let second = send(target: sessionID, instruction: "Короче")
        await coordinator.reconcile()

        XCTAssertEqual(host.closes, 1, "closed as its X would")
        XCTAssertEqual(status(first), .dismissed)
        XCTAssertNil(store.outcome(for: first)?.text, "the text it held is gone")
        XCTAssertEqual(host.started.map(\.id), [first, second])
        XCTAssertEqual(status(second), .generating)
        XCTAssertEqual(host.ui.indicator, .generating)

        coordinator.generationDidFinish(.success("Занят."))
        XCTAssertEqual(host.inserted, [], "the user's own text is still in the field")
        XCTAssertEqual(status(second), .ready)
    }

    /// An instruction that cannot start by itself takes nothing away.
    /// Copied again and asked again on the watch: the card the first try
    /// left on the phone is in nobody's way.
    func testAskedAgainTheCardOfARefusedPasteGivesWay() async {
        host.copied = .failure(.pasteDenied)
        host.asking = 2
        await coordinator.keyboardDidAppear()
        let first = send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.typedMessageOpens.count, 1)
        XCTAssertEqual(host.watchComposerState, .busy)

        host.copied = .success(message)
        host.asking = 0
        let second = send(target: sessionID, createdAt: clock.now)
        await coordinator.reconcile()
        XCTAssertEqual(host.closes, 1)
        XCTAssertEqual(host.started.map(\.id), [second])
        XCTAssertEqual(store.outcome(for: first)?.failure, .copiedMessageUnreadable, "what the watch was told stands")

        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, ["Ответ"])
    }

    /// The message typed into that card is the user's work.
    func testACardTheUserTypedInIsNotTakenAway() async {
        host.copied = .failure(.pasteDenied)
        host.asking = 2
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        host.watchComposerStamp = 99

        host.copied = .success(message)
        let second = send(target: sessionID, createdAt: clock.now)
        await coordinator.reconcile()
        XCTAssertEqual(host.closes, 0)
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)
        XCTAssertNil(status(second))
    }

    /// No internet, then asked again: the error in the composer is not what
    /// the user is working on.
    func testAskedAgainAfterAFailureTheNewInstructionRuns() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let first = send(target: sessionID)
        await coordinator.reconcile()
        // The composer shows the error, with Retry.
        host.watchComposerState = .busy
        host.watchComposerStamp = 5
        coordinator.generationDidFinish(.failure(.offline))
        XCTAssertEqual(status(first), .failed)

        let second = send(target: sessionID, createdAt: clock.now)
        await coordinator.reconcile()
        XCTAssertEqual(host.closes, 1)
        XCTAssertEqual(host.started.map(\.id), [first, second])
        XCTAssertEqual(store.outcome(for: first)?.failure, .offline)

        coordinator.generationDidFinish(.success("Ответ"))
        XCTAssertEqual(host.inserted, ["Ответ"])
        XCTAssertEqual(status(second), .inserted)
    }

    /// Retry tapped on the phone: from there on it is the user's request.
    func testAFailureTheUserTookUpIsNotTakenAway() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        host.watchComposerState = .busy
        host.watchComposerStamp = 5
        coordinator.generationDidFinish(.failure(.offline))
        host.watchComposerStamp = 6

        let second = send(target: sessionID, createdAt: clock.now)
        await coordinator.reconcile()
        XCTAssertEqual(host.closes, 0)
        XCTAssertEqual(host.started.count, 1)
        XCTAssertNil(status(second))
    }

    /// The keyboard hid while the message was copied again, and came back
    /// with the composer as it was left.
    func testWhatACommandLeftGivesWayAfterTheKeyboardComesBackToo() async {
        host.copied = .failure(.pasteDenied)
        host.asking = 2
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        coordinator.keyboardWillDisappear()
        await coordinator.keyboardDidAppear()
        XCTAssertEqual(host.watchComposerState, .busy)

        host.copied = .success(message)
        host.asking = 0
        let second = send(target: nil, createdAt: clock.now)
        await coordinator.reconcile()
        XCTAssertEqual(host.closes, 1)
        XCTAssertEqual(host.started.map(\.id), [second])
    }

    func testAnInstructionThatWaitsForATapLeavesAnAnswerInTheComposer() async {
        host.before = "Мой черновик"
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let first = await ask("Скажи, что занят", answer: "Сегодня занят.")
        host.watchComposerState = .busy

        send(target: sessionID, instruction: "Короче", createdAt: now.addingTimeInterval(-(WatchVoice.liveCommandWindow + 5)))
        await coordinator.reconcile()
        XCTAssertEqual(host.closes, 0)
        XCTAssertEqual(status(first), .ready)
        XCTAssertEqual(host.started.count, 1)
    }

    /// Said twice before the keyboard was opened: the second is what is meant.
    func testTheLastOfTwoInstructionsIsTheOneThatRuns() async {
        host.copied = .success(message)
        let first = send(target: nil, instruction: "Скажи, что занят", createdAt: now.addingTimeInterval(-10))
        let second = send(target: nil, instruction: "Нет, скажи, что приду", createdAt: now.addingTimeInterval(-2))
        await coordinator.keyboardDidAppear()

        XCTAssertEqual(host.started.map(\.id), [second])
        XCTAssertEqual(status(first), .dismissed)
        XCTAssertNil(store.command(id: first), "its instruction is gone with it")

        coordinator.generationDidFinish(.success("Приду."))
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 1, "the earlier one never runs, and spends no reply")
        XCTAssertEqual(host.inserted, ["Приду."])
        XCTAssertNil(host.ui.strip)
    }

    func testAnInstructionWaitingForATapGivesWayToAFreshOne() async {
        await coordinator.keyboardDidAppear()
        let old = send(target: nil, createdAt: now.addingTimeInterval(-(WatchVoice.liveCommandWindow + 5)))
        await coordinator.reconcile()
        XCTAssertEqual(host.ui.strip, .instructionReceived(preview: "Скажи, что занят"))

        host.copied = .success(message)
        let fresh = send(target: sessionID, instruction: "Скажи, что приду")
        await coordinator.reconcile()
        XCTAssertEqual(host.started.map(\.id), [fresh])
        XCTAssertEqual(status(old), .dismissed)

        coordinator.generationDidFinish(.success("Приду."))
        await coordinator.reconcile()
        XCTAssertEqual(host.inserted, ["Приду."])
        XCTAssertNil(host.ui.strip, "nothing is left to offer")
    }

    func testAskedAgainAnAnswerLeftInTheStripIsDropped() async {
        let saved = UUID().uuidString
        store.write(WatchVoiceOutcome(id: saved, status: .ready, updatedAt: now, expiresAt: now.addingTimeInterval(600),
                                      text: "Старый ответ", instruction: "Скажи", kind: .reply))
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        XCTAssertEqual(host.ui.strip, .responseReady(preview: "Старый ответ"))

        send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(status(saved), .dismissed)
        XCTAssertNil(store.outcome(for: saved)?.text)

        coordinator.generationDidFinish(.success("Новый ответ"))
        await coordinator.reconcile()
        XCTAssertEqual(host.inserted, ["Новый ответ"])
        XCTAssertNil(host.ui.strip)
    }

    /// Asked again while the first is still being written: one at a time,
    /// and the second answer takes the first one's place.
    func testAskedAgainDuringARequestBothAreAnsweredInTurn() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let first = send(target: sessionID)
        await coordinator.reconcile()
        let second = send(target: sessionID, instruction: "Короче")
        await coordinator.reconcile()
        XCTAssertEqual(host.started.map(\.id), [first], "a request on its way is not interrupted")

        coordinator.generationDidFinish(.success("Сегодня занят."))
        await coordinator.reconcile()
        XCTAssertEqual(host.started.map(\.id), [first, second])
        coordinator.generationDidFinish(.success("Занят."))
        XCTAssertEqual(host.inserted, ["Сегодня занят.", "Занят."])
        XCTAssertEqual(host.replaced, [nil, "Сегодня занят."])
        XCTAssertEqual(host.before, "Занят.")
    }

    // MARK: TEST 5: repeated delivery

    func testARepeatedDeliveryStartsNothingAndInsertsOnce() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 1)

        coordinator.generationDidFinish(.success("Ответ"))
        await coordinator.reconcile()

        let again = WatchVoiceCommand(envelope: .command(requestID: id, instruction: "Скажи, что занят", language: .russian,
                                                         options: WatchVoiceOptions(), keyboardSessionID: nil, createdAt: now),
                                      targetSessionID: sessionID)!
        XCTAssertEqual(store.enqueue(again), .duplicate)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 1)
        XCTAssertEqual(host.inserted, ["Ответ"])
    }

    func testASecondKeyboardCannotStartTheSameCommand() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        XCTAssertTrue(store.claim(id, now: now), "another keyboard process was first")
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
    }

    // MARK: TEST 6: cancellation

    func testACancelledInstructionGeneratesNothing() async {
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        store.cancel(id, now: now)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
    }

    func testCancellingStopsWhatIsRunning() async {
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 1)
        store.cancel(id, now: now)
        await coordinator.reconcile()
        XCTAssertEqual(host.cancels, 1)
        XCTAssertEqual(status(id), .cancelled)
        coordinator.generationDidFinish(.success("Поздно"))
        XCTAssertEqual(host.inserted, [], "an answer nobody wants any more")
    }

    func testStopInTheComposerIsReported() async {
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.failure(.cancelled))
        XCTAssertEqual(status(id), .cancelled)
    }

    // MARK: TEST 7: nothing copied

    func testNothingCopiedStillWritesAMessage() async {
        host.copied = .failure(.noSourceMessage)
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        guard case .compose(let plan)? = host.started.first?.plan else { return XCTFail("not a new message") }
        XCTAssertEqual(plan.instruction, "Скажи, что занят")
    }

    /// iOS asked, and the user's answer was no.
    func testARefusedPasteOpensTheCardToTypeIn() async {
        host.copied = .failure(.pasteDenied)
        host.asking = 2
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.typedMessageOpens, ["Скажи, что занят"])
        XCTAssertEqual(store.outcome(for: id)?.failure, .copiedMessageUnreadable)
    }

    /// iOS refuses a keyboard an old copy with nobody asked, and almost
    /// every clipboard holds one. It is not the message being answered, and
    /// what was said must not end in a card on the phone.
    func testAPasteRefusedWithNobodyAskedIsWrittenAsANewMessage() async {
        host.copied = .failure(.pasteDenied)
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID, dictated: true)
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1)
        XCTAssertEqual(host.typedMessageOpens, [])
        guard case .compose(let plan)? = host.started.first?.plan else { return XCTFail("not a new message") }
        XCTAssertEqual(plan.instruction, "Скажи, что занят")
        XCTAssertEqual(status(id), .generating)

        coordinator.generationDidFinish(.success("Сейчас занят, напишу позже."))
        XCTAssertEqual(host.inserted, ["Сейчас занят, напишу позже."])
        XCTAssertEqual(status(id), .inserted)
    }

    /// A quick reply only says how to answer. Without the message there is
    /// nothing for it to write.
    func testAQuickReplyIsNotWrittenWithoutTheMessage() async {
        host.copied = .failure(.pasteDenied)
        await coordinator.keyboardDidAppear()
        let polite = WatchQuickReply.polite.instruction(in: .russian)
        let id = send(target: sessionID, instruction: polite)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.typedMessageOpens, [polite])
        XCTAssertEqual(store.outcome(for: id)?.failure, .copiedMessageUnreadable)
    }

    // MARK: TEST 8 and 9: failures

    func testAFailedRequestIsReportedAndRecoverable() async {
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.failure(.offline))
        XCTAssertEqual(status(id), .failed)
        XCTAssertEqual(store.outcome(for: id)?.failure, .offline)
        XCTAssertEqual(store.outcome(for: id)?.failure?.offersRetry, true)
        XCTAssertEqual(host.inserted, [])
    }

    func testASpentQuotaIsReportedAsSuch() async {
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.failure(.quotaExhausted))
        XCTAssertEqual(store.outcome(for: id)?.failure, .quotaExhausted)
        XCTAssertEqual(store.outcome(for: id)?.failure?.offersRetry, false)
    }

    func testADictatedInstructionHasADictatedTurnsRoom() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let long = String(repeating: "а", count: 600)
        let id = send(target: sessionID, instruction: long, dictated: true)
        await coordinator.reconcile()
        guard case .reply(let plan)? = host.started.first?.plan else { return XCTFail("not a reply") }
        XCTAssertEqual(plan.instruction, long)
        XCTAssertTrue(plan.isVoice, "sent as a dictated instruction, like one spoken to the iPhone")
        XCTAssertEqual(status(id), .generating)
    }

    func testAnInstructionTooLongSaysSoOnTheWatchAndInTheStrip() async {
        await coordinator.keyboardDidAppear()
        host.copied = .success(message)
        let id = send(target: sessionID, instruction: String(repeating: "а", count: 281))
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(store.outcome(for: id)?.failure, .instructionTooLong)
        XCTAssertEqual(store.outcome(for: id)?.failureLimit, 280)
        XCTAssertEqual(host.ui.strip, .failure(.instructionTooLong))
    }

    // MARK: Full Access and the composer

    func testNoFullAccessStartsNothing() async {
        host.watchHasFullAccess = false
        await coordinator.keyboardDidAppear()
        send(target: "none-of-these")
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.ui.strip, .fullAccessRequired)
        XCTAssertEqual(host.reads, 0)
    }

    func testUnfinishedWorkOnScreenIsNotTakenAway() async {
        host.watchComposerState = .busy
        await coordinator.keyboardDidAppear()
        let id = send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)
        XCTAssertNil(status(id))
    }

    func testAnOpenReplyLendsItsCopiedMessage() async {
        host.watchComposerState = .replyDraft(message)
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 0, "already acquired by the persona tap")
        guard case .reply(let plan)? = host.started.first?.plan else { return XCTFail("not a reply") }
        XCTAssertEqual(plan.source, message.text)
    }

    // MARK: The copied message on the watch

    @discardableResult
    private func ask(_ id: String = UUID().uuidString, at time: Date? = nil) -> String {
        store.writePreviewRequest(WatchPreviewRequest(id: id, sessionID: sessionID, createdAt: time ?? now))
        return id
    }

    func testTheWatchIsShownTheCopiedMessage() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = ask()
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1, "the tap on the watch is the gesture")
        XCTAssertEqual(store.takePreview(id: id, now: now)?.preview, .ready(message.text))
    }

    func testEachAskIsAnsweredOnceAndACopyIsReadOnce() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = ask()
        await coordinator.reconcile()
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1)
        XCTAssertNotNil(store.takePreview(id: id, now: now))
        await coordinator.reconcile()
        XCTAssertNil(store.takePreview(id: id, now: now), "an ask already answered is not answered again")

        // The answer was lost and the app asks again: answered from memory.
        ask(id, at: now.addingTimeInterval(1))
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1)
        XCTAssertEqual(store.takePreview(id: id, now: now)?.preview.text, message.text)

        // Another persona's screen, the same copy: still one read.
        ask(at: now.addingTimeInterval(2))
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1)

        // Something new copied is read.
        host.pasteboardChanges += 1
        ask(at: now.addingTimeInterval(3))
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 2)
    }

    func testWhatTheWatchShowedIsWhatGetsAnswered() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let shown = ask()
        await coordinator.reconcile()

        send(target: sessionID, previewID: shown)
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1, "not read a second time")
        guard case .reply(let plan)? = host.started.first?.plan else { return XCTFail("not a reply") }
        XCTAssertEqual(plan.source, message.text)
    }

    func testACopyMadeAfterThePreviewWaitsForATap() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let shown = ask()
        await coordinator.reconcile()

        let other = ReplyContext(text: "А в пятницу?", source: .clipboard)
        host.copied = .success(other)
        host.pasteboardChanges += 1
        send(target: sessionID, previewID: shown)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0, "the watch showed another message")
        XCTAssertEqual(host.ui.indicator, .instructionReceived)

        coordinator.stripPrimaryTapped()
        guard case .reply(let plan)? = host.started.first?.plan else { return XCTFail("not a reply") }
        XCTAssertEqual(plan.source, other.text, "the tap reads what is copied now; the composer shows it")
    }

    func testAPreviewFromAnotherFieldIsNotUsed() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let shown = ask()
        await coordinator.reconcile()

        host.document = UUID()
        coordinator.hostFieldDidChange()
        send(target: sessionID, previewID: shown)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.ui.indicator, .instructionReceived)
    }

    func testAnAskForAnotherKeyboardIsNotAnswered() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let id = UUID().uuidString
        store.writePreviewRequest(WatchPreviewRequest(id: id, sessionID: UUID().uuidString, createdAt: now))
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 0)
        XCTAssertNil(store.takePreview(id: id, now: now))
    }

    func testTheWatchIsToldWhyThereIsNoMessage() async {
        await coordinator.keyboardDidAppear()
        let nothing = ask()
        await coordinator.reconcile()
        XCTAssertEqual(store.takePreview(id: nothing, now: now)?.preview.state, .nothingCopied)

        host.copied = .failure(.pasteDenied)
        host.pasteboardChanges += 1
        let denied = ask(at: now.addingTimeInterval(1))
        await coordinator.reconcile()
        XCTAssertEqual(store.takePreview(id: denied, now: now)?.preview.state, .pasteDenied)
    }

    func testTheOpenReplysMessageIsTheOneShown() async {
        host.watchComposerState = .replyDraft(message)
        await coordinator.keyboardDidAppear()
        let id = ask()
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 0, "the persona tap in the keyboard already read it")
        XCTAssertEqual(store.takePreview(id: id, now: now)?.preview.text, message.text)
    }

    func testNothingOfThePreviewOutlivesTheKeyboard() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        let shown = ask()
        await coordinator.reconcile()
        coordinator.keyboardWillDisappear()
        await coordinator.keyboardDidAppear()

        send(target: sessionID, previewID: shown)
        await coordinator.reconcile()
        XCTAssertEqual(host.started.count, 0, "a new keyboard does not hold the old preview")
    }

    // MARK: Watch Voice control

    func testANewCopyIsReadAgain() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        coordinator.controlTapped()
        XCTAssertEqual(host.reads, 1)

        let other = ReplyContext(text: "А в пятницу?", source: .clipboard)
        host.copied = .success(other)
        host.pasteboardChanges += 1
        send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 2, "what was read on the tap is not what is copied now")
        guard case .reply(let plan)? = host.started.first?.plan else { return XCTFail("not a reply") }
        XCTAssertEqual(plan.source, other.text)
    }

    func testTheControlReadsTheCopiedMessageOnceOnItsTap() async {
        host.copied = .success(message)
        await coordinator.keyboardDidAppear()
        XCTAssertEqual(host.reads, 0, "appearing reads nothing")
        coordinator.controlTapped()
        XCTAssertEqual(host.reads, 1)
        XCTAssertTrue(coordinator.isWaiting)
        XCTAssertEqual(host.ui.indicator, .waiting)
        XCTAssertEqual(host.ui.strip, .waiting)

        send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1, "the tap's read is the one that counts")
        XCTAssertFalse(coordinator.isWaiting)
        XCTAssertEqual(host.started.count, 1)
    }

    /// The tap's read can be refused with nobody asked, like any other: an
    /// old copy is not the message being answered.
    func testTheControlsReadRefusedWithNobodyAskedIsNothingCopied() async {
        host.copied = .failure(.pasteDenied)
        await coordinator.keyboardDidAppear()
        coordinator.controlTapped()
        send(target: sessionID)
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1)
        XCTAssertEqual(host.typedMessageOpens, [])
        guard case .compose(let plan)? = host.started.first?.plan else { return XCTFail("not a new message") }
        XCTAssertEqual(plan.instruction, "Скажи, что занят")
    }

    func testTheControlsReadTheUserRefusedOpensTheCard() async {
        host.copied = .failure(.pasteDenied)
        host.asking = 2
        await coordinator.keyboardDidAppear()
        coordinator.controlTapped()
        let id = send(target: sessionID, createdAt: clock.now)
        await coordinator.reconcile()
        XCTAssertEqual(host.reads, 1)
        XCTAssertEqual(host.started.count, 0)
        XCTAssertEqual(host.typedMessageOpens, ["Скажи, что занят"])
        XCTAssertEqual(store.outcome(for: id)?.failure, .copiedMessageUnreadable)
    }

    func testATapStopsWaiting() async {
        await coordinator.keyboardDidAppear()
        coordinator.controlTapped()
        coordinator.controlTapped()
        XCTAssertFalse(coordinator.isWaiting)
        XCTAssertNil(host.ui.strip)
    }

    func testAMissingWatchAppIsSaidOnTheTap() async {
        store.writeLink(WatchLinkSnapshot(isSupported: true, isActivated: true, isPaired: true, isWatchAppInstalled: false, updatedAt: now))
        await coordinator.keyboardDidAppear()
        XCTAssertEqual(host.ui.indicator, .installApp)
        coordinator.controlTapped()
        XCTAssertFalse(coordinator.isWaiting)
        XCTAssertEqual(host.ui.strip, .installWatchApp)
    }

    func testAClosedWatchAppIsSaid() async {
        pairWatch(contactAgo: nil)
        store.writeLink(WatchLinkSnapshot(isSupported: true, isActivated: true, isPaired: true, isWatchAppInstalled: true, updatedAt: now.addingTimeInterval(-600)))
        await coordinator.keyboardDidAppear()
        XCTAssertEqual(host.ui.indicator, .openWatchApp)
        coordinator.controlTapped()
        XCTAssertEqual(host.ui.strip, .openWatchApp)
    }

    func testWaitingEndsByItself() async {
        await coordinator.keyboardDidAppear()
        coordinator.controlTapped()
        XCTAssertTrue(coordinator.isWaiting)
        coordinator.keyboardWillDisappear()
        XCTAssertFalse(coordinator.isWaiting, "nothing keeps running for a keyboard off screen")
    }

    func testFullAccessIsAskedForOnTheTap() async {
        host.watchHasFullAccess = false
        await coordinator.keyboardDidAppear()
        coordinator.controlTapped()
        XCTAssertFalse(coordinator.isWaiting)
        XCTAssertEqual(host.ui.strip, .fullAccessRequired)
    }

    // MARK: TEST 14: no watch

    func testWithoutAWatchTheKeyboardIsWhatItWas() async throws {
        try? FileManager.default.removeItem(at: root)
        await coordinator.keyboardDidAppear()
        XCTAssertEqual(host.ui, WatchVoiceUI())
        coordinator.controlTapped()
        XCTAssertFalse(coordinator.isWaiting)
        try await Task.sleep(for: .milliseconds(120))
        XCTAssertNil(store.readSession(), "nothing is written for nobody")
        XCTAssertEqual(host.reads, 0)
    }

    // MARK: Sessions

    func testAnotherFieldIsAnotherSession() async {
        await coordinator.keyboardDidAppear()
        let first = sessionID
        coordinator.hostFieldDidChange()
        XCTAssertNotEqual(sessionID, first)
    }

    func testTheSessionIsPublishedAndEnded() async throws {
        await coordinator.keyboardDidAppear()
        let id = sessionID
        await eventually { self.store.readSession()?.id == id }
        XCTAssertEqual(store.readSession()?.id, id)
        XCTAssertEqual(store.readSession()?.isActive, true)
        XCTAssertEqual(store.readSession()?.documentID, host.document?.uuidString)
        coordinator.keyboardWillDisappear()
        await eventually { self.store.readSession()?.isActive == false }
        XCTAssertEqual(store.readSession()?.isActive, false)
    }

    /// The very first dictation: the app writes down that a watch is paired
    /// when the watch first talks to it, which is after this keyboard
    /// appeared. Without the session the phone would say "no keyboard open".
    func testTheSessionIsPublishedOnceAWatchIsKnown() async throws {
        try? FileManager.default.removeItem(at: root)
        await coordinator.keyboardDidAppear()
        let id = sessionID
        try await Task.sleep(for: .milliseconds(120))
        XCTAssertNil(store.readSession(), "nothing is written for nobody")

        pairWatch()
        await coordinator.reconcile()
        await eventually { self.store.readSession()?.id == id }
        XCTAssertEqual(store.readSession()?.id, id)
        XCTAssertEqual(store.readSession()?.isActive, true)
    }

    func testNothingFromTheFieldIsPublished() async throws {
        host.before = "секрет"
        host.after = "пароль"
        await coordinator.keyboardDidAppear()
        await eventually { self.store.readSession() != nil }
        let data = try Data(contentsOf: root.appendingPathComponent("keyboard-session.json"))
        let text = String(decoding: data, as: UTF8.self)
        XCTAssertFalse(text.contains("секрет"))
        XCTAssertFalse(text.contains("пароль"))
    }

    func testAnExpiredInstructionIsNotOffered() async {
        let old = WatchVoiceCommand(
            envelope: .command(instruction: "Старое", language: .russian, options: WatchVoiceOptions(), keyboardSessionID: nil,
                               createdAt: now.addingTimeInterval(-WatchVoice.commandLifetime - 1)),
            targetSessionID: nil
        )!
        XCTAssertEqual(store.enqueue(old), .queued)
        await coordinator.keyboardDidAppear()
        XCTAssertNil(host.ui.strip)
        XCTAssertEqual(status(old.id), .expired)
    }

    func testTheCopiedMessageIsNeverWrittenDown() async throws {
        host.copied = .success(ReplyContext(text: "личное сообщение", source: .clipboard))
        await coordinator.keyboardDidAppear()
        send(target: sessionID)
        await coordinator.reconcile()
        coordinator.generationDidFinish(.success("Ответ"))
        let enumerator = try XCTUnwrap(FileManager.default.enumerator(at: root, includingPropertiesForKeys: nil))
        for case let url as URL in enumerator {
            if let data = try? Data(contentsOf: url), let text = String(data: data, encoding: .utf8) {
                XCTAssertFalse(text.contains("личное сообщение"), url.lastPathComponent)
            }
        }
    }
}
