import SwiftUI

struct RootView: View {
    @EnvironmentObject private var session: AppSession

    var body: some View {
        if session.client != nil {
            MainView()
        } else {
            SignInView()
        }
    }
}

// Sidebar (folders, inboxes, tags) → message list → message
struct MainView: View {
    @EnvironmentObject private var session: AppSession
    @Environment(\.scenePhase) private var scenePhase
    @StateObject private var mailbox = MailboxModel()
    @State private var scope: MailScope? = .folder(.inbox)
    @State private var selectedID: String?

    // Choosing a draft continues it in Compose instead of opening it
    private var selection: Binding<String?> {
        Binding(
            get: { selectedID },
            set: { newValue in
                if let id = newValue, let email = mailbox.email(id), email.folder == .drafts {
                    session.compose(.draft(email))
                    return
                }
                selectedID = newValue
            }
        )
    }

    private var actionErrorShown: Binding<Bool> {
        Binding(
            get: { mailbox.actionError != nil },
            set: { if !$0 { mailbox.actionError = nil } }
        )
    }

    var body: some View {
        NavigationSplitView {
            SidebarView(scope: $scope)
        } content: {
            if let scope {
                MailboxListView(scope: scope, selection: selection)
            } else {
                ContentUnavailableView("Choose a mailbox", systemImage: "tray")
            }
        } detail: {
            if let id = selectedID, let email = mailbox.email(id) {
                MessageView(email: email, onClose: { selectedID = nil })
                    .id(id)
            } else {
                ContentUnavailableView("No message selected", systemImage: "envelope")
            }
        }
        .environmentObject(mailbox)
        .task { await session.refreshAll() }
        .onChange(of: scope) {
            selectedID = nil
        }
        .onChange(of: scenePhase) {
            if scenePhase == .active {
                Task { await session.refreshCounts() }
            }
        }
        .sheet(item: $session.composeRequest) { request in
            ComposeView(request: request)
                .environmentObject(session)
                .environmentObject(mailbox)
        }
        .alert("Something went wrong", isPresented: actionErrorShown) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(mailbox.actionError ?? "")
        }
    }
}
