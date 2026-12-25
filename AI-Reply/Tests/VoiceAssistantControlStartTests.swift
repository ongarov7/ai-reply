import AppIntents
import AVFoundation
import XCTest
@testable import AIReply

final class VoiceAssistantControlStartTests: XCTestCase {
    func testPreparedControlStillPrefersBackgroundAndOnlyOffersForegroundOnDemand() throws {
        guard #available(iOS 26.0, *) else { throw XCTSkip("Dynamic foreground requires iOS 26") }
        XCTAssertFalse(StartVoiceAssistantIntent.openAppWhenRun)
        XCTAssertEqual(StartVoiceAssistantIntent.supportedModes, [.background, .foreground(.dynamic)])
    }

    @MainActor
    func testDeniedControlOffersSettingsImmediatelyAndKeepsPriorReplyAfterGrant() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let store = VoiceAssistantStore(rootURL: root)
        let saved = VoiceAssistantSnapshot(sessionID: "previous", phase: .responseReady,
                                           transcript: "Instruction", response: "Saved reply")
        XCTAssertTrue(store.writeSnapshot(saved))
        var permission = AVAudioApplication.recordPermission.denied
        let voice = VoiceAssistantController(store: store, recordPermission: { permission },
                                             protectedDataAvailable: { true })
        do {
            try await voice.startFromControl()
            XCTFail("Control should reject denied microphone access")
        } catch let failure as VoiceAssistantControlStartError {
            XCTAssertEqual(failure.message, voice.copy.permission)
        }
        XCTAssertFalse(voice.isPresented)
        voice.open()
        XCTAssertTrue(voice.microphoneAccessDenied)
        XCTAssertFalse(voice.isBusy)
        XCTAssertEqual(voice.snapshot, saved)

        permission = .granted
        voice.refreshPublishedState()
        XCTAssertFalse(voice.microphoneAccessDenied)
        XCTAssertFalse(voice.isBusy)
        XCTAssertEqual(voice.snapshot, saved)
        XCTAssertEqual(store.readSnapshot(), saved)
    }

    @MainActor
    func testUndeterminedPermissionStillShowsFirstUseInsteadOfSettings() {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let voice = VoiceAssistantController(store: VoiceAssistantStore(rootURL: root),
                                             recordPermission: { .undetermined })
        voice.open()
        XCTAssertFalse(voice.microphoneAccessDenied)
        XCTAssertFalse(voice.isBusy)
    }

    @MainActor
    func testOpeningAfterControlFailureShowsTheErrorWithoutStartingAnotherRecording() {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let voice = VoiceAssistantController(store: VoiceAssistantStore(rootURL: root))
        voice.snapshot = VoiceAssistantSnapshot(sessionID: "blocked", phase: .error, error: voice.copy.activityStartFailed)
        let before = voice.snapshot
        voice.open()
        XCTAssertTrue(voice.isPresented)
        XCTAssertFalse(voice.isBusy)
        XCTAssertEqual(voice.snapshot, before)
        XCTAssertNotEqual(voice.copy.activityStartFailed, voice.copy.liveActivityRequired)
    }

    func testActivityLinkOnlyOpensTheExistingTurnAndShortcutCanStillStartDictation() {
        let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        let now = Date()
        for start in [false, true] {
            VoiceAssistantLaunchRequest.request(startWhenPossible: start, now: now, at: file)
            XCTAssertEqual(VoiceAssistantLaunchRequest.consume(now: now, at: file)?.startWhenPossible, start)
            XCTAssertNil(VoiceAssistantLaunchRequest.consume(now: now, at: file))
        }
        VoiceAssistantLaunchRequest.request(startWhenPossible: true, now: now, at: file)
        XCTAssertNil(VoiceAssistantLaunchRequest.consume(now: now.addingTimeInterval(31), at: file))
    }

    func testAppKeyboardAndControlCenterExtensionSupportBothDeviceFamilies() throws {
        let app = Bundle.main
        let plugins = try XCTUnwrap(app.builtInPlugInsURL)
        for bundle in [app, try XCTUnwrap(Bundle(url: plugins.appendingPathComponent("AIReplyVoiceWidgets.appex"))),
                       try XCTUnwrap(Bundle(url: plugins.appendingPathComponent("ReplyKeyboardExtension.appex")))] {
            let families = try XCTUnwrap(bundle.object(forInfoDictionaryKey: "UIDeviceFamily") as? [Int])
            XCTAssertTrue(families.contains(1) && families.contains(2), bundle.bundlePath)
        }
        XCTAssertEqual(app.object(forInfoDictionaryKey: "NSSupportsLiveActivities") as? Bool, true)
        let modes = try XCTUnwrap(app.object(forInfoDictionaryKey: "UIBackgroundModes") as? [String])
        XCTAssertTrue(modes.contains("audio"))
    }

    /// A system control is not permission to bypass the app's explicit audio
    /// consent. This refusal must happen before session/UI/capture mutation.
    @MainActor
    func testControlWithoutVoiceConsentDoesNotStartOrOpenTheAppInterface() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("voice-control-preflight-" + UUID().uuidString)
        let store = VoiceAssistantStore(rootURL: root)
        let key = "voiceAssistant.audioConsent.v1"
        let previousConsent = UserDefaults.standard.object(forKey: key)
        UserDefaults.standard.set(false, forKey: key)
        let voice = VoiceAssistantController(store: store)
        defer {
            voice.stop(clearPrivateContext: true)
            if let previousConsent { UserDefaults.standard.set(previousConsent, forKey: key) }
            else { UserDefaults.standard.removeObject(forKey: key) }
            try? FileManager.default.removeItem(at: root)
        }
        let before = voice.snapshot
        voice.sourceMessage = "An earlier deliberately supplied message"

        do {
            try await voice.startFromControl()
            XCTFail("A control started voice without its explicit consent")
        } catch let error as VoiceAssistantControlStartError {
            XCTAssertFalse(error.localizedDescription.isEmpty)
        }

        XCTAssertFalse(voice.isPresented)
        XCTAssertFalse(voice.isStarting)
        XCTAssertFalse(voice.isCapturing)
        XCTAssertEqual(voice.snapshot, before)
        XCTAssertEqual(store.readSnapshot(), before)
        XCTAssertEqual(voice.sourceMessage, "An earlier deliberately supplied message")
    }
}
