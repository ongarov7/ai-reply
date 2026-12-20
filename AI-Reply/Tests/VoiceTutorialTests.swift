import XCTest
import AVFoundation
import SwiftUI
@testable import AIReply

final class VoiceTutorialTests: XCTestCase {
    func testMissingLocalizedFootageUsesTheRussianRecordingAndIdentifiesItsLanguage() throws {
        let russian = URL(fileURLWithPath: "/tutorial-tests/voice-setup-tutorial-ru.mp4")
        for language in AppLanguage.allCases {
            let resource = try XCTUnwrap(TutorialVideoResource.resolve(for: language, guide: .voice) {
                $0 == "voice-setup-tutorial-ru" ? russian : nil
            })
            XCTAssertEqual(resource.language, .russian)
            XCTAssertEqual(resource.url, russian)
        }
        XCTAssertNil(TutorialVideoResource.resolve(for: .kazakh, guide: .voice, lookup: { _ in nil }))
        let localized = URL(fileURLWithPath: "/tutorial-tests/voice-setup-tutorial-kk.mp4")
        let resource = try XCTUnwrap(TutorialVideoResource.resolve(for: .kazakh, guide: .voice) {
            $0 == "voice-setup-tutorial-kk" ? localized : russian
        })
        XCTAssertEqual(resource.language, .kazakh)
        XCTAssertEqual(resource.url, localized)
    }

    func testVoicePlaybackDoesNotOverwriteOtherTutorialProgress() throws {
        let suite = "VoiceTutorialPlaybackTests.\(UUID())"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        PasteTutorialPlayback.savePosition(10, for: .russian, defaults: defaults)
        KeyboardTutorialPlayback.savePosition(12, for: .russian, defaults: defaults)
        TutorialVideoPlayback.savePosition(20, for: .russian, guide: .voice, defaults: defaults)
        for (index, step) in SetupTutorialStep.allCases.enumerated() {
            TutorialVideoPlayback.savePosition(Double(index + 25), for: .russian, guide: .setup(step), defaults: defaults)
        }
        XCTAssertEqual(TutorialVideoPlayback.savedPosition(for: .russian, guide: .voice, defaults: defaults), 20)
        for (index, step) in SetupTutorialStep.allCases.enumerated() {
            XCTAssertEqual(TutorialVideoPlayback.savedPosition(for: .russian, guide: .setup(step), defaults: defaults),
                           Double(index + 25))
        }
        XCTAssertEqual(defaults.double(forKey: "tutorial.voice.position.ru"), 20)
        XCTAssertEqual(PasteTutorialPlayback.savedPosition(for: .russian, defaults: defaults), 10)
        XCTAssertEqual(KeyboardTutorialPlayback.savedPosition(for: .russian, defaults: defaults), 12)
        TutorialVideoPlayback.savePosition(.nan, for: .russian, guide: .voice, defaults: defaults)
        XCTAssertEqual(TutorialVideoPlayback.savedPosition(for: .russian, guide: .voice, defaults: defaults), 0)
    }

    @MainActor
    func testRecordedVoiceGuideIsBundledPortraitSilentH264() async throws {
        let resource = try XCTUnwrap(TutorialVideoResource.resolve(for: .russian, guide: .voice))
        XCTAssertEqual(resource.language, .russian)
        try await assertSilentPortraitVideo(resource, durationRange: 15...150)
    }

    @MainActor
    func testFirstRunClipsAreBundledInSetupOrderAndAvailableInEveryAppLanguage() async throws {
        let order = SetupTutorialStep.allCases
        XCTAssertEqual(order, [.keyboardInstallation, .keyboardFullAccess, .microphonePermission, .microphoneUse])
        let files = ["ios-keyboard-installation-ru.mp4", "ios-keyboard-full-access-ru.mp4",
                     "ios-microphone-permission-ru.mp4", "ios-microphone-use-ru.mp4"]
        for (step, filename) in zip(order, files) {
            let guide = TutorialVideoGuide.setup(step)
            let resource = try XCTUnwrap(TutorialVideoResource.resolve(for: .russian, guide: guide))
            XCTAssertEqual(resource.url.lastPathComponent, filename)
            for language in AppLanguage.allCases {
                XCTAssertEqual(TutorialVideoResource.resolve(for: language, guide: guide), resource)
            }
            try await assertSilentPortraitVideo(resource, durationRange: 1...150)
        }
    }

    @MainActor
    private func assertSilentPortraitVideo(_ resource: TutorialVideoResource,
                                           durationRange: ClosedRange<Double>) async throws {
        let asset = AVURLAsset(url: resource.url)
        let duration = try await asset.load(.duration).seconds
        XCTAssertTrue(durationRange.contains(duration), "\(duration) seconds outside \(durationRange)")
        let audio = try await asset.loadTracks(withMediaType: .audio)
        XCTAssertTrue(audio.isEmpty)
        let tracks = try await asset.loadTracks(withMediaType: .video)
        let track = try XCTUnwrap(tracks.first)
        let size = try await track.load(.naturalSize)
        XCTAssertGreaterThan(size.height, size.width)
        let formats = try await track.load(.formatDescriptions)
        XCTAssertEqual(formats.map { CMFormatDescriptionGetMediaSubType($0) }, [kCMVideoCodecType_H264])
    }

    func testSetupStepsUseTheExactCatalogKeys() {
        // Interpolating a step into a LocalizedStringKey makes it a format
        // argument. The catalog contains a separate literal key for each step.
        for step in SetupTutorialStep.allCases {
            let prefix = "tutorial.setup.\(step.rawValue)"
            let title = LocalizedStringKey(prefix + ".title")
            XCTAssertEqual(step.title, title)
            XCTAssertEqual(step.instructions, LocalizedStringKey(prefix + ".body"))
            XCTAssertEqual(TutorialVideoGuide.setup(step).playerLabel, title)
        }
    }

    func testSetupInstructionsAndRussianVideoNoticeAreTranslatedInEveryAppLanguage() throws {
        let names = ["title", "nav", "body", "settings", "denied", "openDictation", "ios17", "privacy", "silent",
                     "player", "russianFallback", "controlCenter.title", "practice.title", "practice.launch",
                     "practice.open", "practice.add", "practice.search", "practice.typeName", "practice.finish"]
            + ["permission", "openControlCenter", "openControlGallery", "searchControl", "control", "finishControl",
               "activity", "try", "practice.recording", "practice.done"]
                .flatMap { ["\($0).title", "\($0).body"] }
        let setupNames = ["title", "silent", "skip", "russianFallback", "progress %lld %lld"]
            + SetupTutorialStep.allCases.flatMap { ["\($0.rawValue).title", "\($0.rawValue).body"] }
        let keys = names.map { "tutorial.voice.\($0)" } + setupNames.map { "tutorial.setup.\($0)" }
        var english: [String: String] = [:]
        for language in AppLanguage.allCases {
            let path = try XCTUnwrap(Bundle.main.path(forResource: "Localizable", ofType: "strings",
                                                      inDirectory: "\(language.rawValue).lproj"))
            let table = try XCTUnwrap(NSDictionary(contentsOfFile: path) as? [String: String])
            for key in keys {
                let value = try XCTUnwrap(table[key], "\(key) in \(language.rawValue)")
                XCTAssertFalse(value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                if language == .english {
                    english[key] = value
                } else {
                    XCTAssertNotEqual(value, english[key], "\(key) is untranslated in \(language.rawValue)")
                }
            }
        }
    }
}
