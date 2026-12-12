import Foundation

// Attachments are written to the app's caches, protected while the device is
// locked, and handed to the system's viewer
enum AttachmentFiles {
    static func write(_ data: Data, emailID: String, attachment: Attachment) throws -> URL {
        let caches = try FileManager.default.url(for: .cachesDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
        let folderName = safeName(emailID, fallback: "message") + "-\(attachment.index)"
        let folder = caches.appendingPathComponent("Attachments", isDirectory: true)
            .appendingPathComponent(folderName, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let file = folder.appendingPathComponent(safeName(attachment.filename, fallback: "attachment-\(attachment.index + 1)"))
        try? FileManager.default.removeItem(at: file)
        try data.write(to: file, options: [.atomic, .completeFileProtection])
        return file
    }

    // A file name without path separators, control characters or leading dots
    static func safeName(_ name: String, fallback: String) -> String {
        let cleaned = String(name.unicodeScalars.map { scalar -> Character in
            if scalar == "/" || scalar == "\\" || scalar == ":" || CharacterSet.controlCharacters.contains(scalar) {
                return "_"
            }
            return Character(scalar)
        })
        let trimmed = cleaned.trimmingCharacters(in: CharacterSet(charactersIn: ". ").union(.whitespaces))
        if trimmed.isEmpty { return fallback }
        return String(trimmed.prefix(120))
    }
}
