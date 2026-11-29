import Foundation

/// Every way generating a reply can fail, as a value the UI localizes.
///
/// Deliberately closed and deliberately coarse. The user needs to know what to
/// do next; they do not need an HTTP status, a JSON body or an upstream error
/// string, and showing them one would leak detail that has no business on a
/// keyboard above WhatsApp.
enum AIReplyError: Error, Equatable, Sendable {
    /// Nothing was copied, or the copied value held no text.
    case noSourceMessage
    /// Something was copied, but iOS refused the keyboard the paste: the
    /// user tapped "Don't Allow", or "Paste from Other Apps" is set to deny.
    case pasteDenied
    /// The copied message is longer than the limit the server publishes
    /// (400 characters unless an administrator changed it).
    case messageTooLong(limit: Int)
    /// The keyboard cannot read the clipboard without Full Access.
    case fullAccessRequired
    /// The account is not ready to make a request.
    case notConfigured
    /// Device is offline.
    case offline
    /// The request exceeded its time budget.
    case timedOut
    /// The user or the keyboard cancelled before a reply arrived.
    case cancelled
    /// The account session is missing, expired or rejected.
    case authenticationFailed
    /// Too many requests in a short time. Waiting a moment fixes it.
    case rateLimited
    /// Available replies are spent, including any permanent purchased balance.
    /// Waiting a moment does not fix it, unlike `rateLimited`.
    case quotaExhausted
    /// A monthly-limit refusal after checking any permanent purchased balance.
    /// It does not imply that unused purchased replies expire or reset.
    case monthlyQuotaExhausted
    /// The current terms were not accepted (or the consent was withdrawn):
    /// the app has to be opened to accept them. Said before any request.
    case consentRequired
    /// The service answered, but not with a usable reply.
    case emptyResponse
    /// Anything else: a 5xx, a malformed payload, an unreachable host.
    case serviceUnavailable
    /// Compose mode: Generate was tapped with nothing described yet.
    case noInstruction
    /// Compose mode: the description is longer than the server's limit.
    case instructionTooLong(limit: Int)
    /// Unlimited Pro already works on another device of this kind (phone or
    /// computer); it serves one device, and moving it takes support.
    case proDeviceLimit
    /// This device's place for unlimited Pro was released or revoked.
    case proDeviceRevoked
    /// The server could not confirm this installation for unlimited Pro.
    case proDeviceIdentity
    /// The account's unlimited Pro was bought for another platform (`ios`,
    /// `android`, `desktop`, `macos`): here it gives no replies, a pack or a
    /// plan bought for this device does.
    case proOtherPlatform(platforms: [String])

    /// Unlimited Pro does not work on this device: another device holds it,
    /// it was revoked here, or it was bought for another platform.
    var isProAccess: Bool {
        switch self {
        case .proDeviceLimit, .proDeviceRevoked, .proDeviceIdentity, .proOtherPlatform: return true
        default: return false
        }
    }

    /// Whether doing the same thing again can work, so the composer offers
    /// Retry. Not when the keyboard itself is in the way (no Full Access),
    /// when iOS refused the paste or nothing was copied, when the replies are
    /// spent, or when a text is too long: Retry would only bring the same
    /// sentence back.
    var offersRetry: Bool {
        switch self {
        case .noSourceMessage, .pasteDenied, .fullAccessRequired, .quotaExhausted, .monthlyQuotaExhausted,
             .messageTooLong, .noInstruction, .instructionTooLong,
             .proDeviceLimit, .proDeviceRevoked, .proDeviceIdentity, .proOtherPlatform:
            return false
        case .notConfigured, .offline, .timedOut, .cancelled, .authenticationFailed, .rateLimited,
             .consentRequired, .emptyResponse, .serviceUnavailable:
            return true
        }
    }
}
