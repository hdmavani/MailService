import Foundation
import SwiftUI

// What Compose opens with
struct ComposeRequest: Identifiable {
    enum Kind {
        case new(to: String)
        case reply(Email, MessageContent, all: Bool)
        case forward(Email, MessageContent)
        case draft(Email)
    }

    let id = UUID()
    let kind: Kind
}

// The signed-in account and what every screen shares: its addresses,
// inboxes with unread counts, tags and contacts
@MainActor
final class AppSession: ObservableObject {
    @Published private(set) var client: APIClient?
    @Published private(set) var username = ""
    @Published private(set) var me: Me?
    @Published private(set) var inboxes: [Inbox] = []
    @Published private(set) var tags: [Tag] = []
    @Published private(set) var contacts: [Contact] = []
    // The account's signatures, by lowercase address
    @Published private(set) var signatures: [String: String] = [:]
    @Published private(set) var inboxUnread = 0
    // Why the app is back at sign-in, when the server ended the session
    @Published var notice: String?
    @Published var composeRequest: ComposeRequest?

    private static let lastServerKey = "lastServer"

    var lastServer: String {
        UserDefaults.standard.string(forKey: Self.lastServerKey) ?? ""
    }

    init() {
        if let saved = KeychainStore.load(), let url = URL(string: saved.server) {
            client = makeClient(url, token: saved.token)
            username = saved.username
        }
    }

    private func makeClient(_ url: URL, token: String) -> APIClient {
        APIClient(baseURL: url, token: token, onUnauthorized: { [weak self] in
            Task { @MainActor [weak self] in
                self?.sessionEnded(token: token)
            }
        })
    }

    func signIn(server: String, username: String, password: String, code: String? = nil) async throws {
        let url = try ServerAddress.normalize(server)
        let response = try await APIClient.login(server: url, username: username, password: password, code: code)
        UserDefaults.standard.set(url.absoluteString, forKey: Self.lastServerKey)
        KeychainStore.save(SavedSession(server: url.absoluteString, token: response.token, username: response.user.username))
        self.username = response.user.username
        notice = nil
        client = makeClient(url, token: response.token)
    }

    func signOut() async {
        let old = client
        clear()
        await old?.logout()
    }

    private func clear() {
        KeychainStore.delete()
        client = nil
        me = nil
        inboxes = []
        tags = []
        contacts = []
        signatures = [:]
        inboxUnread = 0
        composeRequest = nil
    }

    // A 401: signed out elsewhere, password changed or account suspended.
    // Only the session that got it ends, not one signed in since.
    private func sessionEnded(token: String) {
        guard client?.token == token else { return }
        clear()
        notice = "Your session ended. Sign in again."
    }

    func refreshAll() async {
        guard let client else { return }
        async let meResult = try? client.me()
        async let inboxResult = try? client.inboxes()
        async let tagResult = try? client.tags()
        async let contactResult = try? client.contacts()
        async let unreadResult = try? client.unreadCount()
        // A server from before signatures answers 404: simply none
        async let signatureResult = try? client.signatures()
        let (m, i, t, c, u) = await (meResult, inboxResult, tagResult, contactResult, unreadResult)
        let s = await signatureResult
        guard self.client?.token == client.token else { return }
        if let m { me = m }
        if let i { inboxes = i }
        if let t { tags = t }
        if let c { contacts = c }
        if let s {
            signatures = Dictionary(s.map { ($0.address.lowercased(), $0.text) }, uniquingKeysWith: { first, _ in first })
        }
        if let u { inboxUnread = u }
    }

    func refreshCounts() async {
        guard let client else { return }
        async let inboxResult = try? client.inboxes()
        async let unreadResult = try? client.unreadCount()
        let (i, u) = await (inboxResult, unreadResult)
        guard self.client?.token == client.token else { return }
        if let i { inboxes = i }
        if let u { inboxUnread = u }
    }

    func added(_ tag: Tag) {
        if !tags.contains(where: { $0.id == tag.id }) {
            tags.append(tag)
            tags.sort { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
        }
    }

    func added(_ contact: Contact) {
        if !contacts.contains(where: { $0.id == contact.id }) {
            contacts.append(contact)
        }
    }

    func isContact(_ address: String) -> Bool {
        let key = address.lowercased()
        return contacts.contains { $0.email.lowercased() == key }
    }

    func tag(_ id: String) -> Tag? {
        tags.first { $0.id == id }
    }

    // Addresses the account can send as: its own, and for admins every inbox
    var sendAddresses: [String] {
        var list = (me?.mailboxes ?? []).map(\.address)
        if me?.user.isAdmin == true {
            list += inboxes.map(\.address).sorted()
        }
        var seen = Set<String>()
        return list.filter { seen.insert($0.lowercased()).inserted }
    }

    func compose(_ kind: ComposeRequest.Kind) {
        composeRequest = ComposeRequest(kind: kind)
    }
}
