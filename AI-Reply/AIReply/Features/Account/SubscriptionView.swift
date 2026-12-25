import SwiftUI

/// Current plan, the full reply balance, and the shared plan catalogue.
///
/// Тариф пен күндік квота: шешімді әрқашан сервер қабылдайды.
///
/// The numbers on this screen come from the server on every appearance. The app
/// keeps a cached copy only so the keyboard can render instantly; it is never
/// the source of truth, and a stale cache can only ever be pessimistic.
///
/// The published catalog is matched with App Store products before a price
/// or purchase action appears. Subscriptions and one-time packs stay separate.
struct SubscriptionView: View {

    @Environment(AppSettings.self) private var settings
    @Environment(AccountModel.self) private var account
    @Environment(PurchaseStore.self) private var store

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: DS.Spacing.xl) {
                    usageCard
                    PurchaseOptionsView(onSelectOffer: { proxy.scrollTo($0, anchor: .top) })
                }
                .padding(.horizontal, DS.Spacing.l)
                .padding(.vertical, DS.Spacing.l)
                .frame(maxWidth: DS.Layout.readableWidth, alignment: .leading)
                .frame(maxWidth: .infinity, alignment: .center)
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) { PurchaseStatusBar() }
        .background(Color.dsBackground)
        .navigationTitle("subscription.title")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            await account.refresh()
            await account.loadPlans()
        }
        .onDisappear { store.dismissStatus() }
    }

    // MARK: Pieces

    private var usageCard: some View {
        VStack(alignment: .leading, spacing: DS.Spacing.s) {
            HStack {
                VStack(alignment: .leading, spacing: DS.Spacing.xxs) {
                    Text("subscription.current").font(.caption).foregroundStyle(.secondary)
                    Text(verbatim: planName)
                        .font(.title3.weight(.semibold))
                }
                Spacer()
                VStack(alignment: .trailing, spacing: DS.Spacing.xxs) {
                    // Everything usable today, free and purchased replies
                    // included. A dash until the server has answered.
                    Text(verbatim: usageIsKnown ? (account.usage.unlimited ? "∞" : "\(account.usage.availableNow)") : "—")
                        .font(.largeTitle.weight(.semibold).monospacedDigit())
                        .foregroundStyle(usageIsKnown ? Color.primary : Color.secondary)
                    Text(account.usage.unlimited ? LocalizedStringKey("purchase.unlimited") : LocalizedStringKey("subscription.remaining"))
                        .font(.caption).foregroundStyle(.secondary)
                }
            }

            // Paid daily grants accumulate in the permanent reply balance.
            // A daily usage cap would misrepresent these replies as expiring.
            if account.usage.dailyCreditGrant > 0 {
                Text("subscription.dailyAccrual \(account.usage.dailyCreditGrant)")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if !account.usage.unlimited && account.usage.dailyLimit > 0 {
                ProgressView(value: progress)
                    .tint(Color.accentColor)
                Text("subscription.usedToday \(account.usage.usedToday) \(account.usage.dailyLimit)")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else if !account.usage.unlimited && account.usage.monthlyLimit > 0 {
                ProgressView(value: monthProgress)
                    .tint(Color.accentColor)
                Text("subscription.usedMonth \(account.usage.usedMonth) \(account.usage.monthlyLimit)")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }

            if !balance.extraRows.isEmpty {
                Divider()
                BalanceRows(rows: balance.extraRows)
            }

            if account.usage.creditsNeverExpire {
                Text("subscription.repliesNeverExpire")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if let expiry = account.subscription?.expiresAt, !expiry.isEmpty {
                Label {
                    if account.subscription?.status == "active", account.subscription?.autoRenews == true {
                        Text("subscription.renewsOn \(formatted(expiry))")
                    } else {
                        Text("subscription.validUntil \(formatted(expiry))")
                    }
                } icon: {
                    Image(systemName: "calendar")
                }
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if account.subscription?.status == "active", account.subscription?.autoRenews == false {
                Text("subscription.renewalOff")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .dsCard()
    }

    // MARK: Values

    private var planName: String {
        account.subscription?.plan.localizedName(settings.effectiveLanguage.rawValue) ?? "—"
    }

    /// The server's numbers have arrived.
    private var usageIsKnown: Bool { account.usage.isKnown }

    private var balance: BalanceSummary { BalanceSummary.make(account.usage) }

    private var progress: Double {
        guard account.usage.dailyLimit > 0 else { return 0 }
        return min(1, Double(account.usage.usedToday) / Double(account.usage.dailyLimit))
    }

    private var monthProgress: Double {
        guard account.usage.monthlyLimit > 0 else { return 0 }
        return min(1, Double(account.usage.usedMonth) / Double(account.usage.monthlyLimit))
    }

    /// The server sends ISO-8601; the user gets their own locale's date.
    private func formatted(_ iso: String) -> String {
        let parser = ISO8601DateFormatter()
        parser.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let date = parser.date(from: iso) ?? ISO8601DateFormatter().date(from: iso)
        guard let date else { return iso }
        return date.formatted(.dateTime.day().month().year().locale(settings.locale))
    }
}
