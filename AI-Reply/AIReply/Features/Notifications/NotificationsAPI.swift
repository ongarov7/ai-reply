import Foundation

/// The notification endpoints, over the same `APIClient`.
///
/// Орнату, хабарлама баптаулары және ашылған хабарламалар.
///
/// One URL session for all of them, rather than one per request: these run
/// in the background of the app's life, several times a session. Every call
/// throws `APIError`.
enum NotificationsAPI {

    static let session = ReplyNetworking.makeSession(timeout: 20)

    static func client() throws -> APIClient {
        guard let baseURL = AIConfiguration.shared.backendBaseURL else { throw APIError.invalidRequest }
        return APIClient(baseURL: baseURL, session: session)
    }
}

/// `POST /api/v1/installations`, with the account's access token when there
/// is a session.
struct BackendInstallationTransport: InstallationTransport {
    func register(_ payload: InstallationPayload, accessToken: String?) async throws -> InstallationResponse {
        try await NotificationsAPI.client().post("api/v1/installations", body: payload, token: accessToken)
    }
}

/// `GET` and `PUT /api/v1/me/notification-preferences`, with the session's
/// usual refresh-once-and-retry.
struct BackendNotificationPreferencesService: NotificationPreferencesService {

    struct SaveRequest: Encodable, Sendable {
        let preferences: [String: Bool]
        let expectedUserID: String?

        enum CodingKeys: String, CodingKey {
            case preferences
            case expectedUserID = "expected_user_id"
        }
    }

    private let session: AccountSession

    init(session: AccountSession = .shared) {
        self.session = session
    }

    func load() async throws -> NotificationPreferences {
        try await session.authenticated { token in
            try await NotificationsAPI.client().get("api/v1/me/notification-preferences", token: token)
        }
    }

    func save(_ changes: [String: Bool]) async throws -> NotificationPreferences {
        try await save(changes, expectedUserID: nil)
    }

    func save(_ changes: [String: Bool], expectedUserID: String?) async throws -> NotificationPreferences {
        // Keep the original account in the body across token awaits/retries.
        // The server refuses a different authenticated owner before mutation.
        let request = SaveRequest(preferences: changes, expectedUserID: expectedUserID)
        return try await session.authenticated { token in
            try await NotificationsAPI.client().put("api/v1/me/notification-preferences", body: request, token: token)
        }
    }
}

/// Tells the server a notification was opened.
protocol NotificationOpenedReporting: Sendable {
    func reportOpened(installationID: String, deliveryID: String) async throws
}

/// `POST /api/v1/notifications/opened`. No access token: the server checks
/// the delivery against the installation, which is all it needs, and an
/// expired token would only turn the call into a 401.
struct BackendNotificationOpenedReporter: NotificationOpenedReporting {
    func reportOpened(installationID: String, deliveryID: String) async throws {
        struct Request: Encodable, Sendable {
            let installation_id: String
            let delivery_id: String
        }
        let _: APIClient.Empty = try await NotificationsAPI.client().post(
            "api/v1/notifications/opened",
            body: Request(installation_id: installationID, delivery_id: deliveryID))
    }
}

struct InboxItem: Codable, Hashable, Identifiable, Sendable {
    let id: String
    let title: String
    let body: String
    let category: String
    let type: String
    let link: String?
    let createdAt: String
    var readAt: String?
    var button: String? = nil

    enum CodingKeys: String, CodingKey {
        case id, title, body, category, type, link, button
        case createdAt = "created_at", readAt = "read_at"
    }

    var date: Date? {
        (try? Date.ISO8601FormatStyle(includingFractionalSeconds: true).parse(createdAt))
            ?? (try? Date.ISO8601FormatStyle().parse(createdAt))
    }

    var destination: DeepLinkDestination {
        NotificationPayload(type: type, category: category, link: link).destination
    }

    var actionButton: NotificationButton? {
        guard let button, let choice = NotificationButton(rawValue: button),
              choice.accepts(destination) else { return nil }
        return choice
    }

    var isGiveaway: Bool {
        guard case .web(let url) = destination else { return false }
        return url.lastPathComponent == "giveaway"
    }
}

struct InboxPage: Codable, Equatable, Sendable {
    let items: [InboxItem]
    let nextCursor: String?
    let unreadCount: Int

    enum CodingKeys: String, CodingKey {
        case items
        case nextCursor = "next_cursor", unreadCount = "unread_count"
    }
}

protocol InboxTransport: Sendable {
    func page(cursor: String?) async throws -> InboxPage
    func item(id: String) async throws -> InboxItem
    func read(id: String, through: Bool) async throws -> Int
}

struct BackendInboxTransport: InboxTransport {
    private let base = "api/v1/me/notifications"

    func page(cursor: String?) async throws -> InboxPage {
        try await AccountSession.shared.authenticated { token in
            var query = [URLQueryItem(name: "limit", value: "20")]
            if let cursor { query.append(URLQueryItem(name: "cursor", value: cursor)) }
            return try await NotificationsAPI.client().get(base, query: query, token: token)
        }
    }

    // An id may come directly from a push. Never allow it to become a path.
    static func validate(_ id: String) throws {
        guard !id.isEmpty, id.utf8.count <= 128, id.utf8.allSatisfy({
            (65...90).contains($0) || (97...122).contains($0) || (48...57).contains($0) || $0 == 45 || $0 == 95
        }) else { throw APIError.invalidRequest }
    }

    func item(id: String) async throws -> InboxItem {
        try Self.validate(id)
        return try await AccountSession.shared.authenticated { token in
            try await NotificationsAPI.client().get("\(base)/\(id)", token: token)
        }
    }

    func read(id: String, through: Bool) async throws -> Int {
        struct Request: Encodable { let through_id: String }
        struct Response: Decodable { let unread_count: Int }
        try Self.validate(id)
        let response: Response = try await AccountSession.shared.authenticated { token in
            let client = try NotificationsAPI.client()
            if through {
                return try await client.post("\(base)/read-all", body: Request(through_id: id), token: token)
            }
            return try await client.post("\(base)/\(id)/read", body: APIClient.Empty(), token: token)
        }
        return response.unread_count
    }
}
