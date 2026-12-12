import Foundation

// Something done to a message
enum MailAction {
    case read(Bool)
    case favorite(Bool)
    case archive
    case restore
    case spam
    case promotion
    case toInbox
    case trash
    case deleteForever
}

// The messages one mailbox screen lists, loaded 50 at a time. The reader
// and Compose change them through here, so the list stays in step.
@MainActor
final class MailboxModel: ObservableObject {
    @Published private(set) var emails: [Email] = []
    @Published private(set) var total = 0
    @Published private(set) var loading = false
    @Published private(set) var loadError: String?
    @Published var actionError: String?
    @Published var search = ""
    private(set) var scope: MailScope = .folder(.inbox)
    private var generation = 0

    static let pageSize = 50

    var canLoadMore: Bool { emails.count < total }

    func load(_ client: APIClient, scope: MailScope) async {
        if scope != self.scope {
            self.scope = scope
            emails = []
            total = 0
        }
        generation += 1
        let gen = generation
        loading = true
        do {
            let page = try await client.emails(scope: scope, search: search, offset: 0, limit: Self.pageSize)
            guard gen == generation else { return }
            emails = page.emails ?? []
            total = page.total
            loadError = nil
        } catch is CancellationError {
        } catch {
            if gen == generation { loadError = error.localizedDescription }
        }
        if gen == generation { loading = false }
    }

    func reload(_ client: APIClient) async {
        await load(client, scope: scope)
    }

    func loadMore(_ client: APIClient) async {
        guard !loading, canLoadMore else { return }
        let gen = generation
        loading = true
        do {
            let page = try await client.emails(scope: scope, search: search, offset: emails.count, limit: Self.pageSize)
            guard gen == generation else { return }
            let known = Set(emails.map(\.id))
            emails += (page.emails ?? []).filter { !known.contains($0.id) }
            total = page.total
        } catch is CancellationError {
        } catch {
            if gen == generation { actionError = error.localizedDescription }
        }
        if gen == generation { loading = false }
    }

    func email(_ id: String) -> Email? {
        emails.first { $0.id == id }
    }

    // Whether this screen lists the message as it is now
    func belongs(_ email: Email) -> Bool {
        let folder = email.folder
        switch scope {
        case .folder(let f):
            return folder == f
        case .favorites:
            return email.isFavorite && folder != .trash
        case .inbox(let address):
            return folder == .inbox && email.mailbox.lowercased() == address.lowercased()
        case .tag(let id):
            return (email.tags ?? []).contains(id) && folder != .trash
        }
    }

    // Puts a changed message in place, or takes it off when it left
    func update(_ email: Email) {
        guard let index = emails.firstIndex(where: { $0.id == email.id }) else { return }
        if belongs(email) {
            emails[index] = email
        } else {
            emails.remove(at: index)
            total = max(0, total - 1)
        }
    }

    func remove(_ id: String) {
        guard let index = emails.firstIndex(where: { $0.id == id }) else { return }
        emails.remove(at: index)
        total = max(0, total - 1)
    }

    func setTags(_ id: String, _ tags: [String]) {
        guard var email = self.email(id) else { return }
        email.tags = tags
        update(email)
    }

    // Does it on the server, then here. Returns the message as it is now,
    // or nil when it failed (the error is in actionError).
    @discardableResult
    func perform(_ action: MailAction, on email: Email, client: APIClient) async -> Email? {
        do {
            switch action {
            case .read(let on): try await client.setRead(email.id, on)
            case .favorite(let on): try await client.setFavorite(email.id, on)
            case .archive: try await client.move(email.id, to: "archive")
            case .restore: try await client.move(email.id, to: "restore")
            case .spam: try await client.move(email.id, to: "spam")
            case .promotion: try await client.move(email.id, to: "promotion")
            case .toInbox: try await client.move(email.id, to: "inbox")
            case .trash: try await client.trash(email.id)
            case .deleteForever: try await client.deleteForever(email.id)
            }
        } catch is CancellationError {
            return nil
        } catch {
            actionError = error.localizedDescription
            return nil
        }

        var updated = email
        switch action {
        case .read(let on):
            updated.setFlag("read", on)
        case .favorite(let on):
            updated.favorite = on
        case .archive:
            updated.setFlag("archived", true)
            updated.setFlag("spam", false)
            updated.setFlag("promotion", false)
        case .restore:
            updated.setFlag("deleted", false)
        case .spam:
            updated.setFlag("spam", true)
            updated.setFlag("promotion", false)
        case .promotion:
            updated.setFlag("promotion", true)
            updated.setFlag("spam", false)
            updated.setFlag("archived", false)
        case .toInbox:
            updated.setFlag("spam", false)
            updated.setFlag("promotion", false)
            updated.setFlag("archived", false)
        case .trash:
            updated.setFlag("deleted", true)
        case .deleteForever:
            remove(email.id)
            return updated
        }
        update(updated)
        return updated
    }
}
