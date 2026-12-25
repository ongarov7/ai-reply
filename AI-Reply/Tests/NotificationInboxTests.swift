import XCTest
@testable import AIReply

private actor InboxStub: InboxTransport {
    var first: [InboxItem]
    var second: [InboxItem] = []
    var failure: APIError?
    var delay = false
    var calls: [String] = []

    init(_ items: [InboxItem]) { first = items }

    func replace(first: [InboxItem], second: [InboxItem] = []) {
        self.first = first
        self.second = second
    }

    func fail(_ error: APIError?) { failure = error }
    func pause(_ pause: Bool) { delay = pause }

    private func wait() async throws {
        while delay { try await Task.sleep(for: .milliseconds(5)) }
        if let failure { throw failure }
    }

    func page(cursor: String?) async throws -> InboxPage {
        calls.append("page:" + (cursor ?? ""))
        if let failure { throw failure }
        return InboxPage(items: cursor == nil ? first : second,
                         nextCursor: cursor == nil && !second.isEmpty ? "Q+/=" : nil,
                         unreadCount: (first + second).filter { $0.readAt == nil }.count)
    }

    func item(id: String) async throws -> InboxItem {
        calls.append("item:" + id)
        let row = (first + second).first(where: { $0.id == id })
        try await wait()
        guard let row else { throw APIError.notFound }
        return row
    }

    func read(id: String, through: Bool) async throws -> Int {
        calls.append((through ? "all:" : "one:") + id)
        try await wait()
        var all = first + second
        guard let start = all.firstIndex(where: { $0.id == id }) else { throw APIError.notFound }
        for index in start..<(through ? all.endIndex : start + 1) {
            all[index].readAt = Date().ISO8601Format()
        }
        first = Array(all.prefix(first.count))
        second = Array(all.dropFirst(first.count))
        return all.filter { $0.readAt == nil }.count
    }
}

@MainActor
final class NotificationInboxTests: XCTestCase {
    private let site = URL(string: "https://ai-reply.kz")!
    private let sandbox = URL(string: "https://ai-reply.kz/sandbox")!

    private func item(_ id: String, link: String? = nil, category: String = "system") -> InboxItem {
        InboxItem(id: id, title: "Example", body: "Message", category: category, type: "campaign",
                  link: link, createdAt: "2026-12-26T09:00:00Z")
    }

    private func connected(_ api: InboxStub, cache: InboxCache = InboxCache(directory: nil)) -> NotificationInbox {
        let inbox = NotificationInbox(transport: api, cache: cache)
        inbox.connect(userID: "a", environment: site, supported: true)
        return inbox
    }

    private func eventually(file: StaticString = #filePath, line: UInt = #line,
                            _ condition: () async -> Bool) async {
        for _ in 0..<200 {
            if await condition() { return }
            try? await Task.sleep(for: .milliseconds(10))
        }
        XCTFail("Waited for inbox state", file: file, line: line)
    }

    func testContract() throws {
        let data = Data("""
        {"items":[{"id":"n1","title":"Title","body":"Body","category":"marketing","type":"campaign",
        "link":null,"created_at":"2026-12-26T09:00:00.456Z","read_at":null}],"next_cursor":null,"unread_count":1}
        """.utf8)
        let page = try JSONDecoder().decode(InboxPage.self, from: data)
        let row = try XCTUnwrap(page.items.first)
        XCTAssertNotNil(row.date)
        XCTAssertNotNil(item("older").date)
        XCTAssertNil(row.link)
        XCTAssertNil(row.readAt)
        XCTAssertEqual(page.unreadCount, 1)
        XCTAssertNil(page.nextCursor)
        XCTAssertNoThrow(try BackendInboxTransport.validate("n-12_abc"))
        for id in ["../read-all", "..", "id/anything", "id%2F", "?", "", "📩"] {
            XCTAssertThrowsError(try BackendInboxTransport.validate(id))
        }
    }

    func testLinkPolicy() {
        for value in ["https://ai-reply.kz/giveaway", "https://ai-reply.kz/sandbox/giveaway?lang=uz"] {
            XCTAssertEqual(DeepLink.destination(for: value), .web(URL(string: value)!))
        }
        for value in ["https://ai-reply.kz/giveaway?lang=kk&lang=en", "https://ai-reply.kz/giveaway?lang=%72u",
                      "https://%61i-reply.kz/giveaway", "https://ai-reply.kz:/app", "https://ai-reply.kz/app?",
                      "https://ai-reply.kz/giveaway?next=/payment", "https://ai-reply.kz/giveaway#x",
                      "https://ai-reply.kz.giveaway/app", "https://ai-reply.kz/%67iveaway",
                      "aireply://inbox?link=anything", "aireply://profile@inbox", "aireply://inbox/profile"] {
            XCTAssertEqual(DeepLink.destination(for: value), .none, value)
        }
        let url = site.appendingPathComponent("sandbox/app")
        XCTAssertFalse(DeepLink.matchesEnvironment(url, backend: site))
        XCTAssertTrue(DeepLink.matchesEnvironment(url, backend: sandbox))
        XCTAssertFalse(DeepLink.matchesEnvironment(site.appendingPathComponent("giveaway"), backend: sandbox))
    }

    func testPaginationAndReadAllLeaveConcurrentNewerItemUnread() async {
        let first = item("first"), old = item("old"), new = item("new")
        let api = InboxStub([first])
        await api.replace(first: [first], second: [old])
        let inbox = connected(api)
        await eventually { inbox.nextCursor != nil }
        await inbox.more()
        XCTAssertEqual(inbox.items.map(\.id), ["first", "old"])
        XCTAssertNil(inbox.nextCursor)
        await api.pause(true)
        inbox.readAll(through: first.id)
        await eventually { await api.calls.contains("all:first") }
        await api.replace(first: [new, first], second: [old])
        await inbox.refresh()
        await api.pause(false)
        await eventually { !inbox.isSaving }
        XCTAssertEqual(inbox.unreadCount, 1)
        XCTAssertEqual(inbox.items.filter { $0.readAt == nil }.map(\.id), ["new"])
        let calls = await api.calls
        XCTAssertTrue(calls.contains("page:Q+/="))
    }

    func testOfflineColdStartIsBoundToSessionAndClearedAtLogout() async {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        var cache = InboxCache(directory: directory)
        cache.session = { "fixture" }
        defer { cache.clear() }
        let api = InboxStub([item("kept")])
        let first = connected(api, cache: cache)
        await eventually { !first.items.isEmpty }
        XCTAssertNil(cache.load(sandbox, owner: nil))
        XCTAssertNil(cache.load(site, owner: cache.owner("b", in: site)))
        await api.fail(.offline)
        let second = NotificationInbox(transport: api, cache: cache)
        second.connect(userID: nil, environment: site, supported: nil)
        await eventually { second.issue == .offline }
        XCTAssertEqual(second.items.map(\.id), ["kept"])
        cache.session = { "different" }
        XCTAssertNil(cache.load(site, owner: nil))
        second.disconnect()
        XCTAssertTrue(second.items.isEmpty)
        XCTAssertNil(cache.load(site, owner: cache.owner("a", in: site)))
    }

    func testTapWaitsForLoginAndActiveSceneOpensOnlyOnceButRowReopens() async {
        let row = item("1", link: "aireply://templates")
        let api = InboxStub([row])
        let router = AppRouter()
        let inbox = NotificationInbox(transport: api, cache: InboxCache(directory: nil))
        var destinations: [DeepLinkDestination] = []
        inbox.navigate = {
            destinations.append($0)
            router.open($0, fromNotification: true)
        }
        let payload = NotificationPayload(notificationID: "1", deliveryID: "d", link: "aireply://profile")
        XCTAssertTrue(inbox.tapped(payload))
        XCTAssertFalse(inbox.tapped(payload))
        XCTAssertTrue(destinations.isEmpty)
        inbox.connect(userID: "a", environment: site, supported: true)
        await eventually { router.pending != nil }
        router.mainInterfaceDidAppear()
        XCTAssertTrue(router.path.isEmpty)
        router.scenePhaseDidChange(.active)
        XCTAssertEqual(router.path, [.templates])
        router.path = []
        router.scenePhaseDidChange(.active)
        XCTAssertTrue(router.path.isEmpty)
        XCTAssertFalse(inbox.tapped(payload))
        inbox.open(id: row.id)
        await eventually { destinations.count == 2 && inbox.unreadCount == 0 }
        XCTAssertEqual(destinations, [.screen(.templates), .screen(.templates)])
    }

    func testMissingLinkOpensMessageAndUnknownPushCannotRoute() async {
        let note = item("note")
        let inbox = connected(InboxStub([note]))
        var destinations: [DeepLinkDestination] = []
        inbox.navigate = { destinations.append($0) }
        inbox.tapped(NotificationPayload(notificationID: "note", deliveryID: "known"))
        await eventually { destinations.count == 1 }
        XCTAssertEqual(destinations.first, .message(note))
        inbox.tapped(NotificationPayload(notificationID: "foreign", deliveryID: "other", link: "aireply://profile"))
        await eventually { destinations.count == 2 }
        XCTAssertEqual(destinations.last, .unavailable)
    }

    func testGiveawayRequiresFreshConsentAndAccountSwitchDropsInFlightOpen() async {
        let row = item("prize", link: "https://ai-reply.kz/giveaway", category: "marketing")
        let api = InboxStub([row])
        let inbox = connected(api)
        var destinations: [DeepLinkDestination] = []
        inbox.navigate = { destinations.append($0) }
        await eventually { !inbox.items.isEmpty }
        await api.fail(.notFound)
        inbox.open(id: row.id)
        await eventually { destinations == [.unavailable] }
        await api.fail(nil)
        await api.pause(true)
        inbox.open(id: row.id)
        await eventually { await api.calls.filter { $0 == "item:prize" }.count == 2 }
        await api.replace(first: [item("different")])
        inbox.connect(userID: "b", environment: site, supported: true)
        await api.pause(false)
        await eventually { inbox.items.first?.id == "different" }
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(destinations, [.unavailable])
    }

    func testSignOutClearsDeferredNavigationAndOldServerDoesNotPoll() async {
        let api = InboxStub([item("unused")])
        let inbox = NotificationInbox(transport: api, cache: InboxCache(directory: nil))
        inbox.connect(userID: "a", environment: site, supported: false)
        XCTAssertFalse(inbox.isAvailable)
        await inbox.refresh()
        let calls = await api.calls
        XCTAssertTrue(calls.isEmpty)
        let router = AppRouter()
        router.open(.screen(.inbox), fromNotification: true)
        router.accountWillSignOut()
        router.scenePhaseDidChange(.active)
        router.mainInterfaceDidAppear()
        XCTAssertTrue(router.path.isEmpty)
    }

    func testOptOutPurgesCachedMarketingImmediatelyAndReadErrorsRetry() async {
        let old = item("offer", link: "https://ai-reply.kz/app", category: "marketing")
        let note = item("note")
        let api = InboxStub([old, note])
        let inbox = connected(api)
        await eventually { inbox.items.count == 2 }
        await api.fail(.offline)
        inbox.marketingConsentChanged(false)
        XCTAssertEqual(inbox.items, [note])
        await eventually { inbox.issue == .offline }
        inbox.readAll(through: note.id)
        await eventually { inbox.issue == .save }
        XCTAssertNil(inbox.items.first?.readAt)
        await api.replace(first: [note])
        await api.fail(nil)
        await inbox.retry()
        await eventually { !inbox.isSaving && inbox.unreadCount == 0 }
        XCTAssertNotNil(inbox.items.first?.readAt)
    }

    func testEveryLabelIsTranslated() {
        for language in AppLanguage.allCases {
            for suffix in ["unreadCount %lld", "unread", "readAll", "more", "empty", "emptyHint",
                           "saveFailed", "loadFailed", "offline", "legacy", "website", "open", "read",
                           "message", "unavailable", "unavailableHint", "show"] {
                let key = "inbox." + suffix
                XCTAssertNotEqual(AppSettings.localized(key, language: language), key, language.rawValue)
            }
        }
    }
}
