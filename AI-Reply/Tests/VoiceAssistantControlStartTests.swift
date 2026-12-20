import XCTest
@testable import AIReply

final class VoiceAssistantControlStartTests: XCTestCase {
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
