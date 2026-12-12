import Foundation

// Address lists as they appear in headers and recipient fields:
// "Ann <ann@example.org>, \"Doe, J\" <j@example.org>, bob@example.org"
enum Addresses {
    // The entries of a list, split at commas (or semicolons) outside quotes
    // and angle brackets
    static func split(_ list: String) -> [String] {
        var parts: [String] = []
        var current = ""
        var inQuotes = false
        var inAngle = false
        var escaped = false
        for ch in list {
            if escaped {
                current.append(ch)
                escaped = false
                continue
            }
            if ch == "\\" && inQuotes {
                escaped = true
                current.append(ch)
            } else if ch == "\"" {
                inQuotes.toggle()
                current.append(ch)
            } else if ch == "<" && !inQuotes {
                inAngle = true
                current.append(ch)
            } else if ch == ">" && !inQuotes {
                inAngle = false
                current.append(ch)
            } else if (ch == "," || ch == ";") && !inQuotes && !inAngle {
                parts.append(current)
                current = ""
            } else {
                current.append(ch)
            }
        }
        parts.append(current)
        return parts
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
    }

    // The address of an entry, as written
    static func address(of entry: String) -> String {
        if let open = entry.lastIndex(of: "<"),
           let close = entry.lastIndex(of: ">"),
           open < close {
            return String(entry[entry.index(after: open)..<close]).trimmingCharacters(in: .whitespaces)
        }
        return entry.trimmingCharacters(in: CharacterSet.whitespaces.union(CharacterSet(charactersIn: "\"")))
    }

    // The address, for comparing
    static func key(of entry: String) -> String {
        address(of: entry).lowercased()
    }

    // The display name of an entry, "" when it is a bare address
    static func name(of entry: String) -> String {
        guard let open = entry.lastIndex(of: "<") else { return "" }
        var name = entry[..<open].trimmingCharacters(in: .whitespaces)
        if name.hasPrefix("\"") && name.hasSuffix("\"") && name.count >= 2 {
            name = String(name.dropFirst().dropLast())
            name = name.replacingOccurrences(of: "\\\"", with: "\"").replacingOccurrences(of: "\\\\", with: "\\")
        }
        return name
    }

    // The name, or the address when there is none
    static func display(_ entry: String) -> String {
        let name = name(of: entry)
        return name.isEmpty ? address(of: entry) : name
    }

    // A list written back with ", " between entries, without empty ones
    static func clean(_ list: String) -> String {
        split(list).joined(separator: ", ")
    }

    // A contact as To, Cc or Bcc write it: the bare address, or
    // `Name <address>`, quoting a name with characters that mean something in
    // an address list (the dashboard's formatRecipient)
    static func format(name: String, email: String) -> String {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return email }
        let special = CharacterSet(charactersIn: "()<>[]:;@\\,.\"")
        if trimmed.rangeOfCharacter(from: special) == nil {
            return "\(trimmed) <\(email)>"
        }
        let escaped = trimmed
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
        return "\"\(escaped)\" <\(email)>"
    }
}
