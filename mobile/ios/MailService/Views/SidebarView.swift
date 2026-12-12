import SwiftUI

struct SidebarView: View {
    @EnvironmentObject private var session: AppSession
    @Binding var scope: MailScope?
    @State private var confirmSignOut = false

    private let otherFolders: [Folder] = [.sent, .drafts, .archive, .promotions, .spam, .trash]

    var body: some View {
        List(selection: $scope) {
            Section {
                Label("Inbox", systemImage: Folder.inbox.icon)
                    .badge(session.inboxUnread)
                    .tag(MailScope.folder(.inbox))
                Label("Favorites", systemImage: "star")
                    .tag(MailScope.favorites)
                ForEach(otherFolders) { folder in
                    Label(folder.title, systemImage: folder.icon)
                        .tag(MailScope.folder(folder))
                }
            }

            if session.inboxes.count > 1 {
                Section("Inboxes") {
                    ForEach(session.inboxes) { inbox in
                        Label(inbox.address, systemImage: inbox.userId?.isEmpty == false ? "at" : "person.2")
                            .lineLimit(1)
                            .badge(inbox.unread)
                            .tag(MailScope.inbox(inbox.address))
                    }
                }
            }

            if !session.tags.isEmpty {
                Section("Tags") {
                    ForEach(session.tags) { tag in
                        Label {
                            Text(tag.name)
                        } icon: {
                            Image(systemName: "tag.fill")
                                .foregroundStyle(TagColor.color(tag.color))
                        }
                        .tag(MailScope.tag(tag.id))
                    }
                }
            }

            Section {
                Button(role: .destructive) {
                    confirmSignOut = true
                } label: {
                    Label("Sign out", systemImage: "rectangle.portrait.and.arrow.right")
                }
            } footer: {
                Text("Signed in as \(session.username)")
            }
        }
        .navigationTitle("MailService")
        .refreshable { await session.refreshAll() }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button {
                    session.compose(.new(to: ""))
                } label: {
                    Label("New message", systemImage: "square.and.pencil")
                }
            }
        }
        .confirmationDialog("Sign out of MailService?", isPresented: $confirmSignOut, titleVisibility: .visible) {
            Button("Sign out", role: .destructive) {
                Task { await session.signOut() }
            }
        }
    }
}
