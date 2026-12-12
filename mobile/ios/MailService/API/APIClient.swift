import Foundation

// An error to show as it is: maild answers errors with a plain-text message
// meant for people
struct APIError: LocalizedError, Sendable {
    let status: Int
    let message: String
    // Sign-in needs a code from the authenticator app (or the one sent was
    // wrong); maild says so with X-Two-Factor
    var twoFactor = false

    var errorDescription: String? { message }
}

enum RequestBody: Sendable {
    case none
    case json([String: String])
    case multipart(MultipartForm)
}

// Redirects are never followed: the Authorization header must not travel to
// another host. A redirect arrives as its 3xx response and is shown as an error.
private final class RefuseRedirects: NSObject, URLSessionTaskDelegate, Sendable {
    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest
    ) async -> URLRequest? {
        nil
    }
}

// Talks to one maild with one login session. The token goes in the
// Authorization header; no cookies are kept and nothing is cached on disk.
struct APIClient: Sendable {
    let baseURL: URL
    let token: String?
    // Called when the server says the session is over (401)
    let onUnauthorized: (@Sendable () -> Void)?

    init(baseURL: URL, token: String?, onUnauthorized: (@Sendable () -> Void)? = nil) {
        self.baseURL = baseURL
        self.token = token
        self.onUnauthorized = onUnauthorized
    }

    private static let session: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.httpCookieAcceptPolicy = .never
        config.httpShouldSetCookies = false
        config.urlCache = nil
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.timeoutIntervalForRequest = 60
        config.timeoutIntervalForResource = 600
        return URLSession(configuration: config, delegate: RefuseRedirects(), delegateQueue: nil)
    }()

    // One path segment, percent-encoded
    static func segment(_ value: String) -> String {
        var allowed = CharacterSet.urlPathAllowed
        allowed.remove(charactersIn: "/?#%;")
        return value.addingPercentEncoding(withAllowedCharacters: allowed) ?? value
    }

    func url(_ path: String, _ query: [URLQueryItem]) throws -> URL {
        guard var comps = URLComponents(url: baseURL, resolvingAgainstBaseURL: false) else {
            throw APIError(status: 0, message: "The server address isn't valid.")
        }
        var base = comps.percentEncodedPath
        while base.hasSuffix("/") { base.removeLast() }
        comps.percentEncodedPath = base + path
        comps.fragment = nil
        if query.isEmpty {
            comps.query = nil
        } else {
            comps.queryItems = query
            // A "+" left as is would reach the server as a space
            comps.percentEncodedQuery = comps.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B")
        }
        guard let url = comps.url else {
            throw APIError(status: 0, message: "The server address isn't valid.")
        }
        return url
    }

    @discardableResult
    func call(
        _ method: String,
        _ path: String,
        query: [URLQueryItem] = [],
        body: RequestBody = .none,
        timeout: TimeInterval = 60
    ) async throws -> Data {
        var request = URLRequest(url: try url(path, query))
        request.httpMethod = method
        request.timeoutInterval = timeout
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let token {
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        switch body {
        case .none:
            break
        case .json(let fields):
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try JSONSerialization.data(withJSONObject: fields)
        case .multipart(let form):
            request.setValue(form.contentType, forHTTPHeaderField: "Content-Type")
            request.httpBody = form.encoded()
        }

        let result: (Data, URLResponse)
        do {
            result = try await Self.session.data(for: request)
        } catch let error as URLError where error.code == .cancelled {
            throw CancellationError()
        } catch let error as URLError {
            throw APIError(status: 0, message: Self.describe(error))
        }
        let (data, response) = result

        guard let http = response as? HTTPURLResponse else {
            throw APIError(status: 0, message: "The server didn't answer.")
        }
        if http.statusCode == 401 && path != "/api/login" {
            onUnauthorized?()
        }
        guard (200..<300).contains(http.statusCode) else {
            let text = String(decoding: data.prefix(2000), as: UTF8.self)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            // A proxy's HTML error page says nothing useful
            let message: String
            if text.isEmpty || text.hasPrefix("<") {
                message = "The server answered \(http.statusCode) (\(HTTPURLResponse.localizedString(forStatusCode: http.statusCode)))."
            } else {
                message = text
            }
            let twoFactor = http.value(forHTTPHeaderField: "X-Two-Factor") == "required"
            throw APIError(status: http.statusCode, message: message, twoFactor: twoFactor)
        }
        return data
    }

    func json<T: Decodable>(
        _ type: T.Type,
        _ method: String,
        _ path: String,
        query: [URLQueryItem] = [],
        body: RequestBody = .none
    ) async throws -> T {
        let data = try await call(method, path, query: query, body: body)
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        do {
            return try decoder.decode(T.self, from: data)
        } catch {
            throw APIError(status: 0, message: "The server sent an answer this app doesn't understand. Is the server address right?")
        }
    }

    private static func describe(_ error: URLError) -> String {
        switch error.code {
        case .notConnectedToInternet, .networkConnectionLost, .dataNotAllowed:
            return "You're offline."
        case .cannotFindHost, .dnsLookupFailed:
            return "Can't find the server. Check its address."
        case .cannotConnectToHost:
            return "Can't connect to the server."
        case .timedOut:
            return "The server took too long to answer."
        case .secureConnectionFailed, .serverCertificateUntrusted, .serverCertificateHasBadDate,
             .serverCertificateNotYetValid, .serverCertificateHasUnknownRoot, .clientCertificateRejected:
            return "The server's HTTPS certificate isn't trusted."
        case .appTransportSecurityRequiresSecureConnection:
            return "Use an https:// address."
        default:
            return error.localizedDescription
        }
    }
}

// The calls the app makes (see mobile/README.md, "API used")
extension APIClient {
    // code: from the authenticator app, or a recovery code, for accounts with
    // two-step sign-in; sent again together with the password
    static func login(server: URL, username: String, password: String, code: String? = nil) async throws -> LoginResponse {
        let client = APIClient(baseURL: server, token: nil)
        var fields = ["username": username, "password": password]
        if let code, !code.isEmpty { fields["code"] = code }
        return try await client.json(LoginResponse.self, "POST", "/api/login", body: .json(fields))
    }

    // Ends the session on the server; failures don't matter, the token is
    // forgotten either way
    func logout() async {
        _ = try? await call("POST", "/api/logout")
    }

    func me() async throws -> Me {
        try await json(Me.self, "GET", "/api/me")
    }

    func inboxes() async throws -> [Inbox] {
        try await json([Inbox]?.self, "GET", "/api/inboxes") ?? []
    }

    func emails(scope: MailScope, search: String, offset: Int, limit: Int) async throws -> EmailList {
        var query = [
            URLQueryItem(name: "limit", value: String(limit)),
            URLQueryItem(name: "offset", value: String(offset)),
        ]
        switch scope {
        case .folder(let folder):
            query.append(URLQueryItem(name: "folder", value: folder.rawValue))
        case .favorites:
            query.append(URLQueryItem(name: "folder", value: "all"))
            query.append(URLQueryItem(name: "favorite", value: "1"))
        case .inbox(let address):
            query.append(URLQueryItem(name: "folder", value: "inbox"))
            query.append(URLQueryItem(name: "address", value: address))
        case .tag(let id):
            query.append(URLQueryItem(name: "folder", value: "all"))
            query.append(URLQueryItem(name: "tag", value: id))
        }
        let text = search.trimmingCharacters(in: .whitespacesAndNewlines)
        if !text.isEmpty {
            query.append(URLQueryItem(name: "q", value: text))
        }
        return try await json(EmailList.self, "GET", "/api/emails", query: query)
    }

    func unreadCount() async throws -> Int {
        try await json(UnreadCount.self, "GET", "/api/emails/unread-count").inbox
    }

    func content(_ id: String) async throws -> MessageContent {
        try await json(MessageContent.self, "GET", "/api/emails/\(Self.segment(id))/content")
    }

    func attachment(_ id: String, index: Int) async throws -> Data {
        try await call("GET", "/api/emails/\(Self.segment(id))/attachments/\(index)", timeout: 300)
    }

    func setRead(_ id: String, _ on: Bool) async throws {
        try await call(on ? "POST" : "DELETE", "/api/emails/\(Self.segment(id))/read")
    }

    func setFavorite(_ id: String, _ on: Bool) async throws {
        try await call(on ? "POST" : "DELETE", "/api/emails/\(Self.segment(id))/favorite")
    }

    // archive, restore, spam, promotion or inbox
    func move(_ id: String, to action: String) async throws {
        try await call("POST", "/api/emails/\(Self.segment(id))/\(action)")
    }

    // To the Trash; recoverable
    func trash(_ id: String) async throws {
        try await call("DELETE", "/api/emails/\(Self.segment(id))")
    }

    // From the Trash, for good
    func deleteForever(_ id: String) async throws {
        try await call("DELETE", "/api/emails/\(Self.segment(id))/permanent")
    }

    func tags() async throws -> [Tag] {
        try await json([Tag]?.self, "GET", "/api/tags") ?? []
    }

    func createTag(name: String, color: String) async throws -> Tag {
        try await json(Tag.self, "POST", "/api/tags", body: .json(["name": name, "color": color]))
    }

    func setTag(_ id: String, tag: String, on: Bool) async throws {
        try await call(on ? "POST" : "DELETE", "/api/emails/\(Self.segment(id))/tags/\(Self.segment(tag))")
    }

    func signatures() async throws -> [Signature] {
        try await json([Signature]?.self, "GET", "/api/signatures") ?? []
    }

    func contacts() async throws -> [Contact] {
        try await json([Contact]?.self, "GET", "/api/contacts") ?? []
    }

    func createContact(name: String, email: String) async throws -> Contact {
        try await json(Contact.self, "POST", "/api/contacts", body: .json(["name": name, "email": email, "note": ""]))
    }

    func sendMail(_ form: MultipartForm) async throws {
        try await call("POST", "/api/emails/send", body: .multipart(form), timeout: 300)
    }

    func saveDraft(_ form: MultipartForm) async throws -> SavedDraft {
        try await json(SavedDraft.self, "POST", "/api/emails/draft", body: .multipart(form))
    }
}
