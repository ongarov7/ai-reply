import Foundation
import Observation
import SwiftUI

/// A screen pushed onto Home's navigation stack.
enum AppRoute: Hashable {
    case subscription
    case settings
    /// Settings, scrolled to its notifications section.
    case notificationSettings
    case inbox
    case message(InboxItem)
    case notificationUnavailable
    case templates
    case profile
    case workingHours
    /// «Настройка клавиатуры и разрешений».
    case permissions
    case pasteHelp
    case compose
    /// «Докупить ответы».
    case purchase
    /// «Чат с оператором».
    case support

    @MainActor @ViewBuilder
    var destination: some View {
        switch self {
        case .subscription:         SubscriptionView()
        case .settings:             SettingsView()
        case .notificationSettings: SettingsView(focus: .notifications)
        case .inbox:                NotificationInboxView()
        case .message(let item):    NotificationMessageView(item: item)
        case .notificationUnavailable: NotificationUnavailableView()
        case .templates:            TemplateListView()
        case .profile:              ProfileEditorView()
        case .workingHours:         WorkingHoursView()
        case .permissions:          PermissionsView()
        case .pasteHelp:            PasteHelpView()
        case .compose:              ComposeView()
        case .purchase:             PurchaseView()
        case .support:              SupportChatView()
        }
    }
}

/// Navigation that can be driven from outside the view tree.
///
/// Навигация: хабарламадан келген сілтеме осы жерден өтеді.
///
/// A notification can be tapped while the app is closed, in the background or
/// on screen - and while it is showing the legal consent, sign-in or
/// onboarding. The router never goes around those: a destination that arrives
/// while one of them is up waits here and is applied the moment Home appears.
/// One that waited longer than `pendingLifetime` is dropped, so signing in
/// much later does not jump to a screen the user has forgotten asking for.
@MainActor
@Observable
final class AppRouter {

    struct WebPage: Identifiable, Equatable {
        let url: URL
        var id: String { url.absoluteString }
    }

    /// The screens behind a server feature that this server offers now.
    /// A link to one it does not offer opens the nearest screen there is.
    struct Availability: Equatable, Sendable {
        /// `features.iap_ios`.
        var purchases = false
        /// `features.support_chat`.
        var supportChat = false
    }

    nonisolated static let pendingLifetime: TimeInterval = 15 * 60

    /// Home's navigation stack.
    var path: [AppRoute] = []
    /// A page on ai-reply.kz, shown in the in-app browser.
    var webPage: WebPage?
    /// The guide («Как пользоваться AI Reply») over Home: from Settings or
    /// from `aireply://onboarding`.
    var isShowingTutorial = false
    /// Set from the account's features (see `AppServices`).
    var availability = Availability()

    private(set) var pending: DeepLinkDestination?
    @ObservationIgnored private var pendingSince: Date?
    private var isMainInterfaceVisible = false
    private var isSceneActive = false
    private var waitForActiveScene = false
    @ObservationIgnored private let now: () -> Date

    @ObservationIgnored private let backendBaseURL: () -> URL?
    @ObservationIgnored private let locale: () -> String

    init(now: @escaping () -> Date = Date.init,
         backendBaseURL: @escaping () -> URL? = { AIConfiguration.shared.backendBaseURL },
         locale: @escaping () -> String = { SharedSettings.shared.effectiveAppLanguage.rawValue }) {
        self.now = now
        self.backendBaseURL = backendBaseURL
        self.locale = locale
    }

    var canOpenServiceInformation: Bool {
        IOSProductPolicy.showsServiceInformationLink && isMainInterfaceVisible && isSceneActive
    }

    func openServiceInformation() {
        guard canOpenServiceInformation, let baseURL = backendBaseURL() else { return }
        open(DeepLink.serviceInformationDestination(backendBaseURL: baseURL, locale: locale()))
    }

    func scenePhaseDidChange(_ phase: ScenePhase) {
        isSceneActive = phase == .active
        applyPendingIfReady()
    }

    /// Close account navigation before logout can suspend on a network call.
    func accountWillSignOut() {
        pending = nil
        pendingSince = nil
        mainInterfaceDidDisappear()
    }

    /// Opens a destination now, or as soon as the gates in front of Home are passed.
    func open(_ destination: DeepLinkDestination, fromNotification: Bool = false) {
        guard DeepLink.isAllowed(destination) else { return }
        if isMainInterfaceVisible && (!fromNotification || isSceneActive) {
            pending = nil
            pendingSince = nil
            apply(destination)
        } else {
            pending = destination
            pendingSince = now()
            waitForActiveScene = fromNotification
        }
    }

    /// Home's navigation stack is on screen: every gate has been passed.
    func mainInterfaceDidAppear() {
        isMainInterfaceVisible = true
        applyPendingIfReady()
    }

    private func applyPendingIfReady() {
        guard isMainInterfaceVisible, !waitForActiveScene || isSceneActive else { return }
        guard let destination = pending, let since = pendingSince else { return }
        pending = nil
        pendingSince = nil
        guard now().timeIntervalSince(since) <= Self.pendingLifetime else { return }
        apply(destination)
    }

    /// A gate is back in front of Home: signed out, onboarding restarted.
    /// Home starts from its root next time, whoever signs in; a destination
    /// still waiting behind the gate stays.
    func mainInterfaceDidDisappear() {
        isMainInterfaceVisible = false
        path = []
        webPage = nil
        isShowingTutorial = false
    }

    /// Settings ▸ «Как пользоваться AI Reply».
    func showTutorial() {
        isShowingTutorial = true
    }

    /// The first-run guide was just finished: a link to the guide that
    /// waited behind it has been answered by the guide itself.
    func firstRunOnboardingDidFinish() {
        guard pending == .screen(.onboarding) else { return }
        pending = nil
        pendingSince = nil
    }

    private func apply(_ destination: DeepLinkDestination) {
        guard DeepLink.isAllowed(destination) else { return }
        switch destination {
        case .none:
            return
        case .message(let item):
            webPage = nil
            path = [.inbox, .message(item)]
        case .unavailable:
            webPage = nil
            path = [.inbox, .notificationUnavailable]
        case .web(let url):
            webPage = WebPage(url: url)
        case .screen(let screen):
            webPage = nil
            path = Self.path(for: screen, availability: availability)
            if Self.presentsTutorial(screen) { isShowingTutorial = true }
        }
    }

    /// `aireply://onboarding` opens the guide over Home.
    nonisolated static func presentsTutorial(_ screen: AppScreen) -> Bool {
        screen == .onboarding
    }

    nonisolated static func path(for screen: AppScreen, availability: Availability = Availability()) -> [AppRoute] {
        switch screen {
        case .home:          return []
        case .subscription:  return [.subscription]
        case .settings:      return [.settings]
        case .notifications: return [.notificationSettings]
        case .inbox:         return [.inbox]
        case .templates:     return [.templates]
        case .profile:       return [.profile]
        case .keyboard:      return [.permissions]
        case .permissions:   return [.permissions]
        case .pasteHelp:     return [.pasteHelp]
        case .compose:       return [.compose]
        case .onboarding:    return []
        // Purchases closed: the plans, where the other ways to more replies are.
        case .purchase:      return IOSProductPolicy.allowsNewPurchases && availability.purchases ? [.purchase] : [.subscription]
        // No chat on this server: Home, as an older build does.
        case .support:       return availability.supportChat ? [.support] : []
        }
    }
}
