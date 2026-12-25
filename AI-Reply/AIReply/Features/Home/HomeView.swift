import SwiftUI

struct HomeView: View {

    @Environment(AppSettings.self) private var settings
    @Environment(ReplyConfigurationModel.self) private var model
    @Environment(AccountModel.self) private var account
    @Environment(PushNotificationsModel.self) private var notifications
    @Environment(NotificationInbox.self) private var inbox
    @Environment(SupportInbox.self) private var support
    @Environment(AppUpdateModel.self) private var updates
    @Environment(AppRouter.self) private var router
    @Environment(VoiceAssistantController.self) private var voice

    /// Re-read on appearance and on every return to the foreground -
    /// typically from iOS Settings, or from another app where the keyboard
    /// just ran and reported in. Never polled here.
    @Environment(KeyboardStatusMonitor.self) private var keyboard
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        GeometryReader { geometry in
            let wide = DS.Layout.fitsColumns(width: geometry.size.width, typeSize: typeSize)
            ScrollView {
                AdaptiveColumns(isWide: wide, spacing: DS.Spacing.xl) {
                    VStack(alignment: .leading, spacing: DS.Spacing.xl) {
                        header
                        Text("home.description")
                            .font(.body)
                            .foregroundStyle(.secondary)
                        if account.isSignedIn { usageCard }
                        if notifications.showsPermissionCard {
                            PushPermissionCard()
                                .transition(.opacity)
                        }
                        tryItCard
                        setupCard
                    }
                } trailing: {
                    VStack(alignment: .leading, spacing: DS.Spacing.xl) {
                        keyboardCard
                        howItWorks
                        privacy
                    }
                    .fixedSize(horizontal: false, vertical: true)
                }
                .padding(.vertical, DS.Spacing.l)
            }
        }
        .background(Color.dsBackground)
        .navigationTitle("home.title")
        .navigationBarTitleDisplayMode(.inline)
        // Every screen Home opens is a route, so a notification can open the
        // same screens the same way (see AppRouter).
        .navigationDestination(for: AppRoute.self) { route in route.destination }
        .toolbar {
            if inbox.isAvailable {
                ToolbarItem(placement: .topBarLeading) {
                    NavigationLink(value: AppRoute.inbox) {
                        Image(systemName: "bell")
                            .overlay(alignment: .topTrailing) {
                                if inbox.unreadCount > 0 {
                                    Text(verbatim: inbox.unreadCount > 99 ? "99+" : String(inbox.unreadCount))
                                        .font(.caption2.bold().monospacedDigit())
                                        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                                        .foregroundStyle(.white)
                                        .padding(.horizontal, 4).frame(minWidth: 17, minHeight: 17)
                                        .background(.red, in: Capsule()).fixedSize()
                                        .offset(x: 8, y: -6)
                                }
                            }
                    }
                    .accessibilityIdentifier("home.inbox")
                    .accessibilityLabel("settings.notifications")
                    .accessibilityValue(Text("inbox.unreadCount \(inbox.unreadCount)"))
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                Button { voice.open() } label: {
                    Image(systemName: voice.isCapturing ? "waveform" : "mic.fill")
                }
                .accessibilityLabel("Reply AI Voice")
                .accessibilityIdentifier("home.voice")
            }
            ToolbarItem(placement: .topBarTrailing) {
                NavigationLink(value: AppRoute.settings) {
                    Image(systemName: "gearshape")
                        // An operator's reply waits in Settings ▸ «Чат с оператором».
                        .overlay(alignment: .topTrailing) {
                            if support.unreadCount > 0 {
                                Circle()
                                    .fill(Color.accentColor)
                                    .frame(width: 8, height: 8)
                                    .offset(x: 3, y: -2)
                            }
                        }
                }
                .accessibilityLabel(support.unreadCount > 0 ? Text("support.unread.settings") : Text("common.settings"))
            }
        }
        .onAppear {
            keyboard.refresh()
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                keyboard.refresh()
                Task { await updates.checkForUpdates() }
            }
        }
        .task {
            await account.refresh()
        }
        .task { await updates.checkForUpdates() }
    }

    // MARK: Sections

    private var header: some View {
        HStack(alignment: .top, spacing: DS.Spacing.m) {
            AppMarkView(size: 64)
            VStack(alignment: .leading, spacing: DS.Spacing.xxs) {
                Text("home.title").font(.largeTitle.weight(.bold))
                Text("home.subtitle").font(.subheadline).foregroundStyle(.secondary)
            }
        }
    }

    /// What can be used today and where it comes from, and a way to the
    /// plans. Shown only for accounts, because only the server knows the
    /// numbers: a dash until it has answered, and a spent part is a number
    /// like any other, never a warning.
    private var usageCard: some View {
        NavigationLink(value: AppRoute.subscription) {
            VStack(alignment: .leading, spacing: DS.Spacing.xs) {
                HStack(alignment: .center, spacing: DS.Spacing.m) {
                    VStack(alignment: .leading, spacing: DS.Spacing.xxs) {
                        Text(usageTitle).font(.subheadline.weight(.semibold))
                        Text(verbatim: planName)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    VStack(alignment: .trailing, spacing: DS.Spacing.xxs) {
                        Text(verbatim: balance.isKnown ? (account.usage.unlimited ? "∞" : "\(account.usage.availableNow)") : "—")
                            .font(.largeTitle.weight(.semibold).monospacedDigit())
                            .foregroundStyle(Color.accentColor)
                        if balance.isKnown && !account.usage.unlimited {
                            Text("home.usage.left")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                    Image(systemName: "chevron.right").font(.footnote).foregroundStyle(.secondary)
                }
                if !balance.extraRows.isEmpty {
                    Divider()
                    BalanceRows(rows: balance.extraRows)
                }
            }
            .dsCard()
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private var balance: BalanceSummary { BalanceSummary.make(account.usage) }

    /// «Бесплатные ответы: 7 из 10» while a new account has free replies
    /// left, otherwise the usual title.
    private var usageTitle: LocalizedStringKey {
        if account.subscription?.plan.isFree == true, let welcome = balance.welcomeHeadline {
            return "balance.welcomeTitle \(welcome.remaining) \(welcome.total)"
        }
        return "home.usage.title"
    }

    private var planName: String {
        account.subscription?.plan.localizedName(settings.effectiveLanguage.rawValue) ?? ""
    }

    private var tryItCard: some View {
        NavigationLink(value: AppRoute.compose) {
            HStack {
                Label("home.tryIt", systemImage: "sparkles")
                    .font(.body.weight(.semibold))
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold))
            }
        }
        .buttonStyle(.dsPrimary)
    }

    private var setupCard: some View {
        DSSection(title: "home.profile.title") {
            VStack(spacing: 0) {
                link("home.profile.edit", "person.text.rectangle", to: .profile, edgePadding: .top)
                Divider().padding(.leading, 44)
                link("home.profile.templates", "text.bubble", to: .templates)
                Divider().padding(.leading, 44)
                link("home.profile.hours", "clock", to: .workingHours, edgePadding: .bottom)
            }
            .background(
                RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous).fill(Color.dsSurface)
            )
        }
    }

    private func link(_ titleKey: LocalizedStringKey, _ symbol: String, to route: AppRoute,
                      edgePadding: Edge.Set = []) -> some View {
        NavigationLink(value: route) {
            HStack(spacing: DS.Spacing.s) {
                Image(systemName: symbol)
                    .frame(width: 24)
                    .foregroundStyle(Color.accentColor)
                Text(titleKey).foregroundStyle(.primary)
                Spacer()
                Image(systemName: "chevron.right").font(.footnote).foregroundStyle(.secondary)
            }
            .padding(.horizontal, DS.Spacing.m)
            .padding(.vertical, DS.Spacing.s)
            .padding(edgePadding, DS.Spacing.xxs)
            .frame(maxWidth: .infinity, minHeight: DS.Layout.minimumTouchTarget, alignment: .leading)
            // Plain links otherwise hit only their visible text and icons.
            // Include the spacer and all row padding in the navigation target.
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    /// What the keyboard was seen doing, and when. A Full Access check
    /// older than `KeyboardStatus.freshness` is said with its date and no
    /// longer counts as done: the user may have turned it off since, which
    /// the keyboard cannot report.
    private var keyboardCard: some View {
        DSSection(title: "home.keyboard.title") {
            VStack(alignment: .leading, spacing: DS.Spacing.s) {
                Label {
                    Text(keyboardStateKey).foregroundStyle(.primary)
                } icon: {
                    Image(systemName: keyboard.keyboardSighting.isConfirmed ? "checkmark.circle.fill" : "keyboard")
                        .foregroundStyle(keyboard.keyboardSighting.isConfirmed ? Color.green : Color.secondary)
                }
                .font(.body.weight(.medium))
                .fixedSize(horizontal: false, vertical: true)

                if let fullAccessKey {
                    Label {
                        Text(fullAccessKey).foregroundStyle(.primary)
                    } icon: {
                        Image(systemName: fullAccessSymbol)
                            .foregroundStyle(fullAccessTint)
                    }
                    .font(.subheadline)
                    .fixedSize(horizontal: false, vertical: true)
                }

                if keyboard.keyboardSighting == .unknown {
                    KeyboardConnectSteps().padding(.top, DS.Spacing.xs)
                }

                // ONE action, and only while something is left to do. "Open
                // iOS Settings" and "Keyboard setup" used to sit side by side
                // and both ended on the same iOS page; the step-by-step guide
                // stays in Settings ▸ Keyboard setup.
                if needsKeyboardSetup {
                    OpenKeyboardSettingsButton()
                        .padding(.top, DS.Spacing.xxs)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .dsCard()
        }
    }

    /// Done only once the keyboard recently reported itself WITH Full
    /// Access - which needs it to be set up, too. Never seen, seen without
    /// it, or confirmed only long ago: the setup button stays.
    private var needsKeyboardSetup: Bool {
        !keyboard.fullAccessSighting.isConfirmed
    }

    private var howItWorks: some View {
        DSSection(title: "home.howItWorks.title") {
            VStack(alignment: .leading, spacing: DS.Spacing.s) {
                Text("home.howItWorks.body").font(.body)
                Text("home.howItWorks.fullAccess").font(.footnote).foregroundStyle(.secondary)
            }
            .fixedSize(horizontal: false, vertical: true)
            .dsCard()
        }
    }

    private var privacy: some View {
        // The short version; Settings ▸ Privacy has the full one.
        DSSection(title: "home.privacy.title") {
            Text("home.privacy.body")
                .font(.footnote)
                .foregroundStyle(.secondary)
                .dsCard()
        }
    }

    /// Explicitly typed. `Text(condition ? "a" : "b")` can resolve the ternary
    /// as `String` rather than `LocalizedStringKey`, which compiles happily and
    /// then ships the raw key to the user instead of the translation.
    ///
    /// Said as «Настройка клавиатуры и разрешений» says it: what was seen,
    /// and when. Not seen is not "not set up" - it may be added, not opened.
    private var keyboardStateKey: LocalizedStringKey {
        switch keyboard.keyboardSighting {
        case .confirmed(let date): return "home.keyboard.ready \(date, format: sightingFormat)"
        case .outdated(let date):  return "home.keyboard.lastSeen \(date, format: sightingFormat)"
        case .denied, .unknown:    return "home.keyboard.notSeen"
        }
    }

    /// Nothing until the keyboard was seen at all.
    private var fullAccessKey: LocalizedStringKey? {
        switch keyboard.fullAccessSighting {
        case .confirmed(let date): return "home.keyboard.fullAccessOn \(date, format: sightingFormat)"
        case .outdated(let date):  return "home.keyboard.fullAccessOutdated \(date, format: sightingFormat)"
        case .denied:              return "home.keyboard.fullAccessOff"
        case .unknown:             return nil
        }
    }

    private var fullAccessSymbol: String {
        switch keyboard.fullAccessSighting {
        case .confirmed:          return "lock.open.fill"
        case .outdated, .unknown: return "clock.arrow.circlepath"
        case .denied:             return "lock.fill"
        }
    }

    private var fullAccessTint: Color {
        switch keyboard.fullAccessSighting {
        case .confirmed:          return .green
        case .outdated, .unknown: return .secondary
        case .denied:             return .orange
        }
    }

    private var sightingFormat: Date.FormatStyle {
        KeyboardSightingDate.style.locale(settings.locale)
    }
}
