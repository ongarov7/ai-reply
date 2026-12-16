import UIKit

extension UIScrollView {

    /// Shows the content exactly as it was laid out, up to every edge.
    ///
    /// iOS 27 blurs a scroll view wherever it reaches under a safe area (the
    /// "scroll edge effect"). That is meant for content passing under a bar;
    /// a keyboard has none, and on its persona row the blur only made the
    /// names unreadable. The safe area must not move anything here either:
    /// the keyboard places its own views.
    func ignoreSystemEdges() {
        contentInsetAdjustmentBehavior = .never
        guard #available(iOS 26.0, *) else { return }
        for effect in [topEdgeEffect, leftEdgeEffect, bottomEdgeEffect, rightEdgeEffect] {
            effect.isHidden = true
        }
    }
}
