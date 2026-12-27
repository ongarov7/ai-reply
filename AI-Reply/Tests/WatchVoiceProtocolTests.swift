import XCTest
@testable import AIReply

/// The wire format between the watch and the phone: what is accepted, what
/// is refused, and that nothing is lost on the way.
final class WatchVoiceProtocolTests: XCTestCase {

    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    private func command(
        instruction: String = "Скажи, что я занят сегодня",
        createdAt: Date? = nil,
        requestID: String = UUID().uuidString
    ) -> WatchVoiceEnvelope {
        .command(requestID: requestID, instruction: instruction, language: .russian,
                 options: WatchVoiceOptions(mode: .reply, templateID: "client", responseLanguage: .kazakh, length: .long),
                 keyboardSessionID: UUID().uuidString, createdAt: createdAt ?? now)
    }

    // MARK: Encoding

    func testACommandSurvivesTheWire() throws {
        let original = command()
        let dictionary = try WatchVoiceCodec.dictionary(original)
        XCTAssertEqual(Array(dictionary.keys), [WatchVoice.payloadKey], "one key: no loose dictionaries")
        XCTAssertTrue(dictionary[WatchVoice.payloadKey] is Data, "a property-list type WatchConnectivity accepts")
        XCTAssertEqual(WatchVoiceCodec.envelope(from: dictionary), original)
    }

    // MARK: The copied message on the watch

    func testACommandNamesTheMessageTheWatchShowed() throws {
        let shown = UUID().uuidString
        let sent = WatchVoiceEnvelope.command(instruction: "Ответь вежливо.", language: .russian,
                                              options: WatchVoiceOptions(templateID: "friend"),
                                              keyboardSessionID: nil, previewID: shown, createdAt: now)
        let received = try XCTUnwrap(WatchVoiceCodec.envelope(from: try WatchVoiceCodec.dictionary(sent)))
        XCTAssertEqual(received.previewID, shown)
        XCTAssertNil(WatchVoiceValidator.problem(with: received, now: now))
        XCTAssertEqual(WatchVoiceCommand(envelope: received, targetSessionID: nil)?.previewID, shown)
    }

    func testACommandFromBeforePreviewsStillReads() throws {
        // A command file written by the first builds has no previewID.
        let old = WatchVoiceCommand(envelope: command(), targetSessionID: nil)!
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: WatchVoiceCodec.data(old)) as? [String: Any])
        object.removeValue(forKey: "previewID")
        let data = try JSONSerialization.data(withJSONObject: object)
        let decoded = try XCTUnwrap(WatchVoiceCodec.value(WatchVoiceCommand.self, from: data))
        XCTAssertNil(decoded.previewID)
        XCTAssertEqual(decoded.id, old.id)
    }

    func testAPreviewIdentifierIsAnIdentifier() {
        var bad = command()
        bad.previewID = "../../outcomes/x"
        XCTAssertEqual(WatchVoiceValidator.problem(with: bad, now: now), .invalidRequest)
    }

    func testOnlyTheWatchAsksForTheCopiedMessage() {
        XCTAssertNil(WatchVoiceValidator.problem(with: .request(.previewRequest, createdAt: now), now: now))
        XCTAssertEqual(WatchVoiceValidator.problem(with: .request(.previewRequest, source: .phone, createdAt: now), now: now),
                       .invalidRequest)
    }

    func testTheWatchIsShownTheStartOfALongMessage() throws {
        let long = String(repeating: "Ә", count: WatchVoice.maximumPreviewScalars + 50)
        let preview = WatchSourcePreview.ready(long)
        XCTAssertTrue(preview.isTruncated)
        XCTAssertEqual(preview.text?.unicodeScalars.count, WatchVoice.maximumPreviewScalars)
        XCTAssertNil(WatchVoiceValidator.problem(with: .preview(requestID: UUID().uuidString, preview: preview, createdAt: now), now: now))

        let short = WatchSourcePreview.ready("Можем встретиться завтра?")
        XCTAssertFalse(short.isTruncated)
        XCTAssertEqual(short.text, "Можем встретиться завтра?")
    }

    func testTheCutNeverSplitsACharacter() {
        // A family emoji is several scalars: it is kept whole or left out.
        let family = "👨‍👩‍👧"
        let text = String(repeating: "a", count: WatchVoice.maximumPreviewScalars - 2) + family
        let preview = WatchSourcePreview.ready(text)
        XCTAssertTrue(preview.isTruncated)
        XCTAssertFalse(preview.text?.contains("👨") ?? true)
        XCTAssertLessThanOrEqual(preview.text?.unicodeScalars.count ?? .max, WatchVoice.maximumPreviewScalars)
    }

    func testAnOversizedPreviewIsRefused() {
        var envelope = WatchVoiceEnvelope.preview(requestID: UUID().uuidString, preview: .ready("x"), createdAt: now)
        envelope.preview?.text = String(repeating: "x", count: WatchVoice.maximumPreviewScalars + 1)
        XCTAssertEqual(WatchVoiceValidator.problem(with: envelope, now: now), .invalidRequest)
    }

    func testQuickRepliesAreInstructionsInEveryLanguage() {
        for language in WatchVoiceLanguage.allCases {
            let texts = WatchQuickReply.allCases.map { $0.instruction(in: language) }
            XCTAssertEqual(Set(texts).count, texts.count, language.rawValue)
            for text in texts {
                XCTAssertFalse(text.trimmingCharacters(in: .whitespaces).isEmpty)
                XCTAssertLessThan(text.count, 80, "short enough for any limit")
            }
        }
        XCTAssertEqual(WatchQuickReply.polite.instruction(in: .russian), "Ответь вежливо.")
        XCTAssertEqual(WatchQuickReply.polite.instruction(in: .kazakh), "Сыпайы жауап бер.")
    }

    func testTheEnvelopeCarriesWhatTheProtocolPromises() {
        let envelope = command()
        XCTAssertEqual(envelope.version, WatchVoice.protocolVersion)
        XCTAssertEqual(envelope.type, .command)
        XCTAssertEqual(envelope.source, .watch)
        XCTAssertEqual(envelope.createdAt, now)
        XCTAssertNotNil(envelope.keyboardSessionID)
        XCTAssertEqual(envelope.language, .russian)
        XCTAssertNotNil(envelope.instruction)
    }

    func testAnotherDictionaryIsNotAnEnvelope() {
        XCTAssertNil(WatchVoiceCodec.envelope(from: [:]))
        XCTAssertNil(WatchVoiceCodec.envelope(from: ["text": "hello"]))
        XCTAssertNil(WatchVoiceCodec.envelope(from: [WatchVoice.payloadKey: Data("not json".utf8)]))
    }

    func testAnAudioPacketKeepsEnvelopeAndAudioApart() throws {
        let envelope = WatchVoiceEnvelope(requestID: UUID().uuidString, type: .transcribe, createdAt: now, source: .watch,
                                          language: .kazakh, audioMilliseconds: 3200)
        let audio = Data((0..<4096).map { UInt8($0 % 256) })
        let decoded = try XCTUnwrap(WatchVoiceAudioPacket.decode(try WatchVoiceAudioPacket.encode(envelope, audio: audio)))
        XCTAssertEqual(decoded.envelope, envelope)
        XCTAssertEqual(decoded.audio, audio)
    }

    func testABrokenAudioPacketIsRefused() {
        XCTAssertNil(WatchVoiceAudioPacket.decode(Data()))
        XCTAssertNil(WatchVoiceAudioPacket.decode(Data([0, 0, 0, 10, 1, 2])), "shorter than it claims")
        XCTAssertNil(WatchVoiceAudioPacket.decode(Data([0xFF, 0xFF, 0xFF, 0xFF, 1, 2, 3, 4])), "an absurd length")
    }

    // MARK: Audio in parts

    func testARecordingIsSplitIntoPartsThatFitTheFastChannel() {
        let audio = Data((0..<(150 * 1024)).map { UInt8($0 % 251) })
        let parts = WatchVoiceAudioAssembly.split(audio)
        XCTAssertEqual(parts.count, 3)
        XCTAssertTrue(parts.allSatisfy { $0.count <= WatchVoice.maximumAudioPartBytes })
        XCTAssertEqual(parts.reduce(Data(), +), audio)
        XCTAssertEqual(WatchVoiceAudioAssembly.split(Data([1, 2, 3])).count, 1)
        XCTAssertEqual(WatchVoiceAudioAssembly.split(Data()), [])
    }

    func testPartsComeBackTogetherInAnyOrderAndTwice() {
        let audio = Data((0..<(120 * 1024)).map { UInt8($0 % 239) })
        let parts = WatchVoiceAudioAssembly.split(audio)
        var assembly = WatchVoiceAudioAssembly()
        XCTAssertEqual(assembly.add(parts[2], part: 2, of: 3, requestID: "voice-request-1", now: now), .waiting)
        XCTAssertEqual(assembly.add(parts[0], part: 0, of: 3, requestID: "voice-request-1", now: now), .waiting)
        XCTAssertEqual(assembly.add(parts[0], part: 0, of: 3, requestID: "voice-request-1", now: now), .waiting, "a part sent again")
        XCTAssertEqual(assembly.add(parts[1], part: 1, of: 3, requestID: "voice-request-1", now: now), .complete(audio))
        XCTAssertEqual(assembly.pendingCount, 0)
    }

    func testAOnePartRecordingIsCompleteAtOnce() {
        var assembly = WatchVoiceAudioAssembly()
        XCTAssertEqual(assembly.add(Data([7, 8]), part: 0, of: 1, requestID: "voice-request-2", now: now), .complete(Data([7, 8])))
    }

    func testPartsThatDoNotAddUpAreRefused() {
        var assembly = WatchVoiceAudioAssembly()
        XCTAssertEqual(assembly.add(Data([1]), part: 3, of: 3, requestID: "voice-request-3", now: now), .rejected)
        XCTAssertEqual(assembly.add(Data([1]), part: 0, of: 0, requestID: "voice-request-3", now: now), .rejected)
        XCTAssertEqual(assembly.add(Data([1]), part: 0, of: WatchVoice.maximumAudioParts + 1, requestID: "voice-request-3", now: now), .rejected)
        XCTAssertEqual(assembly.add(Data([1]), part: 0, of: 2, requestID: "voice-request-3", now: now), .waiting)
        XCTAssertEqual(assembly.add(Data([2]), part: 1, of: 3, requestID: "voice-request-3", now: now), .rejected, "another count for the same recording")
    }

    func testTooMuchAudioIsRefused() {
        var assembly = WatchVoiceAudioAssembly()
        let big = Data(count: WatchVoice.maximumAudioBytes / 2 + 1)
        XCTAssertEqual(assembly.add(big, part: 0, of: 3, requestID: "voice-request-4", now: now), .waiting)
        XCTAssertEqual(assembly.add(big, part: 1, of: 3, requestID: "voice-request-4", now: now), .rejected)
    }

    func testPartsThatStopComingAreDropped() {
        var assembly = WatchVoiceAudioAssembly()
        XCTAssertEqual(assembly.add(Data([1]), part: 0, of: 2, requestID: "voice-request-5", now: now), .waiting)
        let later = now.addingTimeInterval(WatchVoiceAudioAssembly.lifetime + 1)
        XCTAssertEqual(assembly.add(Data([2]), part: 1, of: 2, requestID: "voice-request-5", now: later), .waiting,
                       "the first part is gone, so this one starts a new recording")
    }

    func testPartNumbersAreValidated() {
        var envelope = WatchVoiceEnvelope(requestID: UUID().uuidString, type: .transcribe, createdAt: now, source: .watch,
                                          language: .kazakh, audioMilliseconds: 12_000, audioPart: 1, audioParts: 3)
        XCTAssertNil(WatchVoiceValidator.problem(with: envelope, now: now))
        envelope.audioPart = 3
        XCTAssertEqual(WatchVoiceValidator.problem(with: envelope, now: now), .audioRejected)
        envelope.audioPart = nil
        envelope.audioParts = nil
        XCTAssertNil(WatchVoiceValidator.problem(with: envelope, now: now), "the first builds sent no part numbers")
    }

    // MARK: Validation

    func testAGoodCommandPasses() {
        XCTAssertNil(WatchVoiceValidator.problem(with: command(), now: now))
    }

    func testAnotherProtocolVersionIsRefusedByName() {
        var envelope = command()
        envelope.version = WatchVoice.protocolVersion + 1
        XCTAssertEqual(WatchVoiceValidator.problem(with: envelope, now: now), .unsupportedVersion)
    }

    func testIdentifiersCannotLeaveTheirDirectory() {
        for bad in ["", "short", "../../etc/passwd", "a/b/c/d/e/f/g/h", String(repeating: "a", count: 65), "имя-запроса-99"] {
            XCTAssertFalse(WatchVoiceIdentifier.isValid(bad), bad)
        }
        XCTAssertTrue(WatchVoiceIdentifier.isValid(WatchVoiceIdentifier.make()))
        XCTAssertEqual(WatchVoiceValidator.problem(with: command(requestID: "../evil-request"), now: now), .invalidRequest)
    }

    func testAnEmptyInstructionIsRefused() {
        XCTAssertEqual(WatchVoiceValidator.problem(with: command(instruction: "  \n "), now: now), .instructionEmpty)
    }

    func testAnImpossiblyLongInstructionIsRefused() {
        let long = String(repeating: "я", count: WatchVoice.maximumInstructionScalars + 1)
        XCTAssertEqual(WatchVoiceValidator.problem(with: command(instruction: long), now: now), .instructionTooLong)
        let longest = String(repeating: "я", count: WatchVoice.maximumInstructionScalars)
        XCTAssertNil(WatchVoiceValidator.problem(with: command(instruction: longest), now: now))
    }

    func testAnOldCommandExpires() {
        let late = now.addingTimeInterval(WatchVoice.commandLifetime + 1)
        XCTAssertEqual(WatchVoiceValidator.problem(with: command(), now: late), .expired)
        let inTime = now.addingTimeInterval(WatchVoice.commandLifetime - 1)
        XCTAssertNil(WatchVoiceValidator.problem(with: command(), now: inTime))
    }

    func testACommandFromTheFutureIsNotTrusted() {
        let future = now.addingTimeInterval(WatchVoice.clockTolerance + 1)
        XCTAssertEqual(WatchVoiceValidator.problem(with: command(createdAt: future), now: now), .expired)
    }

    func testRecordingLimitsAreTheServers() {
        func transcribe(_ milliseconds: Int?) -> WatchVoiceFailure? {
            WatchVoiceValidator.problem(with: WatchVoiceEnvelope(requestID: UUID().uuidString, type: .transcribe, createdAt: now,
                                                                 source: .watch, language: .english, audioMilliseconds: milliseconds), now: now)
        }
        XCTAssertNil(transcribe(WatchVoice.minimumAudioMilliseconds))
        XCTAssertNil(transcribe(40_000))
        XCTAssertEqual(transcribe(100), .audioRejected)
        XCTAssertEqual(transcribe(41_000), .audioRejected)
        XCTAssertEqual(transcribe(nil), .audioRejected)
    }

    // MARK: A recording that becomes a command on the phone

    func testARecordingNamesTheCommandItBecomes() throws {
        var envelope = WatchVoiceEnvelope(requestID: UUID().uuidString, type: .transcribe, createdAt: now, source: .watch,
                                          language: .russian, audioMilliseconds: 3200, audioPart: 0, audioParts: 1)
        envelope.commandID = UUID().uuidString
        envelope.options = WatchVoiceOptions(mode: .reply, templateID: "client", length: .short)
        envelope.previewID = UUID().uuidString
        XCTAssertNil(WatchVoiceValidator.problem(with: envelope, now: now))

        let packet = try WatchVoiceAudioPacket.encode(envelope, audio: Data([1, 2, 3]))
        let decoded = try XCTUnwrap(WatchVoiceAudioPacket.decode(packet))
        XCTAssertEqual(decoded.envelope, envelope)
        XCTAssertEqual(decoded.envelope.commandID, envelope.commandID)
        XCTAssertEqual(decoded.envelope.options, envelope.options)
    }

    func testACommandNameIsAnIdentifier() {
        var envelope = WatchVoiceEnvelope(requestID: UUID().uuidString, type: .transcribe, createdAt: now, source: .watch,
                                          language: .russian, audioMilliseconds: 3200)
        envelope.commandID = "../../inbox/x"
        XCTAssertEqual(WatchVoiceValidator.problem(with: envelope, now: now), .invalidRequest)
    }

    func testADictatedCommandSaysSo() throws {
        let sent = WatchVoiceEnvelope.command(instruction: "Скажи, что занят", language: .russian, options: WatchVoiceOptions(),
                                              keyboardSessionID: nil, dictated: true, createdAt: now)
        let received = try XCTUnwrap(WatchVoiceCodec.envelope(from: try WatchVoiceCodec.dictionary(sent)))
        XCTAssertEqual(received.dictated, true)
        XCTAssertNil(WatchVoiceValidator.problem(with: received, now: now))
        XCTAssertEqual(WatchVoiceCommand(envelope: received, targetSessionID: nil)?.isDictated, true)
        XCTAssertNil(WatchVoiceCommand(envelope: command(), targetSessionID: nil)?.isDictated, "typed, or a quick reply")
    }

    /// The new fields are optional on the wire: a watch or a phone from
    /// before them, and a command file written by one, still read.
    func testWhatWasWrittenBeforeTheShortFlowStillReads() throws {
        func without(_ keys: [String], _ data: Data) throws -> Data {
            var object = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
            for key in keys { object.removeValue(forKey: key) }
            return try JSONSerialization.data(withJSONObject: object)
        }
        var envelope = command()
        envelope.commandID = UUID().uuidString
        envelope.dictated = true
        let old = try without(["commandID", "dictated"], WatchVoiceCodec.data(envelope))
        let decoded = try XCTUnwrap(WatchVoiceCodec.value(WatchVoiceEnvelope.self, from: old))
        XCTAssertNil(decoded.commandID)
        XCTAssertNil(decoded.dictated)
        XCTAssertEqual(decoded.requestID, envelope.requestID)
        XCTAssertEqual(decoded.version, WatchVoice.protocolVersion, "the same protocol: nothing an older peer cannot read")

        let file = try WatchVoiceCodec.data(XCTUnwrap(WatchVoiceCommand(envelope: envelope, targetSessionID: nil)))
        let command = try XCTUnwrap(WatchVoiceCodec.value(WatchVoiceCommand.self, from: try without(["isDictated"], file)))
        XCTAssertNil(command.isDictated)

        let snapshot = WatchPhoneSnapshot(isSignedIn: true, replyInstructionLimit: 280, transcriptionAvailable: true,
                                          voiceInstructionLimit: 900)
        let phone = try XCTUnwrap(WatchVoiceCodec.value(WatchPhoneSnapshot.self,
                                                         from: try without(["voiceInstructionLimit"], WatchVoiceCodec.data(snapshot))))
        XCTAssertNil(phone.voiceInstructionLimit)
        XCTAssertEqual(phone.replyInstructionLimit, 280)
        XCTAssertEqual(WatchVoiceCodec.value(WatchPhoneSnapshot.self, from: try WatchVoiceCodec.data(snapshot)), snapshot)
    }

    // MARK: The pause that ends a dictation

    /// Feeds the detector a level every tenth of a second, as the watch
    /// does, and returns when it said the speaker had finished.
    private func endOfSpeech(_ segments: [(seconds: TimeInterval, level: Float)],
                             detector: inout WatchVoiceSilenceDetector) -> TimeInterval? {
        var tick = 0
        for segment in segments {
            for _ in 0..<Int((segment.seconds * 10).rounded()) {
                tick += 1
                let time = TimeInterval(tick) / 10
                if detector.add(level: segment.level, at: time) { return time }
            }
        }
        return nil
    }

    private func endOfSpeech(_ segments: [(seconds: TimeInterval, level: Float)]) -> TimeInterval? {
        var detector = WatchVoiceSilenceDetector()
        return endOfSpeech(segments, detector: &detector)
    }

    private let room: Float = -52
    private let voice: Float = -22

    func testAPauseAfterSpeechEndsTheRecording() throws {
        // A second of room, three of speech (to 4.0), then nothing.
        let ended = try XCTUnwrap(endOfSpeech([(1, room), (3, voice), (6, room)]))
        XCTAssertEqual(ended, 4.0 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
    }

    func testSilenceAloneNeverEndsIt() {
        XCTAssertNil(endOfSpeech([(40, room)]))
        // A room is never perfectly even.
        let flutter = (0..<400).map { (seconds: 0.1, level: room + Float($0 % 5) - 2) }
        XCTAssertNil(endOfSpeech(flutter))
    }

    /// Speaking from the first moment gives no background to compare with
    /// until the first pause. What was said before it still counts.
    func testSpeechFromTheFirstMomentIsStillSpeech() throws {
        let ended = try XCTUnwrap(endOfSpeech([(3, voice), (6, room)]))
        XCTAssertEqual(ended, 3.0 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
    }

    func testABreathBetweenSentencesDoesNotEndIt() throws {
        // Speech to 3.0, a breath to 4.5, speech to 6.5.
        let ended = try XCTUnwrap(endOfSpeech([(1, room), (2, voice), (1.5, room), (2, voice), (6, room)]))
        XCTAssertEqual(ended, 6.5 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
    }

    /// After a word or two people are often still finding the words.
    func testAfterOnlyAWordThePauseHasToBeLonger() throws {
        // "Ответь..." to 1.8, then thinking.
        let ended = try XCTUnwrap(endOfSpeech([(1, room), (0.8, voice), (6, room)]))
        XCTAssertEqual(ended, 1.8 + WatchVoiceSilenceDetector.pauseAfterFewWords, accuracy: 0.11)

        // The thought comes in time: it goes on, and ends after the phrase.
        let whole = try XCTUnwrap(endOfSpeech([(1, room), (0.8, voice), (2.2, room), (2, voice), (6, room)]))
        XCTAssertEqual(whole, 6.0 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
    }

    func testAClickOrACoughIsNotSpeech() {
        XCTAssertNil(endOfSpeech([(1, room), (0.2, -8), (10, room)]))
    }

    /// The tap and the "start" haptic are in the first moments of a recording.
    func testTheStartOfARecordingIsNotJudged() {
        XCTAssertNil(endOfSpeech([(0.4, -5), (10, room)]))
    }

    func testASteadyNoiseIsNotAVoice() {
        // A fan, a car: loud, and even.
        let noise = (0..<300).map { (seconds: 0.1, level: Float(-30 + ($0 % 7) - 3)) }
        XCTAssertNil(endOfSpeech(noise))
    }

    func testAVoiceOverNoiseIsHeard() throws {
        let ended = try XCTUnwrap(endOfSpeech([(1, -38), (3, -14), (6, -38)]))
        XCTAssertEqual(ended, 4.0 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
    }

    func testAQuietVoiceInAQuietRoomIsHeard() throws {
        let ended = try XCTUnwrap(endOfSpeech([(1, -62), (3, -41), (6, -62)]))
        XCTAssertEqual(ended, 4.0 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
    }

    /// A recorder with nothing to report says -160, or nothing a number can
    /// hold. Neither is a room, and neither stops a pause from being heard.
    func testNoSignalIsSilenceNotARoom() throws {
        var detector = WatchVoiceSilenceDetector()
        XCTAssertFalse(detector.add(level: .nan, at: 1))
        XCTAssertFalse(detector.add(level: -.infinity, at: 1.1))
        XCTAssertFalse(detector.add(level: -160, at: 1.2))
        XCTAssertFalse(detector.hasHeardSpeech)

        // No audio for the first second and a half, then an ordinary room:
        // the room is not mistaken for a voice over that nothing.
        XCTAssertNil(endOfSpeech([(1.5, -160), (10, room)]))

        // Digital silence between the words: the pause is still heard.
        let ended = try XCTUnwrap(endOfSpeech([(1, -160), (3, voice), (6, -160)]))
        XCTAssertEqual(ended, 4.0 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
    }

    func testALongDictationEndsAfterItsLastWord() throws {
        // Thirty seconds with a short breath every five.
        var segments: [(seconds: TimeInterval, level: Float)] = [(1, room)]
        for _ in 0..<6 { segments += [(4.4, voice), (0.6, room)] }
        segments.append((6, room))
        var detector = WatchVoiceSilenceDetector()
        let ended = try XCTUnwrap(endOfSpeech(segments, detector: &detector))
        // The last word ends at 30.4; the breath after it is part of the pause.
        XCTAssertEqual(ended, 30.4 + WatchVoiceSilenceDetector.pause, accuracy: 0.11)
        XCTAssertGreaterThan(detector.spoken, 20)
    }

    /// Two sentences as the watch's recorder reported them, in seconds and
    /// decibels: a quiet room, speech from 2.2 s to 6.5 s with a breath in
    /// it, and the room again. The recording ended there by itself.
    func testARealSentenceEndsTwoSecondsAfterItsLastWord() throws {
        let trace = """
            0.17 -48.4  0.27 -47.7  0.38 -50.7  0.48 -50.2  0.58 -51.7  0.69 -52.8  0.80 -52.7  0.91 -52.1
            1.01 -53.7  1.12 -53.6  1.23 -54.5  1.33 -55.6  1.44 -51.9  1.55 -53.7  1.65 -53.0  1.76 -52.6
            1.87 -54.3  1.98 -55.0  2.08 -54.1  2.18 -34.7  2.29 -33.9  2.39 -34.5  2.50 -38.2  2.61 -42.6
            2.71 -46.2  2.82 -41.3  2.93 -33.9  3.04 -34.9  3.14 -36.0  3.24 -35.7  3.35 -35.0  3.46 -36.3
            3.57 -40.5  3.68 -36.0  3.78 -29.6  3.89 -26.1  4.00 -25.4  4.10 -28.4  4.21 -30.0  4.31 -33.7
            4.42 -32.2  4.53 -33.5  4.63 -37.9  4.74 -42.4  4.85 -46.2  4.95 -26.7  5.06 -28.7  5.17 -30.0
            5.27 -27.9  5.37 -29.2  5.48 -28.4  5.59 -27.5  5.70 -29.4  5.81 -30.4  5.91 -30.4  6.02 -27.5
            6.13 -29.1  6.23 -29.5  6.34 -28.0  6.45 -30.2  6.56 -34.4  6.66 -38.8  6.77 -42.9  6.87 -46.6
            6.98 -49.1  7.08 -51.0  7.19 -53.2  7.30 -44.2  7.41 -47.7  7.51 -50.9  7.62 -54.0  7.73 -54.2
            7.84 -49.7  7.94 -51.2  8.05 -50.6  8.16 -52.7  8.27 -51.7  8.37 -50.4  8.48 -52.2
            """
        let numbers = trace.split(whereSeparator: \.isWhitespace).compactMap { Double($0) }
        XCTAssertEqual(numbers.count, 158)
        var detector = WatchVoiceSilenceDetector()
        var ended: TimeInterval?
        for index in stride(from: 0, to: numbers.count, by: 2) where ended == nil {
            if detector.add(level: Float(numbers[index + 1]), at: numbers[index]) { ended = numbers[index] }
        }
        XCTAssertEqual(try XCTUnwrap(ended), 8.48, accuracy: 0.001)
        XCTAssertGreaterThan(detector.spoken, 4)
        XCTAssertFalse(detector.heardOnlyNoise)
    }

    // MARK: A recording with no voice in it

    /// What a speech model writes for a room with nobody speaking is a
    /// guess. Such a recording is shown on the watch, not sent on by itself.
    func testARoomWithNobodySpeakingIsOnlyNoise() {
        var quiet = WatchVoiceSilenceDetector()
        XCTAssertNil(endOfSpeech([(4, room)], detector: &quiet))
        XCTAssertTrue(quiet.heardOnlyNoise)

        var cough = WatchVoiceSilenceDetector()
        XCTAssertNil(endOfSpeech([(1, room), (0.2, -8), (3, room)], detector: &cough))
        XCTAssertTrue(cough.heardOnlyNoise)

        var fan = WatchVoiceSilenceDetector()
        let noise = (0..<60).map { (seconds: 0.1, level: Float(-30 + ($0 % 7) - 3)) }
        XCTAssertNil(endOfSpeech(noise, detector: &fan))
        XCTAssertTrue(fan.heardOnlyNoise)
    }

    func testARecordingWithAVoiceIsNotOnlyNoise() {
        // Done was tapped in the middle of a word: no pause was heard.
        var stopped = WatchVoiceSilenceDetector()
        XCTAssertNil(endOfSpeech([(1, room), (2, voice)], detector: &stopped))
        XCTAssertFalse(stopped.heardOnlyNoise)

        var finished = WatchVoiceSilenceDetector()
        XCTAssertNotNil(endOfSpeech([(1, room), (3, voice), (6, room)], detector: &finished))
        XCTAssertFalse(finished.heardOnlyNoise)
    }

    /// A recorder that reports no levels says nothing about the recording,
    /// so nothing is held back because of it.
    func testNoLevelsAtAllAreNotCalledNoise() {
        var detector = WatchVoiceSilenceDetector()
        XCTAssertFalse(detector.heardOnlyNoise)
        XCTAssertNil(endOfSpeech([(4, -160)], detector: &detector))
        XCTAssertFalse(detector.heardOnlyNoise)
        XCTAssertFalse(detector.add(level: .nan, at: 5))
        XCTAssertFalse(detector.heardOnlyNoise)
    }

    func testTheMeterIsAShareOfItsScale() {
        XCTAssertEqual(WatchVoiceSilenceDetector.meter(-160), 0)
        XCTAssertEqual(WatchVoiceSilenceDetector.meter(-55), 0)
        XCTAssertEqual(WatchVoiceSilenceDetector.meter(-35), 0.5, accuracy: 0.001)
        XCTAssertEqual(WatchVoiceSilenceDetector.meter(0), 1)
        XCTAssertEqual(WatchVoiceSilenceDetector.meter(.nan), 0)
    }

    // MARK: Language

    func testTheChosenLanguageIsHeardFirst() {
        XCTAssertEqual(WatchVoiceLanguage.kazakh.transcriptionHints, ["kk", "ru", "en"])
        XCTAssertEqual(WatchVoiceLanguage.russian.transcriptionHints, ["ru", "en", "kk"])
        XCTAssertEqual(WatchVoiceLanguage.english.transcriptionHints, ["en", "ru", "kk"])
    }

    func testAppleDictationIsOnlyOfferedWhereAppleHasIt() {
        XCTAssertTrue(WatchVoiceLanguage.russian.hasSystemDictation)
        XCTAssertTrue(WatchVoiceLanguage.english.hasSystemDictation)
        XCTAssertFalse(WatchVoiceLanguage.kazakh.hasSystemDictation)
    }

    // MARK: Delivery

    func testASendThatFailedIsTriedOnceMoreThenQueued() {
        XCTAssertEqual(WatchVoiceDelivery.step(afterAttempt: 1, isReachable: true), .retry(after: 1))
        XCTAssertEqual(WatchVoiceDelivery.step(afterAttempt: 2, isReachable: true), .queueForLater)
    }

    func testAnUnreachablePhoneGoesStraightToTheQueue() {
        XCTAssertEqual(WatchVoiceDelivery.step(afterAttempt: 1, isReachable: false), .queueForLater)
    }

    func testOnlyWhatRetryCanFixOffersRetry() {
        XCTAssertTrue(WatchVoiceFailure.offline.offersRetry)
        XCTAssertTrue(WatchVoiceFailure.phoneUnreachable.offersRetry)
        XCTAssertFalse(WatchVoiceFailure.quotaExhausted.offersRetry)
        XCTAssertFalse(WatchVoiceFailure.fullAccessRequired.offersRetry)
        XCTAssertFalse(WatchVoiceFailure.microphoneDenied.offersRetry)
    }
}
