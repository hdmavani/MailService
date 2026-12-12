import SwiftUI

enum Folder: String, CaseIterable, Identifiable, Sendable {
    case inbox, sent, drafts, archive, promotions, spam, trash

    var id: String { rawValue }

    var title: String {
        switch self {
        case .inbox: return "Inbox"
        case .sent: return "Sent"
        case .drafts: return "Drafts"
        case .archive: return "Archive"
        case .promotions: return "Promotions"
        case .spam: return "Spam"
        case .trash: return "Trash"
        }
    }

    var icon: String {
        switch self {
        case .inbox: return "tray"
        case .sent: return "paperplane"
        case .drafts: return "doc"
        case .archive: return "archivebox"
        case .promotions: return "megaphone"
        case .spam: return "xmark.bin"
        case .trash: return "trash"
        }
    }
}

// What a mailbox screen lists
enum MailScope: Hashable, Sendable {
    case folder(Folder)
    case favorites
    case inbox(String) // one address's inbox
    case tag(String) // one of the account's tags, by ID
}

// The nine tag colors the dashboard offers
enum TagColor {
    static let names = ["gray", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink"]

    static func color(_ name: String) -> Color {
        switch name {
        case "red": return .red
        case "orange": return .orange
        case "yellow": return .yellow
        case "green": return .green
        case "teal": return .teal
        case "blue": return .blue
        case "purple": return .purple
        case "pink": return .pink
        default: return .gray
        }
    }
}

enum DateParsing {
    private static let formatter: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    // RFC 3339 as Go writes it, with or without fractional seconds
    static func parse(_ value: String) -> Date? {
        let plain = value.replacingOccurrences(of: #"\.\d+"#, with: "", options: .regularExpression)
        return formatter.date(from: plain)
    }

    // Time today, day and month this year, else the date
    static func short(_ date: Date) -> String {
        let calendar = Calendar.current
        if calendar.isDateInToday(date) {
            return date.formatted(date: .omitted, time: .shortened)
        }
        if calendar.isDate(date, equalTo: Date(), toGranularity: .year) {
            return date.formatted(.dateTime.month(.abbreviated).day())
        }
        return date.formatted(date: .numeric, time: .omitted)
    }
}

enum ByteSize {
    static func text(_ bytes: Int) -> String {
        ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .file)
    }
}
