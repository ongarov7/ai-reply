import AVKit
import SwiftUI

enum TutorialVideoGuide {
    case voice
    case setup(SetupTutorialStep)

    var filePrefix: String {
        switch self {
        case .voice: "voice-setup-tutorial"
        case let .setup(step): step.filePrefix
        }
    }

    var key: String {
        switch self {
        case .voice: "tutorial.voice"
        case let .setup(step): "tutorial.setup.\(step.rawValue)"
        }
    }

    var accessibilityID: String {
        switch self {
        case .voice: "voiceTutorial"
        case let .setup(step): "setupTutorial.\(step.rawValue)"
        }
    }

    var playerLabel: LocalizedStringKey {
        switch self {
        case .voice: "tutorial.voice.player"
        case let .setup(step): step.title
        }
    }

    var silentNote: LocalizedStringKey {
        switch self {
        case .voice: "tutorial.voice.silent"
        case .setup: "tutorial.setup.silent"
        }
    }

    var russianFallbackNote: LocalizedStringKey {
        switch self {
        case .voice: "tutorial.voice.russianFallback"
        case .setup: "tutorial.setup.russianFallback"
        }
    }
}

/// A muted, offline player shared by the setup and dictation guides.
struct TutorialVideoPlayer: View {
    let language: AppLanguage
    let guide: TutorialVideoGuide
    var maximumPreviewHeight: CGFloat = 450
    var compactPreview = false
    @Environment(\.scenePhase) private var scenePhase
    @State private var player: AVPlayer?
    @State private var observer: Any?
    @State private var loadedResource: TutorialVideoResource?
    @State private var position = 0.0
    @State private var aspectRatio = 720.0 / 1560.0
    @State private var showsFullScreen = false
    @State private var startsFullScreenPlayback = false

    private var resource: TutorialVideoResource? {
        TutorialVideoResource.resolve(for: language, guide: guide)
    }

    var body: some View {
        let layout = compactPreview
            ? AnyLayout(HStackLayout(spacing: DS.Spacing.m))
            : AnyLayout(VStackLayout(spacing: DS.Spacing.xs))
        layout {
            if let resource {
                Group {
                    if showsFullScreen {
                        Color.black
                    } else {
                        VideoPlayer(player: player)
                    }
                }
                    .aspectRatio(aspectRatio, contentMode: .fit)
                    .frame(maxHeight: maximumPreviewHeight)
                    .clipShape(RoundedRectangle(cornerRadius: DS.Radius.medium))
                    .frame(width: compactPreview ? maximumPreviewHeight * aspectRatio : nil)
                    .accessibilityLabel(guide.playerLabel)
                    .accessibilityIdentifier("\(guide.accessibilityID).player")
                VStack(alignment: compactPreview ? .leading : .center, spacing: DS.Spacing.xxs) {
                    Button {
                        guard let player else { return }
                        if let loadedResource {
                            TutorialVideoPlayback.savePosition(0, for: loadedResource.language, guide: guide)
                        }
                        position = 0
                        player.seek(to: .zero)
                        startsFullScreenPlayback = true
                        showsFullScreen = true
                    } label: {
                        Label(position > 0 ? "tutorial.replay" : "tutorial.watch",
                              systemImage: position > 0 ? "arrow.counterclockwise" : "play.fill")
                            .frame(minHeight: DS.Layout.minimumTouchTarget)
                    }
                    .disabled(player == nil)
                    .accessibilityIdentifier("\(guide.accessibilityID).play")
                    Text(guide.silentNote)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                    if resource.language != language {
                        Text(guide.russianFallbackNote)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                            .accessibilityIdentifier("\(guide.accessibilityID).languageFallback")
                    }
                }
                .multilineTextAlignment(compactPreview ? .leading : .center)
                .frame(maxWidth: .infinity, alignment: compactPreview ? .leading : .center)
            } else {
                Text("tutorial.unavailable")
            }
        }
        .task(id: resource) { await prepare() }
        .fullScreenCover(isPresented: $showsFullScreen, onDismiss: {
            startsFullScreenPlayback = false
            pauseAndSave()
        }) {
            fullScreenPlayback
        }
        .onDisappear {
            // A full-screen presentation can hide its presenting view. Keep
            // the same player and observer alive until the guide actually exits.
            if !showsFullScreen { stop() }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { pauseAndSave() }
        }
    }

    private var fullScreenPlayback: some View {
        VStack(spacing: 0) {
            HStack {
                Spacer()
                Button { showsFullScreen = false } label: {
                    Label("common.close", systemImage: "xmark")
                        .font(.body.weight(.semibold))
                        .padding(.horizontal, DS.Spacing.m)
                        .frame(minWidth: DS.Layout.minimumTouchTarget,
                               minHeight: DS.Layout.minimumTouchTarget)
                }
                .buttonStyle(.plain)
                .foregroundStyle(.white)
                .accessibilityIdentifier("\(guide.accessibilityID).closeVideo")
            }
            .padding(.horizontal, DS.Spacing.s)
            VideoPlayer(player: player)
                .aspectRatio(aspectRatio, contentMode: .fit)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .accessibilityLabel(guide.playerLabel)
                .accessibilityIdentifier("\(guide.accessibilityID).fullscreenPlayer")
        }
        .background(Color.black.ignoresSafeArea())
        .onAppear {
            // This cover is presented only by the explicit Watch/Replay button.
            guard startsFullScreenPlayback else { return }
            startsFullScreenPlayback = false
            if scenePhase == .active { player?.play() }
        }
    }

    private func prepare() async {
        // Reappearing after full-screen playback keeps its player and progress.
        if loadedResource == resource, player != nil { return }
        stop()
        guard let resource else { return }
        let asset = AVURLAsset(url: resource.url)
        let duration = (try? await asset.load(.duration))?.seconds ?? 60
        let tracks = try? await asset.loadTracks(withMediaType: .video)
        let size = try? await tracks?.first?.load(.naturalSize)
        guard !Task.isCancelled else { return }
        if let size, size.width > 0, size.height > 0 {
            aspectRatio = Double(size.width / size.height)
        }
        let next = AVPlayer(playerItem: AVPlayerItem(asset: asset))
        next.isMuted = true
        let start = PasteTutorialPlayback.resumePosition(
            TutorialVideoPlayback.savedPosition(for: resource.language, guide: guide), duration: duration)
        _ = await next.seek(to: CMTime(seconds: start, preferredTimescale: 600))
        guard !Task.isCancelled else { return }
        position = start
        player = next
        loadedResource = resource
        observer = next.addPeriodicTimeObserver(
            forInterval: CMTime(seconds: 0.5, preferredTimescale: 600), queue: .main
        ) { [weak next] time in
            guard let next, player === next, time.seconds.isFinite else { return }
            position = time.seconds
            TutorialVideoPlayback.savePosition(time.seconds, for: resource.language, guide: guide)
        }
    }

    private func savePosition() {
        guard let loadedResource, let value = player?.currentTime().seconds, value.isFinite else { return }
        TutorialVideoPlayback.savePosition(value, for: loadedResource.language, guide: guide)
    }

    private func pauseAndSave() {
        player?.pause()
        savePosition()
    }

    private func stop() {
        savePosition()
        player?.pause()
        if let observer { player?.removeTimeObserver(observer) }
        observer = nil
        player = nil
        loadedResource = nil
        position = 0
    }
}

/// The first recording uses Russian iOS. Other locales visibly identify that
/// fallback while their written instructions remain in the selected app language.
struct TutorialVideoResource: Equatable {
    let language: AppLanguage
    let url: URL

    static func resolve(for language: AppLanguage, guide: TutorialVideoGuide, bundle: Bundle = .main) -> Self? {
        resolve(for: language, guide: guide) { bundle.url(forResource: $0, withExtension: "mp4") }
    }

    static func resolve(for language: AppLanguage, guide: TutorialVideoGuide, lookup: (String) -> URL?) -> Self? {
        if let url = lookup("\(guide.filePrefix)-\(language.rawValue)") {
            return Self(language: language, url: url)
        }
        if language != .russian, let url = lookup("\(guide.filePrefix)-ru") {
            return Self(language: .russian, url: url)
        }
        return nil
    }
}

enum TutorialVideoPlayback {
    static func savedPosition(for language: AppLanguage, guide: TutorialVideoGuide,
                              defaults: UserDefaults = .standard) -> Double {
        defaults.double(forKey: positionKey(for: language, guide: guide))
    }

    static func savePosition(_ position: Double, for language: AppLanguage, guide: TutorialVideoGuide,
                             defaults: UserDefaults = .standard) {
        defaults.set(position.isFinite ? max(0, position) : 0, forKey: positionKey(for: language, guide: guide))
    }

    private static func positionKey(for language: AppLanguage, guide: TutorialVideoGuide) -> String {
        "\(guide.key).position.\(language.rawValue)"
    }
}
