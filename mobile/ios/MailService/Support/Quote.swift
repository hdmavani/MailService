import Foundation

// Building replies and forwards, and turning the plain-text body into the
// HTML the send endpoint takes
enum Quote {
    static func escapeHTML(_ text: String) -> String {
        text
            .replacingOccurrences(of: "&", with: "&amp;")
            .replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;")
            .replacingOccurrences(of: "\"", with: "&quot;")
            .replacingOccurrences(of: "'", with: "&#39;")
    }

    // Escaped, line breaks kept
    static func html(fromText text: String) -> String {
        let normalized = text.replacingOccurrences(of: "\r\n", with: "\n")
        let lines = escapeHTML(normalized).replacingOccurrences(of: "\n", with: "<br>\n")
        return "<div>\(lines)</div>"
    }

    static func replySubject(_ subject: String) -> String {
        prefixed(subject, "Re:", alsoAccepting: [])
    }

    static func forwardSubject(_ subject: String) -> String {
        prefixed(subject, "Fwd:", alsoAccepting: ["Fw:"])
    }

    private static func prefixed(_ subject: String, _ prefix: String, alsoAccepting others: [String]) -> String {
        let trimmed = subject.trimmingCharacters(in: .whitespaces)
        for p in [prefix] + others where trimmed.lowercased().hasPrefix(p.lowercased()) {
            return trimmed
        }
        return trimmed.isEmpty ? prefix : "\(prefix) \(trimmed)"
    }

    // The original, each line marked with "> ", under who wrote it and when
    static func replyBody(_ content: MessageContent, date: Date?) -> String {
        let from = content.from ?? "the sender"
        let header: String
        if let date {
            header = "On \(date.formatted(date: .abbreviated, time: .shortened)), \(from) wrote:"
        } else {
            header = "\(from) wrote:"
        }
        let text = (content.text ?? "").replacingOccurrences(of: "\r\n", with: "\n")
        let quoted = text
            .split(separator: "\n", omittingEmptySubsequences: false)
            .map { $0.isEmpty ? ">" : "> \($0)" }
            .joined(separator: "\n")
        return "\n\n\(header)\n\(quoted)"
    }

    static func forwardBody(_ content: MessageContent, date: Date?) -> String {
        var lines = ["", "", "---------- Forwarded message ----------"]
        lines.append("From: \(content.from ?? "")")
        if let date {
            lines.append("Date: \(date.formatted(date: .abbreviated, time: .shortened))")
        }
        lines.append("Subject: \(content.subject ?? "")")
        if let to = content.to, !to.isEmpty { lines.append("To: \(to)") }
        if let cc = content.cc, !cc.isEmpty { lines.append("Cc: \(cc)") }
        lines.append("")
        lines.append(content.text ?? "")
        return lines.joined(separator: "\n")
    }

    // The Message-IDs (<id@host>) in a header such as References
    static func messageIDs(_ header: String?) -> [String] {
        guard let header, let re = try? NSRegularExpression(pattern: #"<[^<>\s]+@[^<>\s]+>"#) else { return [] }
        let range = NSRange(header.startIndex..., in: header)
        return re.matches(in: header, range: range).compactMap { match in
            Range(match.range, in: header).map { String(header[$0]) }
        }
    }

    // The thread a reply continues: the original's references and its own ID
    static func references(for content: MessageContent) -> [String] {
        var refs = messageIDs(content.references)
        for id in messageIDs(content.messageId) where !refs.contains(id) {
            refs.append(id)
        }
        return refs
    }

    // Who a reply goes to. Reply all adds everyone else the original went to,
    // except the account's own addresses.
    static func replyRecipients(_ content: MessageContent, own: Set<String>, all: Bool) -> (to: String, cc: String) {
        let replyTo = content.replyTo ?? ""
        var to = Addresses.split(replyTo.isEmpty ? (content.from ?? "") : replyTo)
        // Answering your own message (from Sent): write to its recipients again
        if !to.isEmpty && to.allSatisfy({ own.contains(Addresses.key(of: $0)) }) {
            to = Addresses.split(content.to ?? "")
        }
        guard all else { return (to.joined(separator: ", "), "") }

        var seen = Set(to.map { Addresses.key(of: $0) })
        seen.formUnion(own)
        var cc: [String] = []
        for entry in Addresses.split(content.to ?? "") + Addresses.split(content.cc ?? "") {
            let key = Addresses.key(of: entry)
            if key.isEmpty || seen.contains(key) { continue }
            seen.insert(key)
            cc.append(entry)
        }
        return (to.joined(separator: ", "), cc.joined(separator: ", "))
    }
}
