import AppTrackingTransparency
import FacebookCore
import Foundation
import OSLog

@MainActor
enum MetaAppEvents {
    private static let logger = Logger(subsystem: "kz.ai-reply.reply.keyboard.keyboard", category: "MetaAppEvents")
    private static var isRequestingTracking = false
    private static var hasActivated = false

    static func sceneDidBecomeActive() async {
        guard !isRequestingTracking else { return }

        if ATTrackingManager.trackingAuthorizationStatus == .notDetermined {
            isRequestingTracking = true
            await ATTrackingManager.requestTrackingAuthorization()
            isRequestingTracking = false
        }

        let status = ATTrackingManager.trackingAuthorizationStatus
        // Meta SDK 19 reads Advertiser Tracking Enabled directly from ATT on iOS 17+.
        logger.info("ATT status: \(status.rawValue, privacy: .public); Meta ATE: \(Settings.shared.isAdvertiserTrackingEnabled, privacy: .public)")
        if status == .authorized {
            activate()
        } else if hasActivated {
            Settings.shared.isAdvertiserIDCollectionEnabled = false
        }
    }

    static func logRegistration(method: String) {
        guard ATTrackingManager.trackingAuthorizationStatus == .authorized else { return }
        activate()
        AppEvents.shared.logEvent(.completedRegistration, parameters: [.registrationMethod: method])
        AppEvents.shared.flush()
    }

    static func logPurchase(amount: Decimal, currency: String, productID: String, isSubscription: Bool) {
        guard ATTrackingManager.trackingAuthorizationStatus == .authorized else { return }
        activate()
        let value = NSDecimalNumber(decimal: amount).doubleValue
        if isSubscription {
            AppEvents.shared.logEvent(.subscribe, valueToSum: value, parameters: [
                .contentID: productID,
                .currency: currency
            ])
            AppEvents.shared.flush()
        } else {
            AppEvents.shared.logPurchase(amount: value, currency: currency, parameters: [.contentID: productID])
        }
    }

    private static func activate() {
        if hasActivated {
            Settings.shared.isAdvertiserIDCollectionEnabled = true
            return
        }
        ApplicationDelegate.shared.initializeSDK()
        // The pinned SDK exposes these controls separately from automatic event logging.
        // Keep server-side switches from enabling contact matching or UI event collection.
        _FeatureManager.shared.disableFeature(.AAM)
        _FeatureManager.shared.disableFeature(.codelessEvents)
        _FeatureManager.shared.disableFeature(.suggestedEvents)
        Settings.shared.isAdvertiserIDCollectionEnabled = true
        AppEvents.shared.activateApp()
        hasActivated = true
    }
}
