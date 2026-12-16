import UIKit

/// The light tap under a key.
///
/// `prepare()` after each key keeps the vibration engine awake, so the next
/// tap has no delay. The generator lets it sleep only some seconds later,
/// and a keyboard that left the screen can be suspended before that. So the
/// generator goes away together with the keyboard.
@MainActor
final class KeyHaptics {

    /// On only while the keyboard is on screen, and only with Full Access.
    var isEnabled = false {
        didSet { if !isEnabled { generator = nil } }
    }

    private var generator: UIImpactFeedbackGenerator?

    /// Whether a generator, and with it perhaps the engine, is being held.
    var isHoldingEngine: Bool { generator != nil }

    func play(intensity: CGFloat) {
        guard isEnabled else { return }
        let generator = self.generator ?? UIImpactFeedbackGenerator(style: .light)
        self.generator = generator
        generator.impactOccurred(intensity: intensity)
        generator.prepare()
    }
}
