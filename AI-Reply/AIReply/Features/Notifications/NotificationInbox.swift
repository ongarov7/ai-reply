import CryptoKit
import Foundation
import Observation

/// Only the most recent page is kept, with iOS file protection in the app's
/// private, non-backed-up Caches directory. A cold offline launch may not have
/// a /me response. Reuse the last owner only with the very same signed-in
/// session. Neither the credential nor the user's identifier goes into the file.
struct InboxCache {
    let directory: URL?
    var session: () -> String? = { AccountCredentials.refreshToken }

    init(directory: URL? = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first?
        .appendingPathComponent("NotificationInbox", isDirectory: true)) {
        self.directory = directory
    }

    private struct Snapshot: Codable {
        let owner: String
        let session: String?
        let page: InboxPage
    }

    private func digest(_ value: String) -> String {
        SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    func owner(_ account: String, in environment: URL) -> String {
        digest(environment.absoluteString + "|" + account)
    }

    private func file(_ environment: URL) -> URL? {
        directory?.appendingPathComponent(digest(environment.absoluteString))
    }

    func load(_ environment: URL, owner: String?) -> (owner: String, page: InboxPage)? {
        guard let file = file(environment), let data = try? Data(contentsOf: file),
              let snapshot = try? JSONDecoder().decode(Snapshot.self, from: data) else { return nil }
        if let owner {
            guard snapshot.owner == owner else { return nil }
        } else {
            guard let current = session(), snapshot.session == digest(current) else { return nil }
        }
        return (snapshot.owner, snapshot.page)
    }

    func save(_ page: InboxPage, owner: String, in environment: URL) {
        guard let directory, let url = file(environment) else { return }
        let snapshot = Snapshot(owner: owner, session: session().map(digest), page: page)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try? JSONEncoder().encode(snapshot).write(to: url, options: [.atomic, .completeFileProtection])
    }

    func clear() {
        if let directory { try? FileManager.default.removeItem(at: directory) }
    }
}

@MainActor
@Observable
final class NotificationInbox {
    enum Issue { case offline, unavailable, update, save }
    private(set) var items: [InboxItem] = []
    private(set) var unreadCount = 0
    private(set) var nextCursor: String?
    private(set) var isLoading = false
    private var writes = 0
    var isSaving: Bool { writes > 0 }
    private(set) var isAvailable = false
    private(set) var issue: Issue?

    private let transport: InboxTransport
    private let cache: InboxCache
    private let now: () -> Date
    private var environment: URL?
    private var owner: String?
    private var session = 0
    private var mutation = 0
    private var reload = false
    private var firstPageSize: Int?
    private var firstCursor: String?
    // nil payload is a request for the current account's history only.
    private var pendingTap: (payload: NotificationPayload?, date: Date)?
    private var recentTaps: [String] = []
    private var failedRead: (id: String, through: Bool)?
    private var lastRead: Task<Void, Never>?
    var navigate: ((DeepLinkDestination) -> Void)?

    init(transport: InboxTransport = BackendInboxTransport(), cache: InboxCache = InboxCache(),
         now: @escaping () -> Date = Date.init) {
        self.transport = transport
        self.cache = cache
        self.now = now
    }

    /// Called only after the signed-in session and consent are ready. nil
    /// support means config couldn't be fetched, false means a legacy server.
    func connect(userID: String?, environment: URL, supported: Bool?) {
        let known = userID.map { cache.owner($0, in: environment) }
        let saved = cache.load(environment, owner: known)
        guard let current = known ?? saved?.owner else { return }
        let enabled = supported ?? true
        guard owner != current || isAvailable != enabled else { return }
        if owner != nil { disconnect() }
        owner = current
        self.environment = environment
        isAvailable = enabled
        if enabled {
            if let saved { replace(with: saved.page) }
            Task { await refresh() }
        } else {
            issue = .unavailable
        }
        if let tap = pendingTap {
            pendingTap = nil
            if now().timeIntervalSince(tap.date) <= AppRouter.pendingLifetime {
                if let payload = tap.payload {
                    resolve(payload)
                } else if isAvailable {
                    // The first page is already being requested by connect.
                    navigate?(.screen(.inbox))
                }
            }
        }
    }

    func disconnect() {
        session += 1
        lastRead?.cancel()
        lastRead = nil
        failedRead = nil
        pendingTap = nil
        owner = nil
        environment = nil
        isAvailable = false
        isLoading = false
        writes = 0
        reload = false
        issue = nil
        firstPageSize = nil
        firstCursor = nil
        items = []
        unreadCount = 0
        nextCursor = nil
        cache.clear()
    }

    /// Don't retain offers on screen or on disk while the next GET catches
    /// up with a confirmed opt-out. Invalidate any GET still in flight.
    func marketingConsentChanged(_ enabled: Bool) {
        if !enabled {
            mutation += 1
            let removed = items.filter { $0.category == "marketing" && $0.readAt == nil }.count
            items.removeAll { $0.category == "marketing" }
            unreadCount = max(0, unreadCount - removed)
            firstPageSize = nil
            cache.clear()
        }
        Task { await refresh() }
    }

    /// Refresh the server count after a foreground push or scene activation.
    /// Notification text or an APNs badge never changes the account count.
    func requestRefresh() {
        guard isAvailable else { return }
        let generation = session
        Task {
            guard session == generation else { return }
            await refresh()
        }
    }

    func refresh() async {
        guard isAvailable else { return }
        if isLoading { reload = true; return }
        await load(cursor: nil)
    }

    func more() async {
        guard isAvailable, !isLoading, let nextCursor else { return }
        await load(cursor: nextCursor)
    }

    private func replace(with page: InboxPage) {
        firstPageSize = page.items.count
        firstCursor = page.nextCursor
        items = page.items
        nextCursor = page.nextCursor
        unreadCount = page.unreadCount
    }

    private func load(cursor: String?) async {
        let generation = session
        isLoading = true
        var cursor = cursor
        repeat {
            reload = false
            let revision = mutation
            do {
                let page = try await transport.page(cursor: cursor)
                guard session == generation else { return }
                // A GET started before a committed read may still return the
                // old count. Never undo a successful mutation with that page.
                if revision != mutation {
                    reload = true
                } else {
                    if cursor == nil {
                        replace(with: page)
                    } else {
                        let existing = Set(items.map(\.id))
                        items += page.items.filter { !existing.contains($0.id) }
                        nextCursor = page.nextCursor
                        unreadCount = page.unreadCount
                    }
                    issue = failedRead == nil ? nil : .save
                    savePage()
                }
            } catch {
                guard session == generation else { return }
                switch error {
                case APIError.notFound: issue = .unavailable
                case APIError.offline, APIError.timedOut: issue = .offline
                case APIError.cancelled: break
                default: issue = .update
                }
            }
            cursor = nil
        } while reload && !Task.isCancelled
        isLoading = false
    }

    private func savePage() {
        guard let owner, let environment, let firstPageSize else { return }
        let page = InboxPage(items: Array(items.prefix(firstPageSize)),
                             nextCursor: firstCursor, unreadCount: unreadCount)
        cache.save(page, owner: owner, in: environment)
    }

    /// Capture the exact top item the user saw. A later refresh can put new
    /// messages above it while this request is in flight.
    func readAll(through id: String) {
        guard items.contains(where: { $0.id == id }), !isSaving else { return }
        enqueueRead(id: id, through: true)
    }

    func retry() async {
        if let failedRead { enqueueRead(id: failedRead.id, through: failedRead.through) }
        await refresh()
    }

    private func enqueueRead(id: String, through: Bool = false) {
        guard isAvailable else { return }
        let generation = session
        let previous = lastRead
        writes += 1
        lastRead = Task {
            await previous?.value
            guard generation == session, !Task.isCancelled else { return }
            do {
                let count = try await transport.read(id: id, through: through)
                guard generation == session else { return }
                mutation += 1
                if let index = items.firstIndex(where: { $0.id == id }) {
                    let end = through ? items.endIndex : index + 1
                    for i in index..<end where items[i].readAt == nil {
                        items[i].readAt = now().ISO8601Format()
                    }
                }
                unreadCount = count
                if failedRead?.id == id {
                    failedRead = nil
                    if issue == .save { issue = nil }
                }
                savePage()
                if through && count > 0 { await refresh() }
            } catch {
                guard generation == session else { return }
                if case APIError.notFound = error {
                    if failedRead?.id == id { failedRead = nil }
                    await refresh()
                } else {
                    failedRead = (id, through)
                    issue = .save
                }
            }
            if generation == session { writes -= 1 }
        }
    }

    /// A push and a row are intentionally different entry points. Only the
    /// first can count as a push click, and only the first is deduplicated.
    @discardableResult
    func tapped(_ payload: NotificationPayload) -> Bool {
        guard !payload.isWebTopupOffer else { return false }
        if let key = payload.deliveryID ?? payload.notificationID {
            guard !recentTaps.contains(key) else { return false }
            recentTaps = Array((recentTaps + [key]).suffix(64))
        }
        // A plain FCM alert has no matching account record. It can only
        // open history. Don't retain a link, text or sender across sign-in.
        let bound = payload.notificationID == nil ? nil : payload
        guard owner != nil else {
            pendingTap = (bound, now())
            return true
        }
        if let bound {
            resolve(bound)
        } else if isAvailable {
            requestRefresh()
            navigate?(.screen(.inbox))
        }
        return true
    }

    private func resolve(_ payload: NotificationPayload) {
        guard isAvailable else {
            // Older servers have no per-account lookup. Keep established
            // routes available, but never open a giveaway without a check.
            if case .web(let url) = payload.destination,
               url.lastPathComponent == "giveaway" || !DeepLink.matchesEnvironment(url, backend: environment) {
                navigate?(.unavailable)
            } else if payload.destination != .none {
                navigate?(payload.destination)
            }
            return
        }
        if let id = payload.notificationID { open(id: id, fromPush: true) }
    }

    func open(id: String, fromPush: Bool = false) {
        guard isAvailable else { return }
        let generation = session
        let stored = items.first { $0.id == id }
        Task {
            do {
                // Never trust an unbound push on a shared phone. The account
                // endpoint also rechecks consent and giveaway publication.
                let item: InboxItem
                if let stored, stored.category != "marketing", stored.isGiveaway == false {
                    item = stored
                } else {
                    item = try await transport.item(id: id)
                }
                guard generation == session, item.id == id else { return }
                let destination = item.destination
                if case .web(let url) = destination, !DeepLink.matchesEnvironment(url, backend: environment) {
                    navigate?(.unavailable)
                } else if destination == .none {
                    navigate?(item.link == nil ? .message(item) : .unavailable)
                } else {
                    navigate?(destination)
                }
                if item.readAt == nil { enqueueRead(id: id) }
            } catch {
                guard generation == session else { return }
                navigate?(.unavailable)
            }
            if fromPush && generation == session { await refresh() }
        }
    }
}
