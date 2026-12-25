import Foundation
import Observation
import StoreKit
import SwiftUI

/// A product as the App Store describes it: its name and its price, in the
/// storefront's currency and format.
struct StoreProduct: Equatable, Sendable {
    enum Kind: Equatable, Sendable { case consumable, subscription, nonRenewing, other }
    let id: String
    let displayName: String
    let displayPrice: String
    var kind: Kind = .consumable
    var billingPeriod: String? = nil
    var price: Decimal? = nil
    var currency: String? = nil
    // Preserve the exact storefront product used for the visible price. Test
    // catalogues can still use lightweight descriptors without StoreKit.
    var product: Product? = nil
}

/// A verified App Store transaction, ready to be sent to the server.
///
/// `finish` tells the App Store it was delivered. It is called only after
/// the server granted it (or refused it for good): an unfinished transaction
/// comes back at every launch, which is how a grant that did not reach the
/// server is never lost.
struct StoreTransaction: Sendable {
    struct Conversion: Sendable {
        let date: Date
        let accountToken: UUID
        let amount: Decimal
        let currency: String
        let isSubscription: Bool
    }

    let id: String
    let productID: String
    /// `VerificationResult.jwsRepresentation`, which the server verifies itself.
    let signedTransaction: String
    var conversion: Conversion? = nil
    let finish: @Sendable () async -> Void
}

/// How a purchase sheet ended.
enum StorePurchaseResult: Sendable {
    case purchased(StoreTransaction)
    /// Waiting for approval (Ask to Buy, a payment method to fix): the
    /// transaction arrives later through `transactionUpdates`.
    case pending
    case cancelled
    /// The App Store's own check of the transaction failed.
    case unverified
}

/// StoreKit behind a protocol, so the purchase flow is tested without the
/// App Store.
///
/// Тесттерде App Store-сыз жұмыс істеу үшін StoreKit хаттама артында.
protocol StoreKitClient: Sendable {
    /// Parental controls or a device policy can forbid purchases.
    var canMakePayments: Bool { get }
    func products(for ids: [String]) async throws -> [StoreProduct]
    @MainActor func purchase(product: StoreProduct, appAccountToken: UUID, action: PurchaseAction?) async throws -> StorePurchaseResult
    func unfinishedTransactions() async -> [StoreTransaction]
    func transactionUpdates() -> AsyncStream<StoreTransaction>
    func storefrontUpdates() -> AsyncStream<Void>
    func sync() async throws
    func currentEntitlements() async -> [StoreTransaction]
}

extension StoreKitClient {
    func storefrontUpdates() -> AsyncStream<Void> { AsyncStream { $0.finish() } }
}

enum StoreKitClientError: Error, Equatable {
    case productUnavailable
}

/// The real App Store, through StoreKit 2.
struct AppStoreClient: StoreKitClient {

    var canMakePayments: Bool { AppStore.canMakePayments }

    /// Expired subscriptions still belong in management, so inspect history
    /// rather than only the currently active entitlements.
    static func hasSubscriptionHistory() async -> Bool {
        for await verification in Transaction.all {
            if case .verified(let transaction) = verification,
               transaction.productType == .autoRenewable {
                return true
            }
        }
        return false
    }

    func products(for ids: [String]) async throws -> [StoreProduct] {
        try await Product.products(for: ids).map {
            StoreProduct(id: $0.id, displayName: $0.displayName, displayPrice: $0.displayPrice,
                         kind: Self.kind($0),
                         billingPeriod: Self.period($0), price: $0.price, currency: $0.priceFormatStyle.currencyCode, product: $0)
        }
    }

    private static func kind(_ product: Product) -> StoreProduct.Kind {
        switch product.type {
        case .autoRenewable: return .subscription
        case .consumable: return .consumable
        case .nonRenewable: return .nonRenewing
        default: return .other
        }
    }

    private static func period(_ product: Product) -> String? {
        guard let period = product.subscription?.subscriptionPeriod, period.value == 1 else { return nil }
        switch period.unit { case .month: return "month"; case .year: return "year"; default: return nil }
    }

    func sync() async throws { try await AppStore.sync() }

    func currentEntitlements() async -> [StoreTransaction] {
        var transactions: [StoreTransaction] = []
        for await verification in Transaction.currentEntitlements {
            if let transaction = Self.transaction(from: verification) { transactions.append(transaction) }
        }
        return transactions
    }

    @MainActor func purchase(product: StoreProduct, appAccountToken: UUID, action: PurchaseAction?) async throws -> StorePurchaseResult {
        guard let action, let item = product.product, item.id == product.id else {
            throw StoreKitClientError.productUnavailable
        }
        switch try await action(item, options: [.appAccountToken(appAccountToken)]) {
        case .success(let verification):
            return Self.transaction(from: verification).map(StorePurchaseResult.purchased) ?? .unverified
        case .pending:
            return .pending
        case .userCancelled:
            return .cancelled
        @unknown default:
            return .cancelled
        }
    }

    func unfinishedTransactions() async -> [StoreTransaction] {
        var transactions: [StoreTransaction] = []
        for await verification in Transaction.unfinished {
            if let transaction = Self.transaction(from: verification) { transactions.append(transaction) }
        }
        return transactions
    }

    func transactionUpdates() -> AsyncStream<StoreTransaction> {
        AsyncStream { continuation in
            let task = Task.detached(priority: .utility) {
                for await verification in Transaction.updates {
                    if let transaction = Self.transaction(from: verification) { continuation.yield(transaction) }
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    func storefrontUpdates() -> AsyncStream<Void> {
        AsyncStream { continuation in
            let task = Task.detached(priority: .utility) {
                for await _ in Storefront.updates { continuation.yield(()) }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    /// Only a transaction the App Store verified goes on to the server; an
    /// unverified one is never granted and left alone.
    private static func transaction(from verification: VerificationResult<StoreKit.Transaction>) -> StoreTransaction? {
        guard case .verified(let transaction) = verification else {
            ReplyLog.event("store: an unverified transaction was ignored")
            return nil
        }
        return StoreTransaction(
            id: String(transaction.id),
            productID: transaction.productID,
            signedTransaction: verification.jwsRepresentation,
            conversion: conversion(from: transaction),
            finish: { await transaction.finish() }
        )
    }

    private static func conversion(from transaction: StoreKit.Transaction) -> StoreTransaction.Conversion? {
        guard transaction.environment == .production || transaction.environment == .sandbox,
              transaction.reason == .purchase, transaction.ownershipType == .purchased,
              transaction.revocationDate == nil, let accountToken = transaction.appAccountToken,
              let amount = transaction.price, let currency = transaction.currency?.identifier else { return nil }
        return StoreTransaction.Conversion(date: transaction.purchaseDate, accountToken: accountToken,
                                           amount: amount, currency: currency,
                                           isSubscription: transaction.productType == .autoRenewable)
    }
}

/// Keeps one subscription-management presentation in flight through the
/// subsequent balance refresh, and lets the view offer help if StoreKit fails.
@MainActor
@Observable
final class SubscriptionManagement {
    enum PresentationError: Error {
        case unavailableScene
    }

    private(set) var isPresenting = false
    private(set) var hasNoSubscription = false
    var needsHelp = false

    func show(hasSubscription: () async -> Bool = { true },
              present: () async throws -> Void, refresh: () async -> Void) async {
        guard !isPresenting else { return }
        isPresenting = true
        needsHelp = false
        hasNoSubscription = false
        defer { isPresenting = false }

        if await hasSubscription() {
            do {
                try await present()
            } catch {
                needsHelp = true
            }
        } else {
            hasNoSubscription = true
            needsHelp = true
        }
        await refresh()
    }
}
