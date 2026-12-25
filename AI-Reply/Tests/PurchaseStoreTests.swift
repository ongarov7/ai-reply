import XCTest
import StoreKit
import SwiftUI
@testable import AIReply

@MainActor
final class SubscriptionManagementTests: XCTestCase {
    func testNoSubscriptionHistorySkipsNativeManagementAndRefreshes() async {
        let management = SubscriptionManagement()
        var refreshed = false

        await management.show(hasSubscription: { false }, present: {
            XCTFail("an account without Apple subscription history must not open an empty native sheet")
        }, refresh: {
            XCTAssertTrue(management.isPresenting)
            refreshed = true
        })

        XCTAssertTrue(refreshed)
        XCTAssertTrue(management.hasNoSubscription)
        XCTAssertTrue(management.needsHelp)
        XCTAssertFalse(management.isPresenting)
    }

    func testHistoryFoundOnRetryClearsNoSubscriptionNotice() async {
        let management = SubscriptionManagement()
        await management.show(hasSubscription: { false }, present: {}, refresh: {})
        XCTAssertTrue(management.hasNoSubscription)

        var presented = false
        await management.show(hasSubscription: { true }, present: {
            XCTAssertFalse(management.hasNoSubscription)
            XCTAssertFalse(management.needsHelp)
            presented = true
        }, refresh: {})

        XCTAssertTrue(presented)
        XCTAssertFalse(management.hasNoSubscription)
        XCTAssertFalse(management.needsHelp)
    }

    func testPresentationErrorAfterNoHistoryUsesErrorNotice() async {
        let management = SubscriptionManagement()
        await management.show(hasSubscription: { false }, present: {}, refresh: {})

        await management.show(hasSubscription: { true }, present: {
            throw SubscriptionManagement.PresentationError.unavailableScene
        }, refresh: {})

        XCTAssertFalse(management.hasNoSubscription)
        XCTAssertTrue(management.needsHelp)
        XCTAssertFalse(management.isPresenting)
    }

    func testSuccessfulPresentationRefreshesBeforeClearingBusyState() async {
        let management = SubscriptionManagement()
        var calls: [String] = []

        await management.show(present: {
            XCTAssertTrue(management.isPresenting)
            calls.append("present")
        }, refresh: {
            XCTAssertTrue(management.isPresenting)
            calls.append("refresh")
        })

        XCTAssertEqual(calls, ["present", "refresh"])
        XCTAssertFalse(management.isPresenting)
        XCTAssertFalse(management.needsHelp)
    }

    func testPresentationFailureOffersHelpAndStillRefreshes() async {
        let management = SubscriptionManagement()
        var refreshed = false

        await management.show(present: {
            throw SubscriptionManagement.PresentationError.unavailableScene
        }, refresh: {
            XCTAssertTrue(management.isPresenting)
            refreshed = true
        })

        XCTAssertTrue(refreshed)
        XCTAssertTrue(management.needsHelp)
        XCTAssertFalse(management.isPresenting)
    }

    func testRepeatedTapDoesNotPresentOrRefreshWhilePresentationIsOpen() async {
        let management = SubscriptionManagement()
        let presented = expectation(description: "native management is open")
        var dismissal: CheckedContinuation<Void, Never>?
        var presentationCount = 0
        var refreshCount = 0
        let first = Task {
            await management.show(present: {
                presentationCount += 1
                await withCheckedContinuation { continuation in
                    dismissal = continuation
                    presented.fulfill()
                }
            }, refresh: { refreshCount += 1 })
        }
        await fulfillment(of: [presented], timeout: 1)

        await management.show(present: { presentationCount += 1 }, refresh: { refreshCount += 1 })
        XCTAssertEqual(presentationCount, 1)
        XCTAssertEqual(refreshCount, 0)
        XCTAssertTrue(management.isPresenting)

        dismissal?.resume()
        await first.value
        XCTAssertEqual(refreshCount, 1)
        XCTAssertFalse(management.isPresenting)
    }

    func testRepeatedTapWaitsUntilBalanceRefreshFinishes() async {
        let management = SubscriptionManagement()
        let refreshing = expectation(description: "balance refresh is running")
        var finishRefresh: CheckedContinuation<Void, Never>?
        var presentationCount = 0
        var refreshCount = 0
        let first = Task {
            await management.show(present: { presentationCount += 1 }, refresh: {
                refreshCount += 1
                await withCheckedContinuation { continuation in
                    finishRefresh = continuation
                    refreshing.fulfill()
                }
            })
        }
        await fulfillment(of: [refreshing], timeout: 1)

        await management.show(present: { presentationCount += 1 }, refresh: { refreshCount += 1 })
        XCTAssertTrue(management.isPresenting)
        XCTAssertEqual(presentationCount, 1)
        XCTAssertEqual(refreshCount, 1)

        finishRefresh?.resume()
        await first.value
        XCTAssertFalse(management.isPresenting)
    }

    func testRetryAfterFailureClearsHelpAndCanPresentAgain() async {
        let management = SubscriptionManagement()
        await management.show(present: {
            throw SubscriptionManagement.PresentationError.unavailableScene
        }, refresh: {})
        XCTAssertTrue(management.needsHelp)

        var retried = false
        await management.show(present: {
            XCTAssertFalse(management.needsHelp)
            retried = true
        }, refresh: {})

        XCTAssertTrue(retried)
        XCTAssertFalse(management.needsHelp)
        XCTAssertFalse(management.isPresenting)
    }
}

final class SubscriptionDisplayTests: XCTestCase {
    func testRetiredBaseSubscriptionsDoNotAppearEvenFromAnOlderCatalogue() {
        let products = ["base_monthly", "base_yearly"].map { code in
            let period = code == "base_monthly" ? "month" : "year"
            return PurchaseAPI.Product(code: code, kind: "subscription", units: 0, durationHours: 0,
                                       storeProductID: "kz.aireply.base.\(period == "month" ? "monthly" : "yearly")",
                                       name: "Base", planID: code, billingPeriod: period,
                                       entitlementKind: "monthly", monthlyLimit: 1000, creditsNeverExpire: true)
        }
        let apple = products.map {
            StoreProduct(id: $0.storeProductID, displayName: "Base", displayPrice: "990 ₸",
                         kind: .subscription, billingPeriod: $0.billingPeriod)
        }
        XCTAssertTrue(PurchaseOffer.match(server: products, store: apple).isEmpty)
        let legacyOffers = products.map {
            PurchaseOffer(code: $0.code, kind: .subscription, units: 0, durationHours: 0,
                          storeProductID: $0.storeProductID, name: "Base", displayPrice: "990 ₸",
                          planID: $0.planID, billingPeriod: $0.billingPeriod,
                          entitlementKind: "monthly", monthlyLimit: 1000)
        }
        XCTAssertTrue(SubscriptionPlanCatalogue(plans: [], offers: legacyOffers).options.isEmpty)
        XCTAssertTrue(IOSProductPolicy.isRetiredSubscription(code: "base_monthly", storeProductID: "legacy.base"))
        XCTAssertTrue(IOSProductPolicy.isRetiredSubscription(code: "legacy", storeProductID: "kz.aireply.base.yearly"))
    }

    func testRetiredPackIsHiddenAndThirtyReplyPackRemainsAvailable() throws {
        let products = try JSONDecoder().decode([PurchaseAPI.Product].self, from: Data("""
        [{"code":"pack500","kind":"pack","units":500,"store_product_id":"kz.aireply.pack500",
          "name":"500 ответов","credits_never_expire":true,"price":99000,"currency":"KZT"},
         {"code":"pack30","kind":"pack","units":30,"store_product_id":"kz.aireply.pack30",
          "name":"30 ответов","credits_never_expire":true,"price":30000,"currency":"KZT"}]
        """.utf8))
        let retired = StoreProduct(id: "kz.aireply.pack500", displayName: "500 ответов", displayPrice: "990 ₸",
                                 kind: .consumable, price: 990, currency: "KZT")
        let available = StoreProduct(id: "kz.aireply.pack30", displayName: "30 ответов", displayPrice: "300 ₸",
                                    kind: .consumable, price: 300, currency: "KZT")
        let offers = PurchaseOffer.match(server: products, store: [retired, available])
        XCTAssertEqual(offers.map(\.id), [available.id])
        let offer = try XCTUnwrap(offers.first)
        XCTAssertEqual(offer.kind, .pack)
        XCTAssertEqual(offer.units, 30)
        XCTAssertEqual(offer.displayPrice, "300 ₸")
        XCTAssertTrue(offer.creditsNeverExpire)
        XCTAssertNil(offer.billingPeriod)
        XCTAssertFalse(offer.hasPriceMismatch)
        XCTAssertTrue(SubscriptionPlanCatalogue(plans: plans, offers: [offer]).options.isEmpty)
        XCTAssertFalse(PurchaseOffer(code: "pack500", kind: .pack, units: 500, durationHours: 0,
                                     storeProductID: retired.id, name: "500 ответов",
                                     displayPrice: retired.displayPrice).isAvailableForNewPurchase)
    }

    private func plan(_ code: String, days: Int, kind: String, limit: Int = 0, free: Bool = false) -> AccountAPI.Plan {
        AccountAPI.Plan(id: code, code: code, name: ["en": code.hasPrefix("limited") ? "Limited" : "Pro"],
                        description: [:], price: 0, priceText: "", currency: "KZT",
                        dailyLimit: limit, monthlyLimit: 0, periodDays: days, isFree: free,
                        entitlementKind: kind)
    }

    private var plans: [AccountAPI.Plan] {
        [plan("free", days: 0, kind: "welcome", free: true),
         plan("limited_monthly", days: 30, kind: "daily", limit: 40),
         plan("limited_yearly", days: 365, kind: "daily", limit: 40),
         plan("pro_monthly", days: 30, kind: "unlimited"),
         plan("pro_yearly", days: 365, kind: "unlimited")]
    }

    private func offer(_ planID: String, period: String, unlimited: Bool = false) -> PurchaseOffer {
        PurchaseOffer(code: planID, kind: .subscription, units: 0, durationHours: 0,
                      storeProductID: "store.\(planID)", name: unlimited ? "Pro" : "Limited", displayPrice: "790 ₸",
                      planID: planID, billingPeriod: period,
                      entitlementKind: unlimited ? "unlimited" : "daily", dailyLimit: unlimited ? 0 : 40)
    }

    func testUnmappedPaidPlansDoNotAdvertiseAnUnfinishedPurchase() {
        let catalogue = SubscriptionPlanCatalogue(plans: plans, offers: [])
        XCTAssertEqual(catalogue.freePlan?.code, "free")
        XCTAssertTrue(catalogue.options.isEmpty)
        XCTAssertTrue(catalogue.periods.isEmpty)
        XCTAssertTrue(catalogue.visible(period: "month").isEmpty)
        XCTAssertTrue(catalogue.visible(period: "year").isEmpty)
    }

    func testMissingSelectedPeriodFallsBackToOnePeriod() {
        let yearly = plans.filter { $0.periodDays == 365 }
        let catalogue = SubscriptionPlanCatalogue(plans: yearly,
                                                   offers: [offer("limited_yearly", period: "year"),
                                                            offer("pro_yearly", period: "year", unlimited: true)])
        XCTAssertEqual(catalogue.visible(period: "month").map(\.planID), ["limited_yearly", "pro_yearly"])
        XCTAssertTrue(catalogue.visible(period: "month").allSatisfy { $0.billingPeriod == "year" })
    }

    func testOnlyMatchedStoreOffersAppearWithoutLegacyCheckoutFlag() throws {
        let offer = PurchaseOffer(code: "limited_monthly", kind: .subscription, units: 0, durationHours: 0,
                                  storeProductID: "limited.monthly", name: "Limited", displayPrice: "790 ₸",
                                  planID: "limited_monthly", billingPeriod: "month", entitlementKind: "daily", dailyLimit: 40)
        XCTAssertFalse(plans[1].purchasable, "the legacy checkout flag does not govern StoreKit")
        let catalogue = SubscriptionPlanCatalogue(plans: plans, offers: [offer])
        XCTAssertEqual(catalogue.options.count, 1)
        XCTAssertEqual(catalogue.periods, ["month"], "unmapped yearly plans must not create a dead-end period")
        let monthlyBundle = try XCTUnwrap(catalogue.visible(period: "month").first)
        XCTAssertEqual(monthlyBundle.id, offer.id)
        XCTAssertEqual(monthlyBundle.offer.displayPrice, "790 ₸")
    }

    func testUnmappedPlanWithUnknownAllowanceIsNotOffered() {
        let invalid = plan("unknown_monthly", days: 30, kind: "daily")
        let catalogue = SubscriptionPlanCatalogue(plans: [invalid], offers: [])
        XCTAssertTrue(catalogue.options.isEmpty)
    }

    func testStoreOnlySubscriptionsRemainAvailableWhilePlansAreLoading() {
        let offer = PurchaseOffer(code: "pro_yearly", kind: .subscription, units: 0, durationHours: 0,
                                  storeProductID: "pro.yearly", name: "Pro", displayPrice: "34 900 ₸",
                                  planID: "pro_yearly", billingPeriod: "year", entitlementKind: "unlimited")
        let catalogue = SubscriptionPlanCatalogue(plans: [], offers: [offer])
        XCTAssertEqual(catalogue.visible(period: "month").first?.offer, offer)
        XCTAssertEqual(catalogue.options.first?.allowance, .unlimited)
    }

    func testMonthlyBundleIsOfferedWithItsMonthlyAllowance() throws {
        let product = try JSONDecoder().decode(PurchaseAPI.Product.self, from: Data("""
        {"code":"limited_monthly","kind":"subscription","units":0,
         "store_product_id":"limited.monthly","plan_id":"limited_monthly","billing_period":"month",
         "entitlement_kind":"monthly","daily_limit":0,"monthly_limit":1000}
        """.utf8))
        let matched = PurchaseOffer.match(server: [product], store: [
            StoreProduct(id: "limited.monthly", displayName: "Limited", displayPrice: "990 ₸",
                         kind: .subscription, billingPeriod: "month")
        ])
        let option = try XCTUnwrap(SubscriptionPlanCatalogue(plans: plans, offers: matched).options.first)
        XCTAssertEqual(option.allowance, .monthly(1000))
        XCTAssertFalse(option.offer.creditsNeverExpire)
    }

    func testMonthlyBundleWithoutACountIsNotOffered() throws {
        let product = try JSONDecoder().decode(PurchaseAPI.Product.self, from: Data("""
        {"code":"limited_monthly","kind":"subscription","units":0,
         "store_product_id":"limited.monthly","plan_id":"limited_monthly","billing_period":"month",
         "entitlement_kind":"monthly","daily_limit":0,"monthly_limit":0}
        """.utf8))
        XCTAssertTrue(PurchaseOffer.match(server: [product], store: [
            StoreProduct(id: "limited.monthly", displayName: "Limited", displayPrice: "990 ₸",
                         kind: .subscription, billingPeriod: "month")
        ]).isEmpty)
    }

    func testMonthlyBundlePreservesPermanentCreditsAndStorePrice() throws {
        let product = try JSONDecoder().decode(PurchaseAPI.Product.self, from: Data("""
        {"code":"limited_monthly","kind":"subscription","units":0,
         "store_product_id":"limited.monthly","plan_id":"limited_monthly","billing_period":"month",
         "entitlement_kind":"monthly","daily_limit":0,"monthly_limit":1000,
         "credits_never_expire":true,"price":99000,"currency":"KZT"}
        """.utf8))
        let matched = PurchaseOffer.match(server: [product], store: [
            StoreProduct(id: "limited.monthly", displayName: "Limited", displayPrice: "990 ₸",
                         kind: .subscription, billingPeriod: "month", price: 990, currency: "KZT")
        ])
        let option = try XCTUnwrap(SubscriptionPlanCatalogue(plans: plans, offers: matched).options.first)
        XCTAssertEqual(option.allowance, .monthly(1000))
        XCTAssertTrue(option.offer.creditsNeverExpire)
        XCTAssertFalse(option.offer.hasPriceMismatch)
        XCTAssertEqual(option.offer.displayPrice, "990 ₸")
    }

    func testPermanentDailyGrantsKeepTheirDisclosureAfterStoreKitMatching() throws {
        let product = try JSONDecoder().decode(PurchaseAPI.Product.self, from: Data("""
        {"code":"limited_monthly","kind":"subscription","units":0,
         "store_product_id":"limited.monthly","plan_id":"limited_monthly","billing_period":"month",
         "entitlement_kind":"daily","daily_limit":40,"credits_never_expire":true}
        """.utf8))
        let matched = PurchaseOffer.match(server: [product], store: [
            StoreProduct(id: "limited.monthly", displayName: "Limited", displayPrice: "790 ₸",
                         kind: .subscription, billingPeriod: "month")
        ])
        let catalogue = SubscriptionPlanCatalogue(plans: plans, offers: matched)
        let option = try XCTUnwrap(catalogue.options.first)
        XCTAssertTrue(option.offer.creditsNeverExpire)
        XCTAssertEqual(option.allowance, .daily(40))
    }
}

/// Packs and the pass through StoreKit 2, with the App Store and the server
/// both imitated: what is offered, when a transaction is finished, and how
/// every outcome is told (contract §3.8).
///
/// Сатып алу: App Store мен сервер жалған, ағын толық тексеріледі.
@MainActor
final class PurchaseStoreTests: XCTestCase {

    // MARK: Fakes

    private final class FakeStoreKit: StoreKitClient, @unchecked Sendable {
        var canMakePayments = true
        var products: [StoreProduct] = []
        var result: Result<StorePurchaseResult, Error> = .success(.cancelled)
        var unfinished: [StoreTransaction] = []
        var entitlements: [StoreTransaction] = []
        var syncError: Error?
        var purchasedProducts: [StoreProduct] = []
        var suspendPurchase = false
        var resumePurchase: CheckedContinuation<Void, Never>?
        var suspendFirstProducts = false
        var resumeFirstProducts: CheckedContinuation<Void, Never>?
        var storefrontContinuation: AsyncStream<Void>.Continuation?
        private(set) var syncCount = 0
        private(set) var tokens: [UUID] = []
        private(set) var requestedProducts: [[String]] = []

        func products(for ids: [String]) async throws -> [StoreProduct] {
            requestedProducts.append(ids)
            let result = products.filter { ids.contains($0.id) }
            if suspendFirstProducts && requestedProducts.count == 1 {
                await withCheckedContinuation { resumeFirstProducts = $0 }
            }
            return result
        }

        @MainActor func purchase(product: StoreProduct, appAccountToken: UUID, action: PurchaseAction?) async throws -> StorePurchaseResult {
            purchasedProducts.append(product)
            if suspendPurchase { await withCheckedContinuation { resumePurchase = $0 } }
            tokens.append(appAccountToken)
            return try result.get()
        }

        func sync() async throws {
            syncCount += 1
            if let syncError { throw syncError }
        }
        func currentEntitlements() async -> [StoreTransaction] { entitlements }
        func unfinishedTransactions() async -> [StoreTransaction] { unfinished }

        func transactionUpdates() -> AsyncStream<StoreTransaction> { AsyncStream { $0.finish() } }
        func storefrontUpdates() -> AsyncStream<Void> {
            AsyncStream { storefrontContinuation = $0 }
        }
    }

    private final class FakeBackend: PurchaseBackend, @unchecked Sendable {
        var catalogueResult: Result<PurchaseAPI.Catalogue, APIError>
        var verdicts: [Result<PurchaseAPI.Verdict, APIError>] = []
        /// While true, every submit waits before it answers.
        var holdsAnswers = false
        var suspendFirstCatalogue = false
        var resumeFirstCatalogue: CheckedContinuation<Void, Never>?
        private(set) var submitted: [String] = []
        private(set) var catalogueCalls = 0

        init(catalogue: Result<PurchaseAPI.Catalogue, APIError>) {
            catalogueResult = catalogue
        }

        func catalogue() async throws -> PurchaseAPI.Catalogue {
            catalogueCalls += 1
            let result = catalogueResult
            if suspendFirstCatalogue && catalogueCalls == 1 {
                await withCheckedContinuation { resumeFirstCatalogue = $0 }
            }
            return try result.get()
        }

        func submit(signedTransaction: String) async throws -> PurchaseAPI.Verdict {
            submitted.append(signedTransaction)
            let answer = verdicts.isEmpty ? .success(PurchaseAPI.Verdict(status: "granted", usage: nil)) : verdicts.removeFirst()
            while holdsAnswers { try await Task.sleep(for: .milliseconds(5)) }
            return try answer.get()
        }
    }

    /// Which transactions were finished, in order.
    private final class FinishLog: @unchecked Sendable {
        private(set) var finished: [String] = []
        func finish(_ id: String) { finished.append(id) }
    }

    private let token = "0b7c9a52-4f5e-4d0a-9c1e-1d2f3a4b5c6d"

    private var serverProducts: [PurchaseAPI.Product] {
        [
            PurchaseAPI.Product(code: "pack_50", kind: "pack", units: 50, durationHours: 0,
                                storeProductID: "pack.50", name: "50 ответов"),
            PurchaseAPI.Product(code: "pack_200", kind: "pack", units: 200, durationHours: 0,
                                storeProductID: "pack.200", name: "200 ответов"),
            PurchaseAPI.Product(code: "pass_24h", kind: "pass", units: 100, durationHours: 24,
                                storeProductID: "pass.24h", name: ""),
            PurchaseAPI.Product(code: "gift", kind: "gift", units: 10, durationHours: 0,
                                storeProductID: "gift.10", name: "Gift")
        ]
    }

    private func features(_ json: String) -> AccountAPI.Features? {
        try? JSONDecoder().decode(AccountAPI.Features.self, from: Data(json.utf8))
    }

    private func transaction(_ id: String, log: FinishLog, productID: String = "pack.50",
                             conversion: StoreTransaction.Conversion? = nil) -> StoreTransaction {
        StoreTransaction(id: id, productID: productID, signedTransaction: "jws-\(id)",
                         conversion: conversion, finish: { log.finish(id) })
    }

    private func makeStore(storeKit: FakeStoreKit = FakeStoreKit(),
                           backend: FakeBackend? = nil,
                           iap: String = #"{"iap_ios": true}"#,
                           preferences: UserDefaults = .standard,
                           canReportPurchases: @escaping @MainActor () -> Bool = { true },
                           reportPurchase: @escaping @MainActor (StoreTransaction, StoreTransaction.Conversion) -> Void = { _, _ in })
        -> (PurchaseStore, FakeStoreKit, FakeBackend) {
        let backend = backend ?? FakeBackend(catalogue: .success(PurchaseAPI.Catalogue(products: serverProducts,
                                                                                         accountToken: token)))
        storeKit.products = [
            StoreProduct(id: "pack.50", displayName: "Pack 50", displayPrice: "990 ₸"),
            StoreProduct(id: "pass.24h", displayName: "Pass 24 h", displayPrice: "590 ₸"),
            StoreProduct(id: "gift.10", displayName: "Gift", displayPrice: "1 ₸"),
            StoreProduct(id: "unknown", displayName: "Unknown", displayPrice: "5 ₸")
        ]
        let store = PurchaseStore(storeKit: storeKit, backend: backend, preferences: preferences,
                                  canReportPurchases: canReportPurchases, reportPurchase: reportPurchase)
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(iap))
        return (store, storeKit, backend)
    }

    // MARK: Catalogue

    func testNativeSalesUseBuildPolicyAndStillRequireBackendAvailability() async {
        let apple = FakeStoreKit()
        let backend = FakeBackend(catalogue: .success(PurchaseAPI.Catalogue(products: serverProducts, accountToken: token)))
        let store = PurchaseStore(storeKit: apple, backend: backend)
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": true}"#))
        XCTAssertTrue(IOSProductPolicy.allowsNewPurchases)
        XCTAssertTrue(store.isEnabled)
        XCTAssertTrue(store.canMakePayments)
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": false}"#))
        XCTAssertFalse(store.isEnabled)
        await store.loadCatalogue()
        let offer = PurchaseOffer(code: "pack30", kind: .pack, units: 30, durationHours: 0,
                                  storeProductID: "kz.aireply.pack30", name: "30 replies", displayPrice: "100 ₸")
        await store.purchase(offer)
        XCTAssertTrue(store.offers.isEmpty)
        XCTAssertTrue(apple.requestedProducts.isEmpty)
        XCTAssertTrue(apple.tokens.isEmpty, "a forged offer cannot call StoreKit purchase")
        XCTAssertEqual(backend.catalogueCalls, 0)
        XCTAssertTrue(backend.submitted.isEmpty)
        XCTAssertEqual(store.status, .idle)
    }

    func testProductWithoutSalesStillConfirmsGenuineUnfinishedTransactions() async {
        let apple = FakeStoreKit()
        let log = FinishLog()
        apple.unfinished = [transaction("previous-purchase", log: log)]
        let backend = FakeBackend(catalogue: .failure(.purchasesUnavailable))
        let store = PurchaseStore(storeKit: apple, backend: backend, allowsNewPurchases: false)
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": true}"#))
        await store.processUnfinished()
        XCTAssertFalse(store.isEnabled)
        XCTAssertEqual(backend.submitted, ["jws-previous-purchase"])
        XCTAssertEqual(log.finished, ["previous-purchase"])
        XCTAssertEqual(backend.catalogueCalls, 0)
        XCTAssertTrue(apple.tokens.isEmpty)
    }

    func testSignOutInvalidatesLoadedOffersBeforeAnotherPurchaseCanStart() async throws {
        let (store, apple, backend) = makeStore()
        await store.loadCatalogue()
        let oldOffer = try XCTUnwrap(store.offers.first)
        store.accountDidChange(isSignedIn: false, userID: nil, features: features(#"{"iap_ios": true}"#))
        await store.purchase(oldOffer)
        XCTAssertFalse(store.isEnabled)
        XCTAssertTrue(store.offers.isEmpty)
        XCTAssertTrue(apple.tokens.isEmpty, "the cached signed-in screen cannot start a purchase after logout begins")
        XCTAssertTrue(backend.submitted.isEmpty)
    }

    func testTransactionArrivingDuringLogoutWaitsForTheAccountToReturn() async throws {
        let (store, _, backend) = makeStore()
        let log = FinishLog()
        store.accountDidChange(isSignedIn: false, userID: nil, features: features(#"{"iap_ios": true}"#))
        await store.received(transaction("logout-waiting", log: log))
        XCTAssertTrue(backend.submitted.isEmpty)
        XCTAssertTrue(log.finished.isEmpty)
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": true}"#))
        for _ in 0..<100 where log.finished.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        XCTAssertEqual(backend.submitted, ["jws-logout-waiting"])
        XCTAssertEqual(log.finished, ["logout-waiting"])
    }

    func testServerGrantForABeforeLogoutFinishesWithoutUpdatingLoggedOutUI() async throws {
        let (store, _, backend) = makeStore()
        let log = FinishLog()
        var grants = 0
        store.onGrant = { _ in grants += 1 }
        backend.holdsAnswers = true
        let delivery = Task { await store.received(transaction("logout-granted", log: log)) }
        for _ in 0..<100 where backend.submitted.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        XCTAssertEqual(backend.submitted, ["jws-logout-granted"])
        store.accountDidChange(isSignedIn: false, userID: nil, features: features(#"{"iap_ios": true}"#))
        backend.holdsAnswers = false
        await delivery.value
        XCTAssertEqual(log.finished, ["logout-granted"], "the server already credited A before StoreKit finish")
        XCTAssertEqual(grants, 0, "the old grant must not populate a logged-out or different account UI")
    }

    func testNothingIsShownOrAskedWhilePurchasesAreOff() async {
        let (closed, _, backend) = makeStore(iap: #"{"iap_ios": false}"#)
        XCTAssertFalse(closed.isEnabled)
        await closed.loadCatalogue()
        XCTAssertEqual(backend.catalogueCalls, 0)
        XCTAssertTrue(closed.offers.isEmpty)

        let (older, _, olderBackend) = makeStore(iap: "{}")
        XCTAssertFalse(older.isEnabled, "a server without purchases")
        await older.loadCatalogue()
        XCTAssertEqual(olderBackend.catalogueCalls, 0)

        let (signedOut, _, _) = makeStore()
        signedOut.accountDidChange(isSignedIn: false, userID: nil, features: features(#"{"iap_ios": true}"#))
        XCTAssertFalse(signedOut.isEnabled)
    }

    /// Only what both the server and the App Store know, in the server's
    /// order, at the App Store's price.
    func testOnlyProductsBothSidesKnowAreOffered() async {
        let (store, storeKit, _) = makeStore()
        await store.loadCatalogue()
        XCTAssertEqual(storeKit.requestedProducts, [["pack.50", "pack.200", "pass.24h", "gift.10"]])
        XCTAssertEqual(store.offers.map(\.storeProductID), ["pack.50", "pass.24h"])
        XCTAssertEqual(store.offers.map(\.displayPrice), ["990 ₸", "590 ₸"])
        XCTAssertEqual(store.offers.first?.name, "50 ответов", "the server's name")
        XCTAssertEqual(store.offers.last?.name, "Pass 24 h", "the App Store's when the server has none")
        XCTAssertEqual(store.offers.last?.kind, .pass)
        XCTAssertEqual(store.offers.last?.durationHours, 24)
        XCTAssertEqual(store.catalogueState, .loaded)
    }

    func testClosedSalesOrABadTokenOfferNothing() async {
        let closed = FakeBackend(catalogue: .failure(.purchasesUnavailable))
        let (store, _, _) = makeStore(backend: closed)
        await store.loadCatalogue()
        XCTAssertEqual(store.catalogueState, .unavailable)
        XCTAssertTrue(store.offers.isEmpty)

        let badToken = FakeBackend(catalogue: .success(PurchaseAPI.Catalogue(products: serverProducts,
                                                                              accountToken: "not-a-uuid")))
        let (other, _, _) = makeStore(backend: badToken)
        await other.loadCatalogue()
        XCTAssertEqual(other.catalogueState, .unavailable)

        let offline = FakeBackend(catalogue: .failure(.offline))
        let (third, _, _) = makeStore(backend: offline)
        await third.loadCatalogue()
        XCTAssertEqual(third.catalogueState, .failed)
    }

    func testMissingAppStoreProductsCanBeRetriedWithoutRelaunch() async {
        let (store, apple, backend) = makeStore()
        let availableProducts = apple.products
        apple.products = []
        await store.loadCatalogue()
        XCTAssertTrue(store.offers.isEmpty)
        XCTAssertEqual(store.catalogueState, .unavailable)

        apple.products = availableProducts
        await store.loadCatalogue()
        XCTAssertEqual(store.catalogueState, .loaded)
        XCTAssertEqual(store.offers.map(\.storeProductID), ["pack.50", "pass.24h"])
        XCTAssertEqual(backend.catalogueCalls, 2)
    }

    func testReopeningSalesIgnoresACatalogueFromBeforeTheyClosed() async throws {
        let (store, apple, backend) = makeStore()
        backend.suspendFirstCatalogue = true
        let oldLoad = Task { await store.loadCatalogue() }
        for _ in 0..<100 where backend.resumeFirstCatalogue == nil { await Task.yield() }
        XCTAssertNotNil(backend.resumeFirstCatalogue)
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": false}"#))
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": true}"#))
        let newToken = "8aa16755-f89c-4b09-b3d5-aa6c3b8becdf"
        backend.catalogueResult = .success(PurchaseAPI.Catalogue(products: [serverProducts[2]], accountToken: newToken))
        await store.loadCatalogue()
        backend.resumeFirstCatalogue?.resume()
        await oldLoad.value

        XCTAssertEqual(store.catalogueState, .loaded)
        XCTAssertEqual(store.offers.map(\.storeProductID), ["pass.24h"])
        await store.purchase(try XCTUnwrap(store.offers.first))
        XCTAssertEqual(apple.tokens, [try XCTUnwrap(UUID(uuidString: newToken))])
    }

    func testReturningToSameAccountIgnoresAnEarlierStoreKitResponse() async throws {
        let (store, apple, backend) = makeStore()
        apple.suspendFirstProducts = true
        let oldLoad = Task { await store.loadCatalogue() }
        for _ in 0..<100 where apple.resumeFirstProducts == nil { await Task.yield() }
        XCTAssertNotNil(apple.resumeFirstProducts)
        store.accountDidChange(isSignedIn: false, userID: nil, features: features(#"{"iap_ios": true}"#))
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": true}"#))
        backend.catalogueResult = .success(PurchaseAPI.Catalogue(products: [serverProducts[2]], accountToken: token))
        await store.loadCatalogue()
        apple.resumeFirstProducts?.resume()
        await oldLoad.value

        XCTAssertEqual(store.catalogueState, .loaded)
        XCTAssertEqual(store.offers.map(\.storeProductID), ["pass.24h"])
    }

    func testClosingSalesInvalidatesTokenUntilCatalogueIsLoadedAgain() async throws {
        let (store, apple, _) = makeStore()
        await store.loadCatalogue()
        let oldOffer = try XCTUnwrap(store.offers.first)
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": false}"#))
        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": true}"#))
        await store.purchase(oldOffer)
        XCTAssertTrue(apple.tokens.isEmpty)
        XCTAssertEqual(store.status, .failed(.unavailable))
    }

    // MARK: Purchase

    /// The account's token goes to StoreKit; the transaction is finished
    /// only after the server granted it, and the new balance is handed on.
    func testAGrantFinishesTheTransactionAfterTheServerSaysSo() async throws {
        let log = FinishLog()
        let (store, storeKit, backend) = makeStore()
        var granted: [AccountAPI.Usage?] = []
        store.onGrant = { granted.append($0) }
        await store.loadCatalogue()
        let usage = AccountAPI.Usage(dailyLimit: 7, usedToday: 7, remainingToday: 0, monthlyLimit: 0, usedMonth: 7,
                                     resetsAt: "2026-10-21T19:00:00Z", timezone: "Asia/Almaty", credits: 50,
                                     remainingTotal: 50)
        backend.verdicts = [.success(PurchaseAPI.Verdict(status: "granted", usage: usage))]
        storeKit.result = .success(.purchased(transaction("t1", log: log)))

        await store.purchase(try XCTUnwrap(store.offers.first))

        XCTAssertEqual(storeKit.tokens, [try XCTUnwrap(UUID(uuidString: token))])
        XCTAssertEqual(backend.submitted, ["jws-t1"])
        XCTAssertEqual(log.finished, ["t1"])
        XCTAssertEqual(store.status, .granted)
        XCTAssertEqual(granted, [usage])
    }

    /// Paid, but the server did not answer: the transaction stays with the
    /// App Store and is sent again from the unfinished ones.
    func testAnUnconfirmedPurchaseStaysUnfinishedAndIsSentAgain() async throws {
        let log = FinishLog()
        let (store, storeKit, backend) = makeStore()
        await store.loadCatalogue()
        let paid = transaction("t2", log: log)
        backend.verdicts = [.failure(.offline)]
        storeKit.result = .success(.purchased(paid))

        await store.purchase(try XCTUnwrap(store.offers.first))
        XCTAssertEqual(store.status, .failed(.willRetry))
        XCTAssertTrue(log.finished.isEmpty)

        storeKit.unfinished = [paid]
        backend.verdicts = [.success(PurchaseAPI.Verdict(status: "already_granted", usage: nil))]
        await store.processUnfinished()
        XCTAssertEqual(backend.submitted, ["jws-t2", "jws-t2"])
        XCTAssertEqual(log.finished, ["t2"])
    }

    func testDirectConversionSurvivesClockSkewAndReportsOnceAcrossRetriesAndRelaunches() async throws {
        let suiteName = "PurchaseConversionTests.\(UUID())"
        let preferences = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { preferences.removePersistentDomain(forName: suiteName) }
        let log = FinishLog()
        let accountToken = try XCTUnwrap(UUID(uuidString: token))
        let actualAmount = try XCTUnwrap(Decimal(string: "9.99"))
        let conversion = StoreTransaction.Conversion(date: Date().addingTimeInterval(-60), accountToken: accountToken,
                                                      amount: actualAmount, currency: "USD", isSubscription: false)
        let paid = transaction("paid-pack", log: log, conversion: conversion)
        var reported: [String] = []
        let report: @MainActor (StoreTransaction, StoreTransaction.Conversion) -> Void = { transaction, conversion in
            XCTAssertEqual(conversion.amount, actualAmount)
            XCTAssertEqual(conversion.currency, "USD")
            XCTAssertFalse(conversion.isSubscription)
            XCTAssertTrue(log.finished.isEmpty)
            reported.append(transaction.id)
        }
        let (store, apple, backend) = makeStore(preferences: preferences, reportPurchase: report)
        await store.loadCatalogue()
        apple.result = .success(.purchased(paid))
        backend.verdicts = [.failure(.offline)]
        await store.purchase(try XCTUnwrap(store.offers.first))
        XCTAssertTrue(reported.isEmpty)
        XCTAssertTrue(log.finished.isEmpty)

        let (relaunched, relaunchedApple, _) = makeStore(backend: backend, preferences: preferences, reportPurchase: report)
        relaunchedApple.unfinished = [paid]
        backend.verdicts = [.success(PurchaseAPI.Verdict(status: "already_granted", usage: nil))]
        await relaunched.processUnfinished()
        await relaunched.received(paid)
        let (reopened, reopenedApple, _) = makeStore(backend: backend, preferences: preferences, reportPurchase: report)
        reopenedApple.entitlements = [paid]
        await reopened.restore()
        XCTAssertEqual(reported, ["paid-pack"])
    }

    func testSubscriptionApprovalReportsAfterRelaunchAndOldEntitlementsAreIgnored() async throws {
        let suiteName = "SubscriptionConversionTests.\(UUID())"
        let preferences = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { preferences.removePersistentDomain(forName: suiteName) }
        let accountToken = try XCTUnwrap(UUID(uuidString: token))
        let productID = "pro.month"
        let subscription = PurchaseAPI.Product(code: "pro_monthly", kind: "subscription", units: 0, durationHours: 0,
                                               storeProductID: productID, name: "Pro", planID: "pro",
                                               billingPeriod: "month", entitlementKind: "unlimited")
        let backend = FakeBackend(catalogue: .success(PurchaseAPI.Catalogue(products: [subscription], accountToken: token)))
        var reported: [String] = []
        let report: @MainActor (StoreTransaction, StoreTransaction.Conversion) -> Void = { transaction, conversion in
            XCTAssertTrue(conversion.isSubscription)
            reported.append(transaction.id)
        }
        let (store, apple, _) = makeStore(backend: backend, preferences: preferences, reportPurchase: report)
        apple.products = [StoreProduct(id: productID, displayName: "Pro", displayPrice: "990 ₸",
                                       kind: .subscription, billingPeriod: "month")]
        apple.result = .success(.pending)
        await store.loadCatalogue()
        await store.purchase(try XCTUnwrap(store.offers.first))
        XCTAssertEqual(store.status, .pending)
        XCTAssertTrue(reported.isEmpty)

        let (relaunched, relaunchedApple, _) = makeStore(backend: backend, preferences: preferences, reportPurchase: report)
        let log = FinishLog()
        let oldConversion = StoreTransaction.Conversion(date: Date().addingTimeInterval(-60), accountToken: accountToken,
                                                         amount: 990, currency: "KZT", isSubscription: true)
        relaunchedApple.entitlements = [transaction("old-subscription", log: log, productID: productID, conversion: oldConversion)]
        await relaunched.restore()
        XCTAssertTrue(reported.isEmpty)

        let newConversion = StoreTransaction.Conversion(date: Date().addingTimeInterval(60), accountToken: accountToken,
                                                         amount: 990, currency: "KZT", isSubscription: true)
        let approved = transaction("approved-subscription", log: log, productID: productID, conversion: newConversion)
        await relaunched.received(approved)
        await relaunched.received(approved)
        XCTAssertEqual(reported, ["approved-subscription"])
    }

    func testPurchaseObservedWithoutTrackingPermissionIsNeverReportedOnRetry() async throws {
        let suiteName = "PurchaseTrackingTests.\(UUID())"
        let preferences = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { preferences.removePersistentDomain(forName: suiteName) }
        var trackingAllowed = true
        let (store, apple, backend) = makeStore(preferences: preferences, canReportPurchases: { trackingAllowed },
                                                reportPurchase: { _, _ in XCTFail("purchase was observed without ATT permission") })
        await store.loadCatalogue()
        apple.result = .success(.pending)
        await store.purchase(try XCTUnwrap(store.offers.first))

        let accountToken = try XCTUnwrap(UUID(uuidString: token))
        let conversion = StoreTransaction.Conversion(date: Date().addingTimeInterval(60), accountToken: accountToken,
                                                      amount: 990, currency: "KZT", isSubscription: false)
        let log = FinishLog()
        let paid = transaction("paid-without-permission", log: log, conversion: conversion)
        trackingAllowed = false
        backend.verdicts = [.failure(.offline)]
        await store.received(paid)
        XCTAssertTrue(log.finished.isEmpty)

        trackingAllowed = true
        await store.received(paid)
        XCTAssertEqual(log.finished, [paid.id])
    }

    /// Finished only after a grant, or a refund the store made. A refusal
    /// that only a misconfigured server gives (another bundle, a product
    /// type it does not sell) stays, to be sent again once it is fixed.
    func testOnlyARevokedRefusalIsFinished() async {
        let cases: [(APIError, PurchaseStore.Failure, Bool)] = [
            (.purchaseInvalid(reason: "revoked"), .notConfirmed, true),
            (.purchaseInvalid(reason: "product_type"), .notConfirmed, false),
            (.purchaseInvalid(reason: "bundle_mismatch"), .notConfirmed, false),
            (.purchaseInvalid(reason: "signature"), .notConfirmed, false),
            (.purchaseInvalid(reason: nil), .notConfirmed, false),
            (.purchaseBelongsToAnotherAccount, .anotherAccount, false),
            (.purchasesUnavailable, .willRetry, false),
            (.storeUnavailable, .willRetry, false),
            (.server, .willRetry, false),
            (.rateLimited(retryAfter: 5), .willRetry, false)
        ]
        for (error, failure, finishes) in cases {
            let log = FinishLog()
            let (store, _, backend) = makeStore()
            backend.verdicts = [.failure(error)]
            let delivery = await store.deliver(transaction("t", log: log))
            XCTAssertEqual(delivery, .failed(failure), "\(error)")
            XCTAssertEqual(log.finished.isEmpty, !finishes, "\(error)")
        }
    }

    func testSubscribeAndBuyUseTheDisplayedProductsWithoutRefetching() async throws {
        let (store, apple, backend) = makeStore()
        let monthly = PurchaseAPI.Product(code: "pro_monthly", kind: "subscription", units: 0, durationHours: 0,
                                          storeProductID: "pro.month", name: "Pro", planID: "pro",
                                          billingPeriod: "month", entitlementKind: "unlimited")
        backend.catalogueResult = .success(.init(products: [monthly, serverProducts[0]], accountToken: token))
        let displayed = [StoreProduct(id: "pro.month", displayName: "Pro", displayPrice: "$9.99",
                                      kind: .subscription, billingPeriod: "month"), apple.products[0]]
        apple.products = displayed
        await store.loadCatalogue()
        apple.products = []
        XCTAssertEqual(store.offers.map(\.kind), [.subscription, .pack])
        for offer in store.offers { await store.purchase(offer) }
        XCTAssertEqual(apple.purchasedProducts, displayed)
        XCTAssertEqual(apple.requestedProducts.count, 1)
        XCTAssertEqual(apple.tokens.map(\.uuidString), Array(repeating: token.uppercased(), count: 2))
    }

    func testPaymentRestrictionCanBeLiftedWithoutRestarting() async throws {
        let (store, apple, _) = makeStore()
        await store.loadCatalogue()
        let offer = try XCTUnwrap(store.offers.first)
        apple.canMakePayments = false
        await store.purchase(offer)
        XCTAssertEqual(store.status, .failed(.unavailable))
        XCTAssertTrue(apple.tokens.isEmpty)
        apple.canMakePayments = true
        await store.purchase(offer)
        XCTAssertEqual(apple.purchasedProducts.map(\.id), [offer.id])
        XCTAssertEqual(store.status, .cancelled)
    }

    func testAnotherTapWhileTheSheetIsOpenDoesNotStartASecondPurchase() async throws {
        let (store, apple, _) = makeStore()
        await store.loadCatalogue()
        let first = try XCTUnwrap(store.offers.first)
        let other = try XCTUnwrap(store.offers.last)
        apple.suspendPurchase = true
        let task = Task { await store.purchase(first) }
        for _ in 0..<100 where apple.resumePurchase == nil { try await Task.sleep(for: .milliseconds(5)) }
        let resume = try XCTUnwrap(apple.resumePurchase)
        apple.suspendPurchase = false
        await store.purchase(other)
        XCTAssertEqual(store.status, .purchasing(productID: first.id))
        XCTAssertEqual(apple.purchasedProducts.map(\.id), [first.id])
        resume.resume()
        await task.value
        await store.purchase(other)
        XCTAssertEqual(apple.purchasedProducts.map(\.id), [first.id, other.id])
    }

    func testEveryOtherOutcomeIsSaidAsItIs() async throws {
        let (store, storeKit, backend) = makeStore()
        await store.loadCatalogue()
        let offer = try XCTUnwrap(store.offers.first)

        storeKit.result = .success(.pending)
        await store.purchase(offer)
        XCTAssertEqual(store.status, .pending)

        storeKit.result = .success(.cancelled)
        await store.purchase(offer)
        XCTAssertEqual(store.status, .cancelled)

        storeKit.result = .success(.unverified)
        await store.purchase(offer)
        XCTAssertEqual(store.status, .failed(.store))

        storeKit.result = .failure(StoreKitClientError.productUnavailable)
        await store.purchase(offer)
        XCTAssertEqual(store.status, .failed(.store))
        XCTAssertTrue(backend.submitted.isEmpty, "nothing reached the server")

        store.dismissStatus()
        XCTAssertEqual(store.status, .idle)
    }

    /// Ask to Buy: the purchase waits; the approval arrives as an update and
    /// the screen says the replies are there.
    func testAnApprovalArrivesLater() async throws {
        let log = FinishLog()
        let (store, storeKit, _) = makeStore()
        await store.loadCatalogue()
        storeKit.result = .success(.pending)
        await store.purchase(try XCTUnwrap(store.offers.first))
        XCTAssertEqual(store.status, .pending)

        await store.received(transaction("t3", log: log))
        XCTAssertEqual(store.status, .granted)
        XCTAssertEqual(log.finished, ["t3"])
    }

    func testUnrelatedGrantDoesNotConfirmAPendingPurchase() async throws {
        let log = FinishLog()
        let (store, apple, _) = makeStore()
        await store.loadCatalogue()
        apple.result = .success(.pending)
        await store.purchase(try XCTUnwrap(store.offers.first))
        let unrelated = StoreTransaction(id: "older", productID: "another-product", signedTransaction: "older-jws",
                                         finish: { log.finish("older") })
        await store.received(unrelated)
        XCTAssertEqual(store.status, .pending)
        await store.received(transaction("approved", log: log))
        XCTAssertEqual(store.status, .granted)
        XCTAssertEqual(log.finished, ["older", "approved"])
    }

    func testNoTokenNoPurchase() async {
        let (store, storeKit, _) = makeStore()
        let offer = PurchaseOffer(code: "pack_50", kind: .pack, units: 50, durationHours: 0,
                                  storeProductID: "pack.50", name: "50", displayPrice: "990 ₸")
        await store.purchase(offer)
        XCTAssertEqual(store.status, .failed(.unavailable), "the catalogue was never loaded")
        XCTAssertTrue(storeKit.tokens.isEmpty)
    }

    /// Another account signed in: the last one's token and products go.
    func testAnotherAccountStartsClean() async {
        let (store, _, _) = makeStore()
        await store.loadCatalogue()
        XCTAssertFalse(store.offers.isEmpty)
        store.accountDidChange(isSignedIn: true, userID: "u2", features: features(#"{"iap_ios": true}"#))
        XCTAssertTrue(store.offers.isEmpty)
        XCTAssertEqual(store.catalogueState, .idle)
    }

    /// A refused transaction is not sent again on every return to the app;
    /// the next launch sends it again.
    func testARefusalIsSentAgainAtTheNextLaunch() async {
        let log = FinishLog()
        let paid = transaction("t6", log: log)
        let (store, storeKit, backend) = makeStore()
        storeKit.unfinished = [paid]
        backend.verdicts = [.failure(.purchaseInvalid(reason: "bundle_mismatch"))]

        await store.processUnfinished()
        await store.processUnfinished()
        XCTAssertEqual(backend.submitted, ["jws-t6"])

        let (relaunched, relaunchedStoreKit, relaunchedBackend) = makeStore()
        relaunchedStoreKit.unfinished = [paid]
        await relaunched.processUnfinished()
        XCTAssertEqual(relaunchedBackend.submitted, ["jws-t6"])
        XCTAssertEqual(log.finished, ["t6"], "granted once the server is fixed")
    }

    // MARK: The same transaction twice at once

    /// Back from the App Store sheet, the app sends what is unfinished - the
    /// sheet's own transaction among them - while the sheet sends it too.
    /// One request; when it fails, the sheet says so and can be closed.
    func testTheSheetSharesARequestAlreadyRunning() async throws {
        let log = FinishLog()
        let (store, storeKit, backend) = makeStore()
        await store.loadCatalogue()
        let offer = try XCTUnwrap(store.offers.first)
        let paid = transaction("t7", log: log)
        storeKit.unfinished = [paid]
        storeKit.result = .success(.purchased(paid))
        backend.verdicts = [.failure(.offline)]
        backend.holdsAnswers = true

        let returning = Task { await store.processUnfinished() }
        for _ in 0..<200 where backend.submitted.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        let buying = Task { await store.purchase(offer) }
        for _ in 0..<200 where store.status != .verifying(productID: "pack.50") {
            try await Task.sleep(for: .milliseconds(5))
        }
        XCTAssertEqual(store.status, .verifying(productID: "pack.50"))

        backend.holdsAnswers = false
        await returning.value
        await buying.value

        XCTAssertEqual(backend.submitted, ["jws-t7"], "one request for both")
        XCTAssertEqual(store.status, .failed(.willRetry))
        XCTAssertTrue(log.finished.isEmpty)
        store.dismissStatus()
        XCTAssertEqual(store.status, .idle)
    }

    func testASharedGrantIsToldOnce() async throws {
        let log = FinishLog()
        let (store, storeKit, backend) = makeStore()
        var grants = 0
        store.onGrant = { _ in grants += 1 }
        await store.loadCatalogue()
        let offer = try XCTUnwrap(store.offers.first)
        let paid = transaction("t8", log: log)
        storeKit.unfinished = [paid]
        storeKit.result = .success(.purchased(paid))
        backend.holdsAnswers = true

        let returning = Task { await store.processUnfinished() }
        for _ in 0..<200 where backend.submitted.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        let buying = Task { await store.purchase(offer) }
        for _ in 0..<200 where store.status != .verifying(productID: "pack.50") {
            try await Task.sleep(for: .milliseconds(5))
        }

        backend.holdsAnswers = false
        await buying.value
        await returning.value

        XCTAssertEqual(backend.submitted, ["jws-t8"])
        XCTAssertEqual(store.status, .granted)
        XCTAssertEqual(log.finished, ["t8"])
        XCTAssertEqual(grants, 1)
    }

    // MARK: Transactions outside the sheet

    /// A transaction that arrives before the account is known waits, and is
    /// sent once a signed-in account on a server with purchases is there -
    /// even when sales have closed since it was bought.
    func testTransactionsWaitForTheAccount() async throws {
        let log = FinishLog()
        let storeKit = FakeStoreKit()
        let backend = FakeBackend(catalogue: .failure(.purchasesUnavailable))
        let store = PurchaseStore(storeKit: storeKit, backend: backend)

        await store.received(transaction("t4", log: log))
        XCTAssertTrue(backend.submitted.isEmpty)

        store.accountDidChange(isSignedIn: true, userID: "u1", features: features("{}"))
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertTrue(backend.submitted.isEmpty, "a server without purchases is never asked")

        store.accountDidChange(isSignedIn: true, userID: "u1", features: features(#"{"iap_ios": false}"#))
        for _ in 0..<100 where log.finished.isEmpty {
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertEqual(backend.submitted, ["jws-t4"])
        XCTAssertEqual(log.finished, ["t4"])
    }

    func testRestoreConfirmsSignedSubscriptionsAndDeduplicatesUnfinished() async {
        let log = FinishLog()
        let (store, apple, backend) = makeStore()
        let subscription = transaction("restored", log: log)
        apple.entitlements = [subscription]
        apple.unfinished = [subscription]
        backend.verdicts = [.success(PurchaseAPI.Verdict(status: "already_granted", usage: nil))]
        await store.restore()
        XCTAssertEqual(apple.syncCount, 1)
        XCTAssertEqual(backend.submitted, ["jws-restored"])
        XCTAssertEqual(log.finished, ["restored"])
        XCTAssertEqual(store.status, .restored)
    }

    func testRestoreDoesNotReportSuccessBeforeTheServerConfirms() async {
        let log = FinishLog()
        let (store, apple, backend) = makeStore()
        apple.entitlements = [transaction("restore-pending", log: log)]
        backend.verdicts = [.failure(.offline)]
        await store.restore()
        XCTAssertEqual(store.status, .failed(.willRetry))
        XCTAssertTrue(log.finished.isEmpty)
    }

    func testRestoreWithoutTransactionsRefreshesAccountWithoutGrantingCredits() async {
        let (store, apple, backend) = makeStore()
        var refreshes = 0
        store.onGrant = { _ in refreshes += 1 }
        await store.restore()
        XCTAssertEqual(apple.syncCount, 1)
        XCTAssertTrue(backend.submitted.isEmpty)
        XCTAssertEqual(refreshes, 1)
        XCTAssertEqual(store.status, .nothingToRestore)
    }

    func testSubscriptionsRequireMatchingStoreTypeAndPeriod() {
        let product = PurchaseAPI.Product(code: "pro_monthly", kind: "subscription", units: 0, durationHours: 0,
                                          storeProductID: "pro.month", name: "Pro", planID: "pro",
                                          billingPeriod: "month", entitlementKind: "unlimited",
                                          price: 99000, currency: "KZT")
        let subscription = StoreProduct(id: "pro.month", displayName: "Pro", displayPrice: "990 ₸",
                                        kind: .subscription, billingPeriod: "month", price: 990, currency: "KZT")
        let offers = PurchaseOffer.match(server: [product], store: [subscription])
        XCTAssertEqual(offers.count, 1)
        XCTAssertEqual(offers.first?.displayPrice, "990 ₸")
        XCTAssertEqual(offers.first?.hasPriceMismatch, false)
        var wrong = subscription
        wrong.kind = .consumable
        XCTAssertTrue(PurchaseOffer.match(server: [product], store: [wrong]).isEmpty)
        wrong = subscription
        wrong.billingPeriod = "year"
        XCTAssertTrue(PurchaseOffer.match(server: [product], store: [wrong]).isEmpty)
    }

    func testThirtyReplyPackRequiresExactTengePriceAtCheckout() async throws {
        let product = PurchaseAPI.Product(code: "pack30", kind: "pack", units: 30, durationHours: 0,
                                          storeProductID: "kz.aireply.pack30", name: "30", price: 30_000, currency: "KZT")
        let catalogue = PurchaseAPI.Catalogue(products: [product], accountToken: token)
        for price in [130, 200, 299, 300] {
            let (store, apple, _) = makeStore(backend: FakeBackend(catalogue: .success(catalogue)))
            apple.products = [StoreProduct(id: product.storeProductID, displayName: "30", displayPrice: "\(price) ₸",
                                           price: Decimal(price), currency: "KZT")]
            await store.loadCatalogue()
            let offer = try XCTUnwrap(store.offers.first)
            XCTAssertEqual(offer.displayPrice, "\(price) ₸")
            XCTAssertEqual(offer.hasPriceMismatch, price != 300)
            await store.purchase(offer)
            XCTAssertEqual(apple.tokens.count, price == 300 ? 1 : 0)
        }
    }

    func testForeignStorefrontPriceKeepsItsCurrencyInsteadOfUsingKazakhstanCataloguePrice() throws {
        let product = PurchaseAPI.Product(code: "pack30", kind: "pack", units: 30, durationHours: 0,
                                          storeProductID: "kz.aireply.pack30", name: "30 ответов",
                                          price: 30_000, currency: "KZT", creditsNeverExpire: true)
        let apple = StoreProduct(id: "kz.aireply.pack30", displayName: "30 replies", displayPrice: "$0.99",
                                 kind: .consumable, price: Decimal(string: "0.99"), currency: "USD")
        let offer = try XCTUnwrap(PurchaseOffer.match(server: [product], store: [apple]).first)
        XCTAssertEqual(offer.displayPrice, "$0.99")
        XCTAssertFalse(offer.hasPriceMismatch, "different storefront currencies must not be compared as amounts")
    }

    func testStorefrontChangeReloadsPricesAndRejectsTheOldOffer() async throws {
        let (store, apple, _) = makeStore()
        await store.loadCatalogue()
        let oldOffer = try XCTUnwrap(store.offers.first)
        apple.products = [StoreProduct(id: "pack.50", displayName: "50 replies", displayPrice: "$1.99",
                                       price: Decimal(string: "1.99"), currency: "USD")]
        await store.storefrontDidChange()
        XCTAssertEqual(store.offers.map(\.displayPrice), ["$1.99"])
        await store.purchase(oldOffer)
        XCTAssertEqual(store.status, .failed(.unavailable))
        XCTAssertTrue(apple.tokens.isEmpty, "a tap from the old storefront cannot open checkout")
        await store.purchase(try XCTUnwrap(store.offers.first))
        XCTAssertEqual(apple.tokens.count, 1)
    }

    func testStorefrontUpdatesListenerRefreshesTheDisplayedCurrency() async throws {
        let (store, apple, backend) = makeStore()
        await store.loadCatalogue()
        store.start()
        store.start()
        apple.products = [StoreProduct(id: "pack.50", displayName: "50 replies", displayPrice: "$1.99")]
        apple.storefrontContinuation?.yield(())
        for _ in 0..<100 where store.offers.first?.displayPrice != "$1.99" {
            try await Task.sleep(for: .milliseconds(5))
        }
        XCTAssertEqual(store.offers.map(\.displayPrice), ["$1.99"])
        XCTAssertEqual(backend.catalogueCalls, 2, "start must install only one storefront listener")
        apple.storefrontContinuation?.finish()
    }

    func testStorefrontChangeInvalidatesAnInFlightOldPriceLoad() async throws {
        let (store, apple, _) = makeStore()
        apple.suspendFirstProducts = true
        let oldLoad = Task { await store.loadCatalogue() }
        for _ in 0..<100 where apple.resumeFirstProducts == nil { try await Task.sleep(for: .milliseconds(5)) }
        XCTAssertNotNil(apple.resumeFirstProducts)
        apple.products = [StoreProduct(id: "pack.50", displayName: "50 replies", displayPrice: "$1.99")]
        await store.storefrontDidChange()
        XCTAssertEqual(store.offers.map(\.displayPrice), ["$1.99"])
        apple.resumeFirstProducts?.resume()
        await oldLoad.value
        XCTAssertEqual(store.offers.map(\.displayPrice), ["$1.99"], "the previous storefront must not overwrite new prices")
    }

    func testFailedStorefrontReloadDoesNotKeepThePreviousCurrencyOnSale() async {
        let (store, _, backend) = makeStore()
        await store.loadCatalogue()
        backend.catalogueResult = .failure(.offline)
        await store.storefrontDidChange()
        XCTAssertTrue(store.offers.isEmpty)
        XCTAssertEqual(store.catalogueState, .failed)
    }

    func testRetiredBaseTransactionStillConfirmsAndFinishes() async {
        let (store, _, backend) = makeStore()
        let log = FinishLog()
        let legacy = StoreTransaction(id: "base-renewal", productID: "kz.aireply.base.monthly",
                                       signedTransaction: "jws-base-renewal", finish: { log.finish("base-renewal") })
        await store.received(legacy)
        XCTAssertEqual(backend.submitted, ["jws-base-renewal"])
        XCTAssertEqual(log.finished, ["base-renewal"])
    }

    func testPaidRetiredPackTransactionStillConfirmsAndFinishes() async {
        let (store, _, backend) = makeStore()
        let log = FinishLog()
        let legacy = StoreTransaction(id: "previous-pack", productID: "kz.aireply.pack500",
                                      signedTransaction: "jws-previous-pack", finish: { log.finish("previous-pack") })
        await store.received(legacy)
        XCTAssertEqual(backend.submitted, ["jws-previous-pack"])
        XCTAssertEqual(log.finished, ["previous-pack"])
    }

    func testUnapprovedPriceCannotOpenCheckout() async throws {
        let (store, apple, backend) = makeStore()
        await store.loadCatalogue()
        var offer = try XCTUnwrap(store.offers.first)
        offer.hasPriceMismatch = true
        await store.purchase(offer)
        XCTAssertEqual(store.status, .failed(.unavailable))
        XCTAssertTrue(apple.tokens.isEmpty)
        XCTAssertTrue(backend.submitted.isEmpty)
    }

    func testRestoreRemainsAvailableAfterSalesClose() async {
        let (store, apple, _) = makeStore(iap: #"{"iap_ios": false}"#)
        XCTAssertTrue(store.canRestore)
        await store.restore()
        XCTAssertEqual(apple.syncCount, 1)
        XCTAssertEqual(store.status, .nothingToRestore)
    }

    func testRecommendationDismissalIsPerAccountAndThreshold() async throws {
        let preferences = try XCTUnwrap(UserDefaults(suiteName: "RecommendationTests.\(UUID())"))
        let recommendation = PurchaseAPI.Recommendation(id: "base_after_pack_4", purchaseCount: 4, spentMinor: 40000,
                                                       currency: "KZT", basePriceMinor: 79000, baseStoreProductID: "base.month")
        let catalogue = PurchaseAPI.Catalogue(products: serverProducts, accountToken: token, recommendation: recommendation)
        let backend = FakeBackend(catalogue: .success(catalogue))
        let (store, _, _) = makeStore(backend: backend, preferences: preferences)
        await store.loadCatalogue()
        XCTAssertEqual(store.recommendation, recommendation)
        store.dismissRecommendation()
        await store.loadCatalogue()
        XCTAssertNil(store.recommendation)
        let (relaunched, _, _) = makeStore(backend: backend, preferences: preferences)
        await relaunched.loadCatalogue()
        XCTAssertNil(relaunched.recommendation)
        relaunched.accountDidChange(isSignedIn: true, userID: "another-user", features: features(#"{"iap_ios": true}"#))
        await relaunched.loadCatalogue()
        XCTAssertEqual(relaunched.recommendation, recommendation)
    }

    func testRestoreDoesNotReuseAnotherAccountsInFlightGrant() async throws {
        let log = FinishLog()
        let (store, apple, backend) = makeStore()
        let paid = transaction("switched", log: log)
        backend.holdsAnswers = true
        backend.verdicts = [.success(PurchaseAPI.Verdict(status: "granted", usage: nil)),
                            .failure(.purchaseBelongsToAnotherAccount)]
        let firstAccount = Task { await store.deliver(paid) }
        for _ in 0..<200 where backend.submitted.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        store.accountDidChange(isSignedIn: true, userID: "another-user", features: features(#"{"iap_ios": true}"#))
        apple.entitlements = [paid]
        let restoring = Task { await store.restore() }
        for _ in 0..<200 where backend.submitted.count < 2 { try await Task.sleep(for: .milliseconds(5)) }
        XCTAssertEqual(backend.submitted.count, 2, "each account requires its own server verdict")
        backend.holdsAnswers = false
        _ = await firstAccount.value
        await restoring.value
        XCTAssertEqual(store.status, .failed(.anotherAccount))
        XCTAssertEqual(log.finished, ["switched"], "only the first account was granted")
    }

    func testMalformedOptionalRecommendationDoesNotHideLegacyProducts() throws {
        let catalogue = try JSONDecoder().decode(PurchaseAPI.Catalogue.self, from: Data("""
        {"products": [{"code": "pack", "kind": "pack", "units": 30, "store_product_id": "pack30"}],
         "account_token": "\(token)", "recommendation": {"purchase_count": "four"}}
        """.utf8))
        XCTAssertEqual(catalogue.products.first?.units, 30)
        XCTAssertNil(catalogue.recommendation)
    }

    // MARK: Wire format

    func testTheServersAnswersAreRead() throws {
        let catalogue = try JSONDecoder().decode(PurchaseAPI.Catalogue.self, from: Data("""
        {"products": [{"code": "pack_50", "kind": "pack", "units": 50, "duration_hours": 0,
                       "store_product_id": "kz.aireply.pack.50", "name": "50 ответов"}],
         "account_token": "0b7c9a52-4f5e-4d0a-9c1e-1d2f3a4b5c6d"}
        """.utf8))
        XCTAssertEqual(catalogue.products.first?.storeProductID, "kz.aireply.pack.50")
        XCTAssertEqual(catalogue.accountToken, token)

        let granted = try JSONDecoder().decode(PurchaseAPI.Verdict.self, from: Data("""
        {"status": "granted", "usage": {"daily_limit": 7, "used_today": 0, "remaining_today": 7, "monthly_limit": 0,
         "used_month": 0, "resets_at": "2026-10-21T19:00:00Z", "timezone": "Asia/Almaty", "credits": 50,
         "remaining_total": 57}}
        """.utf8))
        XCTAssertTrue(granted.isGranted)
        XCTAssertEqual(granted.usage?.credits, 50)
        let again = try JSONDecoder().decode(PurchaseAPI.Verdict.self, from: Data(#"{"status": "already_granted"}"#.utf8))
        XCTAssertTrue(again.isGranted)
        XCTAssertNil(again.usage)
        XCTAssertFalse(PurchaseAPI.Verdict(status: "pending", usage: nil).isGranted)
    }

    func testPurchaseErrorsKeepTheirMeaning() {
        func map(_ code: String, _ status: Int, details: String = "") -> APIError {
            let data = Data("""
            {"error": {"code": "\(code)", "message": "x"\(details.isEmpty ? "" : ", \"details\": {\(details)}")}}
            """.utf8)
            let response = HTTPURLResponse(url: URL(string: "https://example.test")!, statusCode: status,
                                           httpVersion: nil, headerFields: nil)!
            return APIClient.mapServerError(status: status, data: data, headers: response)
        }
        XCTAssertEqual(map("IAP_UNAVAILABLE", 403), .purchasesUnavailable, "a 403 that is not a lost session")
        XCTAssertEqual(map("PURCHASE_INVALID", 400, details: #""reason": "revoked""#), .purchaseInvalid(reason: "revoked"))
        XCTAssertEqual(map("PURCHASE_BELONGS_TO_ANOTHER_ACCOUNT", 409), .purchaseBelongsToAnotherAccount)
        XCTAssertEqual(map("STORE_UNAVAILABLE", 503), .storeUnavailable)
    }

    func testTheQueryIsNotPartOfThePath() throws {
        let client = APIClient(baseURL: try XCTUnwrap(URL(string: "https://example.test")))
        let request = try client.makeRequest(path: "api/v1/iap/products", method: "GET", body: Optional<APIClient.Empty>.none,
                                             token: nil, query: [URLQueryItem(name: "platform", value: "ios")])
        XCTAssertEqual(request.url?.absoluteString, "https://example.test/api/v1/iap/products?platform=ios")
    }
}

// Unit tests drive the fake StoreKit client without a SwiftUI window.
private extension PurchaseStore {
    func purchase(_ offer: PurchaseOffer) async { await purchase(offer, action: nil) }
}
