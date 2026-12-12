import SwiftUI

struct MailboxListView: View {
    let scope: MailScope
    @Binding var selection: String?
    @EnvironmentObject private var session: AppSession
    @EnvironmentObject private var model: MailboxModel
    @State private var pendingDelete: Email?

    private var title: String {
        switch scope {
        case .folder(let folder): return folder.title
        case .favorites: return "Favorites"
        case .inbox(let address): return address
        case .tag(let id): return session.tag(id)?.name ?? "Tag"
        }
    }

    // Screens that gather mail from several folders say where each one is
    private var showsFolder: Bool {
        switch scope {
        case .favorites, .tag: return true
        default: return false
        }
    }

    private var deleteShown: Binding<Bool> {
        Binding(get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } })
    }

    var body: some View {
        List(selection: $selection) {
            ForEach(model.emails) { email in
                EmailRow(email: email, showsFolder: showsFolder) {
                    run(.favorite(!email.isFavorite), on: email)
                }
                .tag(email.id)
                .swipeActions(edge: .leading) {
                    Button {
                        run(.read(!email.isRead), on: email)
                    } label: {
                        Label(email.isRead ? "Unread" : "Read", systemImage: email.isRead ? "envelope.badge" : "envelope.open")
                    }
                    .tint(.blue)
                }
                .swipeActions(edge: .trailing) {
                    trailingActions(email)
                }
                .onAppear {
                    if email.id == model.emails.last?.id {
                        loadMore()
                    }
                }
            }
            if model.loading && !model.emails.isEmpty {
                HStack {
                    Spacer()
                    ProgressView()
                    Spacer()
                }
                .listRowSeparator(.hidden)
            }
        }
        .listStyle(.plain)
        .overlay {
            if model.emails.isEmpty {
                if model.loading {
                    ProgressView()
                } else if let error = model.loadError {
                    ContentUnavailableView {
                        Label("Couldn't load mail", systemImage: "exclamationmark.triangle")
                    } description: {
                        Text(error)
                    } actions: {
                        Button("Try again") { reload() }
                    }
                } else if !model.search.isEmpty {
                    ContentUnavailableView.search(text: model.search)
                } else {
                    ContentUnavailableView("No messages", systemImage: "tray")
                }
            }
        }
        .navigationTitle(title)
        .searchable(text: $model.search, prompt: "Search mail")
        .onSubmit(of: .search) { reload() }
        .onChange(of: model.search) {
            if model.search.isEmpty { reload() }
        }
        .refreshable {
            guard let client = session.client else { return }
            await model.load(client, scope: scope)
            await session.refreshCounts()
        }
        .task(id: scope) {
            guard let client = session.client else { return }
            await model.load(client, scope: scope)
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button {
                    session.compose(.new(to: ""))
                } label: {
                    Label("New message", systemImage: "square.and.pencil")
                }
            }
        }
        .confirmationDialog("Delete this message forever?", isPresented: deleteShown, titleVisibility: .visible) {
            Button("Delete forever", role: .destructive) {
                if let email = pendingDelete {
                    run(.deleteForever, on: email)
                }
                pendingDelete = nil
            }
        } message: {
            Text("It can't be recovered.")
        }
    }

    @ViewBuilder
    private func trailingActions(_ email: Email) -> some View {
        if email.folder == .trash {
            Button(role: .destructive) {
                pendingDelete = email
            } label: {
                Label("Delete", systemImage: "trash.slash")
            }
            Button {
                run(.restore, on: email)
            } label: {
                Label("Restore", systemImage: "arrow.uturn.backward")
            }
            .tint(.green)
        } else {
            Button(role: .destructive) {
                run(.trash, on: email)
            } label: {
                Label("Trash", systemImage: "trash")
            }
            if email.folder == .archive || email.folder == .spam || email.folder == .promotions {
                Button {
                    run(.toInbox, on: email)
                } label: {
                    Label("Inbox", systemImage: "tray.and.arrow.down")
                }
                .tint(.indigo)
            } else if email.folder == .inbox {
                Button {
                    run(.archive, on: email)
                } label: {
                    Label("Archive", systemImage: "archivebox")
                }
                .tint(.indigo)
            }
        }
    }

    private func run(_ action: MailAction, on email: Email) {
        guard let client = session.client else { return }
        Task {
            if await model.perform(action, on: email, client: client) != nil {
                if selection == email.id && model.email(email.id) == nil {
                    selection = nil
                }
                await session.refreshCounts()
            }
        }
    }

    private func reload() {
        guard let client = session.client else { return }
        Task { await model.load(client, scope: scope) }
    }

    private func loadMore() {
        guard let client = session.client else { return }
        Task { await model.loadMore(client) }
    }
}

struct EmailRow: View {
    let email: Email
    let showsFolder: Bool
    let onStar: () -> Void
    @EnvironmentObject private var session: AppSession

    // Sent mail and drafts are listed by who they go to
    private var who: String {
        let folder = email.folder
        if folder == .sent || folder == .drafts {
            let first = email.recipients?.first ?? ""
            return first.isEmpty ? "(no recipients)" : "To: " + Addresses.display(first)
        }
        return Addresses.display(email.sender)
    }

    private var weight: Font.Weight { email.isRead ? .regular : .semibold }

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Circle()
                .fill(email.isRead ? Color.clear : Color.accentColor)
                .frame(width: 8, height: 8)
                .padding(.top, 6)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline) {
                    Text(who)
                        .font(.subheadline)
                        .fontWeight(weight)
                        .lineLimit(1)
                    Spacer(minLength: 8)
                    if let date = email.date {
                        Text(DateParsing.short(date))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                Text(email.subject.isEmpty ? "(no subject)" : email.subject)
                    .font(.subheadline)
                    .fontWeight(weight)
                    .foregroundStyle(email.isRead ? Color.secondary : Color.primary)
                    .lineLimit(2)
                HStack(spacing: 6) {
                    if showsFolder {
                        Text(email.folder.title)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                    if email.has("failed") {
                        Text("Not sent")
                            .font(.caption2)
                            .foregroundStyle(.red)
                    }
                    ForEach(email.tags ?? [], id: \.self) { id in
                        if let tag = session.tag(id) {
                            TagChip(tag: tag)
                        }
                    }
                }
            }
            Button(action: onStar) {
                Image(systemName: email.isFavorite ? "star.fill" : "star")
                    .foregroundStyle(email.isFavorite ? Color.yellow : Color.secondary)
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(email.isFavorite ? "Remove from favorites" : "Add to favorites")
        }
        .padding(.vertical, 2)
    }
}

struct TagChip: View {
    let tag: Tag

    var body: some View {
        Text(tag.name)
            .font(.caption2)
            .padding(.horizontal, 6)
            .padding(.vertical, 1)
            .background(Capsule().fill(TagColor.color(tag.color).opacity(0.2)))
            .foregroundStyle(TagColor.color(tag.color))
            .lineLimit(1)
    }
}
