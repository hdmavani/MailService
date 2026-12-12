import Foundation

// The JSON maild answers with. Keys are snake_case on the wire and decoded
// with .convertFromSnakeCase. Lists Go leaves empty can arrive as null, so
// they are optional here.

struct User: Codable, Hashable, Sendable {
    let id: String
    let username: String
    let email: String?
    let role: String
    let status: String?

    var isAdmin: Bool { role == "admin" }
}

// An address assigned to an account
struct Mailbox: Codable, Hashable, Sendable {
    let address: String
    let userId: String?
}

struct Me: Codable, Sendable {
    let user: User
    let mailboxes: [Mailbox]?
}

struct LoginResponse: Codable, Sendable {
    let token: String
    let user: User
}

// One address's mailbox with its unread count. userId "" means no one holds it.
struct Inbox: Codable, Hashable, Identifiable, Sendable {
    let address: String
    let domain: String
    let userId: String?
    let username: String?
    let unread: Int

    var id: String { address }
}

// A message as lists show it
struct Email: Codable, Hashable, Identifiable, Sendable {
    let id: String
    let ownerId: String?
    let domain: String?
    let mailbox: String // the address it arrived at, "sent" or "drafts"
    let messageId: String?
    let sender: String
    let recipients: [String]?
    let subject: String
    let receivedAt: String
    let sizeBytes: Int?
    var flags: [String]?
    // The caller's own marks
    var favorite: Bool?
    var tags: [String]?

    func has(_ flag: String) -> Bool { flags?.contains(flag) ?? false }

    mutating func setFlag(_ flag: String, _ on: Bool) {
        var list = flags ?? []
        list.removeAll { $0 == flag }
        if on { list.append(flag) }
        flags = list
    }

    var isRead: Bool { has("read") }
    var isFavorite: Bool { favorite ?? false }
    var date: Date? { DateParsing.parse(receivedAt) }

    // The folder it is in now; the same order of precedence as the
    // dashboard's folderOf and the server's listings
    var folder: Folder {
        if has("deleted") { return .trash }
        if mailbox == "sent" { return .sent }
        if mailbox == "drafts" { return .drafts }
        if has("spam") { return .spam }
        if has("archived") || mailbox == "archive" { return .archive }
        if has("promotion") { return .promotions }
        return .inbox
    }
}

struct EmailList: Codable, Sendable {
    let emails: [Email]?
    let total: Int
}

struct UnreadCount: Codable, Sendable {
    let inbox: Int
}

// A message decoded by maild (GET /api/emails/{id}/content)
struct MessageContent: Codable, Hashable, Sendable {
    let messageId: String?
    let inReplyTo: String?
    let references: String?
    let from: String?
    let replyTo: String?
    let to: String?
    let cc: String?
    let subject: String?
    let date: String?
    let text: String?
    let textFromHtml: Bool?
    let html: String?
    let attachments: [Attachment]?
}

struct Attachment: Codable, Hashable, Identifiable, Sendable {
    let index: Int
    let filename: String
    let contentType: String
    let sizeBytes: Int
    let contentId: String?

    var id: Int { index }
    var displayName: String { filename.isEmpty ? "Attachment \(index + 1)" : filename }
}

struct Tag: Codable, Hashable, Identifiable, Sendable {
    let id: String
    let name: String
    let color: String
}

struct Contact: Codable, Hashable, Identifiable, Sendable {
    let id: String
    let name: String
    let email: String
    let note: String?
}

// The account's signature for one address it sends from (written in the
// dashboard; text is the server's plain-text version of it)
struct Signature: Codable, Sendable {
    let address: String
    let text: String
}

struct SavedDraft: Codable, Sendable {
    let id: String
}
