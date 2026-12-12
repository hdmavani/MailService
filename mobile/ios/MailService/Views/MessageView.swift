import QuickLook
import SwiftUI

struct MessageView: View {
    let email: Email
    let onClose: () -> Void
    @EnvironmentObject private var session: AppSession
    @EnvironmentObject private var mailbox: MailboxModel

    @State private var content: MessageContent?
    @State private var loadError: String?
    @State private var inlineImages: [String: String] = [:] // Content-ID → data: URI
    @State private var bodyHTML: String?
    @State private var remoteImages = false
    @State private var showImages = false
    @State private var askImages = false
    @State private var showDetails = false
    @State private var link: LinkCheck?
    @State private var showTags = false
    @State private var confirmDelete = false
    @State private var preview: URL?
    @State private var downloading: Int?
    @State private var notice: String?

    // Inline images embedded in the body at most, each and in all
    private static let maxInlineImage = 5 << 20
    private static let maxInlineTotal = 15 << 20

    private var folder: Folder { email.folder }
    private var fromText: String { content?.from ?? email.sender }
    private var subjectText: String {
        let subject = content?.subject ?? email.subject
        return subject.isEmpty ? "(no subject)" : subject
    }

    // Attachments to list: not the images already shown inside the body
    private var listedAttachments: [Attachment] {
        (content?.attachments ?? []).filter { a in
            guard let cid = a.contentId, !cid.isEmpty else { return true }
            return inlineImages[cid] == nil
        }
    }

    private var noticeShown: Binding<Bool> {
        Binding(get: { notice != nil }, set: { if !$0 { notice = nil } })
    }

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            messageBody
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .navigationTitle("")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { messageToolbar }
        .task { await load() }
        .sheet(item: $link) { check in
            LinkSheet(check: check)
        }
        .sheet(isPresented: $showTags) {
            TagsSheet(email: email)
                .environmentObject(session)
                .environmentObject(mailbox)
        }
        .quickLookPreview($preview)
        .confirmationDialog("Show images?", isPresented: $askImages, titleVisibility: .visible) {
            Button("Show images") {
                showImages = true
                rebuild()
            }
        } message: {
            Text("Images are loaded from the sender's servers. That tells them you opened this message, and when.")
        }
        .confirmationDialog("Delete this message forever?", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete forever", role: .destructive) { run(.deleteForever) }
        } message: {
            Text("It can't be recovered.")
        }
        .alert(notice ?? "", isPresented: noticeShown) {
            Button("OK", role: .cancel) {}
        }
    }

    // MARK: Header

    private var header: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(subjectText)
                .font(.title3.weight(.semibold))
                .textSelection(.enabled)
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(Addresses.display(fromText))
                        .font(.subheadline.weight(.semibold))
                    Text(Addresses.address(of: fromText))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                .textSelection(.enabled)
                Spacer()
                if let date = email.date {
                    Text(date.formatted(date: .abbreviated, time: .shortened))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            if let to = content?.to, !to.isEmpty {
                headerLine("To", to)
            }
            if let cc = content?.cc, !cc.isEmpty {
                headerLine("Cc", cc)
            }
            if showDetails, let replyTo = content?.replyTo, !replyTo.isEmpty {
                headerLine("Reply-To", replyTo)
            }

            let tags = (email.tags ?? []).compactMap { session.tag($0) }
            if !tags.isEmpty {
                HStack(spacing: 6) {
                    ForEach(tags) { TagChip(tag: $0) }
                }
            }

            if !listedAttachments.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(listedAttachments) { attachment in
                            attachmentButton(attachment)
                        }
                    }
                }
            }

            if remoteImages && !showImages {
                Button {
                    askImages = true
                } label: {
                    Label("Images are hidden to protect your privacy. Show images…", systemImage: "photo")
                        .font(.caption)
                }
                .buttonStyle(.borderless)
            }
        }
        .padding(.horizontal)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func headerLine(_ label: String, _ value: String) -> some View {
        (Text(label + "  ").foregroundColor(.secondary) + Text(value))
            .font(.caption)
            .lineLimit(showDetails ? nil : 1)
            .textSelection(.enabled)
            .onTapGesture { showDetails.toggle() }
    }

    private func attachmentButton(_ attachment: Attachment) -> some View {
        Button {
            open(attachment)
        } label: {
            HStack(spacing: 6) {
                if downloading == attachment.index {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: "paperclip")
                }
                Text(attachment.displayName)
                    .lineLimit(1)
                Text(ByteSize.text(attachment.sizeBytes))
                    .foregroundStyle(.secondary)
            }
            .font(.caption)
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(Capsule().fill(Color(uiColor: .secondarySystemBackground)))
        }
        .buttonStyle(.plain)
        .disabled(downloading != nil)
    }

    // MARK: Body

    @ViewBuilder
    private var messageBody: some View {
        if let bodyHTML {
            MessageWebView(html: bodyHTML, allowImages: showImages, onLink: handleLink)
        } else if let content {
            ScrollView {
                Text(Linkify.attributed(content.text ?? ""))
                    .font(.body)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding()
            }
            .environment(\.openURL, OpenURLAction { url in
                handleLink(url)
                return .handled
            })
        } else if let loadError {
            ContentUnavailableView {
                Label("Couldn't open this message", systemImage: "exclamationmark.triangle")
            } description: {
                Text(loadError)
            } actions: {
                Button("Try again") {
                    self.loadError = nil
                    Task { await load() }
                }
            }
        } else {
            ProgressView()
        }
    }

    // MARK: Toolbar

    @ToolbarContentBuilder
    private var messageToolbar: some ToolbarContent {
        ToolbarItemGroup(placement: .topBarTrailing) {
            Button {
                run(.favorite(!email.isFavorite))
            } label: {
                Label(email.isFavorite ? "Remove from favorites" : "Add to favorites",
                      systemImage: email.isFavorite ? "star.fill" : "star")
            }
            moreMenu
        }
        ToolbarItemGroup(placement: .bottomBar) {
            if folder == .trash {
                Button(role: .destructive) {
                    confirmDelete = true
                } label: {
                    Label("Delete forever", systemImage: "trash.slash")
                }
                Spacer()
                Button {
                    run(.restore)
                } label: {
                    Label("Restore", systemImage: "arrow.uturn.backward")
                }
            } else {
                Button(role: .destructive) {
                    run(.trash)
                } label: {
                    Label("Trash", systemImage: "trash")
                }
                Spacer()
                if folder == .archive || folder == .spam || folder == .promotions {
                    Button {
                        run(.toInbox)
                    } label: {
                        Label("Move to inbox", systemImage: "tray.and.arrow.down")
                    }
                } else if folder == .inbox {
                    Button {
                        run(.archive)
                    } label: {
                        Label("Archive", systemImage: "archivebox")
                    }
                }
            }
            Spacer()
            replyMenu
        }
    }

    private var replyMenu: some View {
        Menu {
            Button {
                reply(all: false)
            } label: {
                Label("Reply", systemImage: "arrowshape.turn.up.left")
            }
            Button {
                reply(all: true)
            } label: {
                Label("Reply all", systemImage: "arrowshape.turn.up.left.2")
            }
            Button {
                forward()
            } label: {
                Label("Forward", systemImage: "arrowshape.turn.up.right")
            }
        } label: {
            Label("Reply", systemImage: "arrowshape.turn.up.left")
        } primaryAction: {
            reply(all: false)
        }
        .disabled(content == nil)
    }

    private var moreMenu: some View {
        Menu {
            Button {
                run(.read(false))
                onClose()
            } label: {
                Label("Mark as unread", systemImage: "envelope.badge")
            }
            if folder == .spam {
                Button {
                    run(.toInbox)
                } label: {
                    Label("Not spam", systemImage: "checkmark.shield")
                }
            } else if folder != .sent && folder != .drafts && folder != .trash {
                Button {
                    run(.spam)
                } label: {
                    Label("Spam", systemImage: "xmark.bin")
                }
            }
            Button {
                showTags = true
            } label: {
                Label("Tags", systemImage: "tag")
            }
            let sender = Addresses.address(of: fromText)
            if session.isContact(sender) {
                Label("Sender is in your contacts", systemImage: "person.crop.circle.badge.checkmark")
            } else if !sender.isEmpty {
                Button {
                    saveSender()
                } label: {
                    Label("Save sender to contacts", systemImage: "person.crop.circle.badge.plus")
                }
            }
            if remoteImages && !showImages {
                Button {
                    askImages = true
                } label: {
                    Label("Show images", systemImage: "photo")
                }
            }
        } label: {
            Label("More", systemImage: "ellipsis.circle")
        }
    }

    // MARK: Actions

    private func load() async {
        guard let client = session.client else { return }
        do {
            let loaded = try await client.content(email.id)
            if let html = loaded.html, !html.isEmpty {
                inlineImages = await fetchInlineImages(loaded, html: html, client: client)
                remoteImages = HTMLHardener.hasRemoteImages(html)
            }
            content = loaded
            rebuild()
        } catch is CancellationError {
            return
        } catch {
            loadError = error.localizedDescription
            return
        }
        if !email.isRead {
            if await mailbox.perform(.read(true), on: email, client: client) != nil {
                await session.refreshCounts()
            }
        }
    }

    private func rebuild() {
        guard let html = content?.html, !html.isEmpty else {
            bodyHTML = nil
            return
        }
        bodyHTML = HTMLHardener.harden(html, inlineImages: inlineImages, allowRemoteImages: showImages)
    }

    // Images the body shows by Content-ID, fetched through the API and
    // embedded, so the web view never needs the network for them
    private func fetchInlineImages(_ content: MessageContent, html: String, client: APIClient) async -> [String: String] {
        let lowered = html.lowercased()
        var result: [String: String] = [:]
        var total = 0
        for attachment in content.attachments ?? [] {
            guard let cid = attachment.contentId, !cid.isEmpty,
                  attachment.contentType.lowercased().hasPrefix("image/"),
                  attachment.sizeBytes <= Self.maxInlineImage,
                  total + attachment.sizeBytes <= Self.maxInlineTotal,
                  lowered.contains("cid:" + cid.lowercased()) else {
                continue
            }
            guard let data = try? await client.attachment(email.id, index: attachment.index) else { continue }
            total += data.count
            result[cid] = "data:\(attachment.contentType.lowercased());base64,\(data.base64EncodedString())"
        }
        return result
    }

    private func run(_ action: MailAction) {
        guard let client = session.client else { return }
        let current = email
        Task {
            guard let updated = await mailbox.perform(action, on: current, client: client) else { return }
            await session.refreshCounts()
            if case .deleteForever = action {
                onClose()
            } else if mailbox.email(updated.id) == nil {
                onClose()
            }
        }
    }

    private func reply(all: Bool) {
        guard let content else { return }
        session.compose(.reply(email, content, all: all))
    }

    private func forward() {
        guard let content else { return }
        session.compose(.forward(email, content))
    }

    private func open(_ attachment: Attachment) {
        guard let client = session.client else { return }
        downloading = attachment.index
        let id = email.id
        Task {
            do {
                let data = try await client.attachment(id, index: attachment.index)
                preview = try AttachmentFiles.write(data, emailID: id, attachment: attachment)
            } catch is CancellationError {
            } catch {
                notice = error.localizedDescription
            }
            downloading = nil
        }
    }

    private func saveSender() {
        guard let client = session.client else { return }
        let address = Addresses.address(of: fromText)
        let name = Addresses.name(of: fromText)
        Task {
            do {
                let contact = try await client.createContact(name: name, email: address)
                session.added(contact)
                notice = "Saved \(address) to your contacts."
            } catch {
                notice = error.localizedDescription
            }
        }
    }

    private func handleLink(_ url: URL) {
        if url.scheme?.lowercased() == "mailto" {
            let raw = String(url.absoluteString.dropFirst("mailto:".count))
            let address = raw.split(separator: "?", maxSplits: 1).first.map(String.init) ?? ""
            session.compose(.new(to: address.removingPercentEncoding ?? address))
            return
        }
        if let check = LinkCheck.check(url) {
            link = check
        }
    }
}
