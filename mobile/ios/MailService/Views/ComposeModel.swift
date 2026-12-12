import Foundation
import UniformTypeIdentifiers

struct ComposeAttachment: Identifiable {
    let id = UUID()
    let filename: String
    let contentType: String
    let data: Data
}

// A message being written: a new one, a reply, a forward or a draft
// continued. The body is plain text and goes out as HTML.
@MainActor
final class ComposeModel: ObservableObject {
    @Published var from = "" {
        didSet {
            if signing && from != oldValue { applySignature(for: from) }
        }
    }
    @Published var to = ""
    @Published var cc = ""
    @Published var bcc = ""
    @Published var showCcBcc = false
    @Published var subject = ""
    @Published var body = ""
    @Published var attachments: [ComposeAttachment] = []
    @Published private(set) var busy = false
    @Published private(set) var loading = false
    @Published var errorText: String?
    @Published var notice: String?
    @Published private(set) var title = "New message"

    // Threading of a reply, kept in drafts too
    private var inReplyTo = ""
    private var references: [String] = []
    // The saved draft this message replaces: moved to Trash once it is sent
    // or saved again
    private var draftID: String?
    private var prepared = false
    // What the fields held when Compose opened, to tell whether anything
    // was written
    private var startingText = ""

    // The signature for the From address goes above any quoted text, and
    // is swapped when From changes, unless it was edited. A continued draft
    // keeps its own text.
    private var signatureFor: (String) -> String? = { _ in nil }
    private var signature: String?
    private var quote = "" // the reply or forward text it goes above
    private var signing = false

    static func signatureBlock(_ text: String?) -> String {
        let trimmed = (text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? "" : "\n\n-- \n" + trimmed
    }

    func applySignature(for address: String) {
        guard draftID == nil else { return }
        let next = signatureFor(address.lowercased())
        let old = Self.signatureBlock(signature)
        let new = Self.signatureBlock(next)
        if !old.isEmpty {
            guard let range = body.range(of: old) else { return } // edited: leave it
            body.replaceSubrange(range, with: new)
        } else if !new.isEmpty {
            if !quote.isEmpty, let range = body.range(of: quote) {
                body.insert(contentsOf: new, at: range.lowerBound)
            } else {
                body += new
            }
        }
        signature = next
    }

    private func startSigning(_ session: AppSession) {
        let signatures = session.signatures
        signatureFor = { signatures[$0] }
        quote = body
        applySignature(for: from)
        signing = true
    }

    static let maxAttachmentBytes = 25 << 20

    var attachmentBytes: Int { attachments.reduce(0) { $0 + $1.data.count } }

    var hasChanges: Bool { snapshot != startingText || !attachments.isEmpty && draftID == nil }

    private var snapshot: String { [to, cc, bcc, subject, body].joined(separator: "\u{1}") }

    func prepare(_ request: ComposeRequest, session: AppSession) async {
        guard !prepared else { return }
        prepared = true
        let addresses = session.sendAddresses
        from = addresses.first ?? ""
        let own = Set(addresses.map { $0.lowercased() })

        switch request.kind {
        case .new(let to):
            self.to = to

        case .reply(let email, let content, let all):
            title = all ? "Reply all" : "Reply"
            let recipients = Quote.replyRecipients(content, own: own, all: all)
            to = recipients.to
            cc = recipients.cc
            showCcBcc = !cc.isEmpty
            subject = Quote.replySubject(content.subject ?? email.subject)
            body = Quote.replyBody(content, date: email.date)
            inReplyTo = Quote.messageIDs(content.messageId).first ?? ""
            references = Quote.references(for: content)
            from = replyFrom(email, content, addresses) ?? from

        case .forward(let email, let content):
            title = "Forward"
            subject = Quote.forwardSubject(content.subject ?? email.subject)
            body = Quote.forwardBody(content, date: email.date)
            from = replyFrom(email, content, addresses) ?? from
            startSigning(session)
            startingText = snapshot
            await attachOriginal(email, content, session: session)
            return

        case .draft(let email):
            title = "Draft"
            draftID = email.id
            guard let client = session.client else { break }
            loading = true
            do {
                let content = try await client.content(email.id)
                to = content.to ?? ""
                cc = content.cc ?? ""
                showCcBcc = !cc.isEmpty
                subject = content.subject ?? ""
                body = content.text ?? ""
                inReplyTo = Quote.messageIDs(content.inReplyTo).first ?? ""
                references = Quote.messageIDs(content.references)
                let sender = Addresses.key(of: content.from ?? "")
                if let match = addresses.first(where: { $0.lowercased() == sender }) {
                    from = match
                }
            } catch {
                errorText = error.localizedDescription
            }
            loading = false
        }
        startSigning(session)
        startingText = snapshot
    }

    // A reply goes out from the address the original came to
    private func replyFrom(_ email: Email, _ content: MessageContent, _ addresses: [String]) -> String? {
        var candidates = [email.mailbox]
        candidates += Addresses.split(content.to ?? "").map { Addresses.address(of: $0) }
        candidates += Addresses.split(content.cc ?? "").map { Addresses.address(of: $0) }
        for candidate in candidates {
            if let match = addresses.first(where: { $0.lowercased() == candidate.lowercased() }) {
                return match
            }
        }
        return nil
    }

    // A forward carries the original's attachments, as far as they fit
    private func attachOriginal(_ email: Email, _ content: MessageContent, session: AppSession) async {
        guard let client = session.client, let originals = content.attachments, !originals.isEmpty else { return }
        loading = true
        var skipped: [String] = []
        for original in originals {
            if attachmentBytes + original.sizeBytes > Self.maxAttachmentBytes {
                skipped.append(original.displayName)
                continue
            }
            do {
                let data = try await client.attachment(email.id, index: original.index)
                attachments.append(ComposeAttachment(filename: original.displayName, contentType: original.contentType, data: data))
            } catch {
                skipped.append(original.displayName)
            }
        }
        loading = false
        if !skipped.isEmpty {
            notice = "Not attached (over 25 MB in all, or couldn't be fetched): " + skipped.joined(separator: ", ")
        }
    }

    func addFiles(_ urls: [URL]) {
        for url in urls {
            let scoped = url.startAccessingSecurityScopedResource()
            defer {
                if scoped { url.stopAccessingSecurityScopedResource() }
            }
            let size = (try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0
            if attachmentBytes + size > Self.maxAttachmentBytes {
                errorText = "Attachments are limited to 25 MB per message."
                continue
            }
            do {
                let data = try Data(contentsOf: url)
                if attachmentBytes + data.count > Self.maxAttachmentBytes {
                    errorText = "Attachments are limited to 25 MB per message."
                    continue
                }
                let type = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "application/octet-stream"
                attachments.append(ComposeAttachment(filename: url.lastPathComponent, contentType: type, data: data))
            } catch {
                errorText = "Couldn't read \(url.lastPathComponent)."
            }
        }
    }

    func removeAttachments(at offsets: IndexSet) {
        attachments.remove(atOffsets: offsets)
    }

    private func check() -> Bool {
        if from.isEmpty {
            errorText = "You have no address that can send yet. Ask an admin to assign you one."
            return false
        }
        if Addresses.split(to).isEmpty && Addresses.split(cc).isEmpty && Addresses.split(bcc).isEmpty {
            errorText = "Add at least one recipient."
            return false
        }
        return true
    }

    private func envelope() -> MultipartForm {
        var form = MultipartForm()
        form.add("from", from)
        form.add("to", Addresses.clean(to))
        let ccList = Addresses.clean(cc)
        if !ccList.isEmpty { form.add("cc", ccList) }
        let bccList = Addresses.clean(bcc)
        if !bccList.isEmpty { form.add("bcc", bccList) }
        // A subject is one header line
        let oneLine = subject.replacingOccurrences(of: "\r", with: " ").replacingOccurrences(of: "\n", with: " ")
        form.add("subject", oneLine)
        form.add("body", Quote.html(fromText: body))
        if !inReplyTo.isEmpty { form.add("in_reply_to", inReplyTo) }
        if !references.isEmpty,
           let json = try? JSONSerialization.data(withJSONObject: references),
           let text = String(data: json, encoding: .utf8) {
            form.add("references", text)
        }
        return form
    }

    func send(session: AppSession) async -> Bool {
        guard let client = session.client, !busy else { return false }
        errorText = nil
        guard check() else { return false }
        busy = true
        defer { busy = false }
        var form = envelope()
        for attachment in attachments {
            form.addFile("attachments", filename: attachment.filename, contentType: attachment.contentType, data: attachment.data)
        }
        do {
            try await client.sendMail(form)
        } catch {
            errorText = error.localizedDescription
            return false
        }
        // A sent draft is done with; it stays recoverable in Trash
        if let draftID {
            try? await client.trash(draftID)
        }
        return true
    }

    func saveDraft(session: AppSession) async -> Bool {
        guard let client = session.client, !busy else { return false }
        errorText = nil
        if from.isEmpty {
            errorText = "You have no address that can send yet. Ask an admin to assign you one."
            return false
        }
        busy = true
        defer { busy = false }
        do {
            let saved = try await client.saveDraft(envelope())
            if let old = draftID, old != saved.id {
                try? await client.trash(old)
            }
            draftID = saved.id
            startingText = snapshot
            return true
        } catch {
            errorText = error.localizedDescription
            return false
        }
    }
}
