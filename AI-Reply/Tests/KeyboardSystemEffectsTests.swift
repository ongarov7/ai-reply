import UIKit
import XCTest
@testable import AIReply

/// What iOS adds to a keyboard by itself and the keyboard turns off: the blur
/// over a scroll view under a safe area, and a vibration engine left awake
/// after the keyboard is gone.
@MainActor
final class KeyboardSystemEffectsTests: XCTestCase {

    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
    }

    /// A keyboard scroll view at the very top of the screen, under the status
    /// bar, with content of the given height.
    private func show(contentHeight: CGFloat) async throws -> (scrollView: UIScrollView, content: UIView) {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        let host = UIViewController()
        window.rootViewController = host
        window.isHidden = false
        self.window = window
        try XCTSkipIf(window.safeAreaInsets.top == 0, "This device has no safe area at the top")

        let scrollView = UIScrollView(frame: CGRect(x: 0, y: 0, width: 300, height: 44))
        scrollView.ignoreSystemEdges()
        let content = UILabel(frame: CGRect(x: 0, y: 0, width: 300, height: contentHeight))
        content.text = "Дос"
        scrollView.addSubview(content)
        scrollView.contentSize = content.bounds.size
        host.view.addSubview(scrollView)
        // The system adds its effect after the first frames, not at once.
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertGreaterThan(scrollView.safeAreaInsets.top, 0)
        return (scrollView, content)
    }

    /// Everything drawn over the content, however deep.
    private func visibleViews(over content: UIView, in scrollView: UIScrollView) -> [UIView] {
        func leaves(_ view: UIView) -> [UIView] {
            guard !view.isHidden, view.alpha > 0.01 else { return [] }
            return view.subviews.isEmpty ? [view] : view.subviews.flatMap(leaves)
        }
        guard let index = scrollView.subviews.firstIndex(of: content) else { return [] }
        return scrollView.subviews[(index + 1)...].flatMap(leaves)
    }

    /// The persona row: exactly as tall as its pills.
    func testSystemDoesNotBlurARow() async throws {
        let (scrollView, content) = try await show(contentHeight: 44)
        XCTAssertEqual(visibleViews(over: content, in: scrollView), [])
        if #available(iOS 26.0, *) {
            XCTAssertTrue([scrollView.topEdgeEffect, scrollView.leftEdgeEffect,
                           scrollView.bottomEdgeEffect, scrollView.rightEdgeEffect].allSatisfy(\.isHidden))
        }
    }

    /// A long reply in the composer: taller than its field.
    func testSafeAreaDoesNotPushLongTextDown() async throws {
        let (scrollView, _) = try await show(contentHeight: 400)
        XCTAssertEqual(scrollView.adjustedContentInset, .zero)
        XCTAssertEqual(scrollView.contentOffset, .zero)
    }

    func testVibrationEngineIsLetGoWithTheKeyboard() {
        let haptics = KeyHaptics()
        haptics.play(intensity: 0.5)
        XCTAssertFalse(haptics.isHoldingEngine, "Without Full Access a key never wakes the engine")

        haptics.isEnabled = true
        haptics.play(intensity: 0.5)
        XCTAssertTrue(haptics.isHoldingEngine)

        haptics.isEnabled = false
        XCTAssertFalse(haptics.isHoldingEngine)
        haptics.play(intensity: 0.5)
        XCTAssertFalse(haptics.isHoldingEngine, "A late key does not wake it again")
    }
}
