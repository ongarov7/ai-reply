#if DEBUG
import Foundation

/// DEBUG ONLY. Launch arguments that put the notification features into a
/// state a Simulator cannot reach on its own: nobody can tap the permission
/// alert or a banner there. Compiled out of Release builds entirely.
///
/// - `-AIReplyForcePushCard YES` shows Home's notification card and the
///   Settings sections whatever the build, server, account or permission.
/// - `-AIReplyOpenLink <link>` opens a link at launch exactly as a tapped
///   notification would, gates included. Accepts a full link or, because the
///   build watcher strips ":" and "/", a bare screen name ("subscription")
///   or "web" for https://ai-reply.kz/.
/// - `-AIReplyDebugProvisionalPush YES` asks for provisional authorization,
///   which needs no alert, so `simctl push` notifications are delivered.
/// - `-AIReplyDebugAutoOpenPush YES` treats a notification arriving in the
///   foreground as tapped, so routing can be checked with `simctl push`.
enum DebugLaunchOptions {

    static var sampleInbox: Bool { flag("-AIReplyDebugInbox") }
    static var forcesPushUI: Bool { flag("-AIReplyForcePushCard") }
    static var requestsProvisionalPush: Bool { flag("-AIReplyDebugProvisionalPush") }
    static var autoOpensPushes: Bool { flag("-AIReplyDebugAutoOpenPush") }

    static var openLink: String? {
        value(after: "-AIReplyOpenLink").map(expandLink)
    }

    /// "subscription" → "aireply://subscription", "web" → the site.
    static func expandLink(_ raw: String) -> String {
        if raw.contains(":") { return raw }
        if raw.lowercased() == "web" { return "https://ai-reply.kz/" }
        return "aireply://" + raw
    }

    private static func flag(_ name: String, arguments: [String] = CommandLine.arguments) -> Bool {
        guard let index = arguments.firstIndex(of: name) else { return false }
        let next = index + 1 < arguments.count ? arguments[index + 1] : "YES"
        return next.uppercased() != "NO"
    }

    private static func value(after name: String, arguments: [String] = CommandLine.arguments) -> String? {
        guard let index = arguments.firstIndex(of: name), index + 1 < arguments.count else { return nil }
        let value = arguments[index + 1]
        return value.hasPrefix("-") ? nil : value
    }
}
#endif

#if DEBUG
/// -AIReplyDebugScreen home -AIReplyDebugInbox YES, with optional
/// -AIReplyOpenLink inbox. No account, remote delivery or read receipts.
actor SampleInboxTransport: InboxTransport {
    private var items = [
        InboxItem(id: "demo-pro", title: "Reply AI Pro", body: "Посмотрите, что входит в подписку, и выберите удобный период.", category: "marketing", type: "campaign", link: "aireply://purchase", createdAt: Date().addingTimeInterval(-300).ISO8601Format(), button: "pro"),
        InboxItem(id: "demo-guide", title: "Как настроить клавиатуру", body: "Добавьте Reply AI в настройках iPhone, чтобы отвечать прямо в чате.", category: "marketing", type: "campaign", link: "https://ai-reply.kz/app?lang=ru", createdAt: Date().addingTimeInterval(-600).ISO8601Format(), button: "details"),
        InboxItem(id: "demo-balance", title: "Подписка активна", body: "Теперь вам доступны все возможности Reply AI Pro.", category: "subscription", type: "subscription_activated", link: "aireply://subscription", createdAt: Date().addingTimeInterval(-4200).ISO8601Format(), readAt: Date().ISO8601Format(), button: "open"),
        InboxItem(id: "demo-rules", title: "Розыгрыш Reply AI Pro", body: "Прочитайте правила участия и посмотрите даты проведения.", category: "marketing", type: "campaign", link: "https://ai-reply.kz/giveaway", createdAt: Date().addingTimeInterval(-10000).ISO8601Format(), readAt: Date().ISO8601Format(), button: "rules"),
        InboxItem(id: "demo-subscribe", title: "Подписка на Reply AI Pro", body: "Выберите план в приложении. Покупка требует подтверждения в App Store.", category: "marketing", type: "campaign", link: "aireply://purchase", createdAt: Date().addingTimeInterval(-28000).ISO8601Format(), readAt: Date().ISO8601Format(), button: "subscribe"),
        InboxItem(id: "demo-note", title: "Что нового в Reply AI", body: "Теперь все уведомления собраны в одном месте. Вернуться к ним можно в любое время.", category: "system", type: "campaign", link: nil, createdAt: Date().addingTimeInterval(-92000).ISO8601Format(), readAt: Date().ISO8601Format())
    ]

    func page(cursor: String?) async throws -> InboxPage {
        InboxPage(items: items, nextCursor: nil, unreadCount: items.filter { $0.readAt == nil }.count)
    }

    func item(id: String) async throws -> InboxItem {
        // The preview never grants access to an unpublished promotion.
        guard let item = items.first(where: { $0.id == id }), !item.isGiveaway else { throw APIError.notFound }
        return item
    }

    func read(id: String, through: Bool) async throws -> Int {
        guard let start = items.firstIndex(where: { $0.id == id }) else { throw APIError.notFound }
        for i in start..<(through ? items.endIndex : start + 1) {
            items[i].readAt = Date().ISO8601Format()
        }
        return items.filter { $0.readAt == nil }.count
    }
}
#endif
