import SwiftUI
import UniformTypeIdentifiers

struct ComposeView: View {
    let request: ComposeRequest
    @EnvironmentObject private var session: AppSession
    @EnvironmentObject private var mailbox: MailboxModel
    @Environment(\.dismiss) private var dismiss
    @StateObject private var model = ComposeModel()
    @State private var importing = false
    @State private var confirmClose = false

    private var addresses: [String] { session.sendAddresses }

    private var noticeShown: Binding<Bool> {
        Binding(get: { model.notice != nil }, set: { if !$0 { model.notice = nil } })
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if addresses.isEmpty {
                        LabeledContent("From") {
                            Text("No address to send as")
                                .foregroundStyle(.secondary)
                        }
                    } else {
                        Picker("From", selection: $model.from) {
                            ForEach(addresses, id: \.self) { address in
                                Text(address).tag(address)
                            }
                        }
                    }
                    RecipientField(label: "To", text: $model.to, contacts: session.contacts)
                    if model.showCcBcc {
                        RecipientField(label: "Cc", text: $model.cc, contacts: session.contacts)
                        RecipientField(label: "Bcc", text: $model.bcc, contacts: session.contacts)
                    } else {
                        Button("Add Cc and Bcc") { model.showCcBcc = true }
                    }
                    TextField("Subject", text: $model.subject)
                }

                Section {
                    TextEditor(text: $model.body)
                        .frame(minHeight: 260)
                }

                Section {
                    ForEach(model.attachments) { attachment in
                        HStack {
                            Image(systemName: "paperclip")
                            Text(attachment.filename)
                                .lineLimit(1)
                            Spacer()
                            Text(ByteSize.text(attachment.data.count))
                                .foregroundStyle(.secondary)
                        }
                    }
                    .onDelete { model.removeAttachments(at: $0) }
                    Button {
                        importing = true
                    } label: {
                        Label("Add attachment", systemImage: "paperclip.badge.ellipsis")
                    }
                } footer: {
                    if !model.attachments.isEmpty {
                        Text("\(ByteSize.text(model.attachmentBytes)) of 25 MB. Drafts don't keep attachments.")
                    }
                }

                if let errorText = model.errorText {
                    Section {
                        Text(errorText)
                            .foregroundStyle(.red)
                    }
                }
            }
            .disabled(model.loading)
            .overlay {
                if model.loading {
                    ProgressView()
                }
            }
            .navigationTitle(model.title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        if model.hasChanges {
                            confirmClose = true
                        } else {
                            dismiss()
                        }
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button {
                        send()
                    } label: {
                        if model.busy {
                            ProgressView()
                        } else {
                            Text("Send").fontWeight(.semibold)
                        }
                    }
                    .disabled(model.busy || model.loading || addresses.isEmpty)
                }
                ToolbarItem(placement: .bottomBar) {
                    Button("Save draft") { saveDraft(thenClose: false) }
                        .disabled(model.busy || model.loading || addresses.isEmpty)
                }
            }
            .confirmationDialog("Keep this message?", isPresented: $confirmClose, titleVisibility: .visible) {
                Button("Save draft") { saveDraft(thenClose: true) }
                Button("Discard", role: .destructive) { dismiss() }
            }
            .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                switch result {
                case .success(let urls):
                    model.addFiles(urls)
                case .failure(let error):
                    model.errorText = error.localizedDescription
                }
            }
            .alert(model.notice ?? "", isPresented: noticeShown) {
                Button("OK", role: .cancel) {}
            }
            .interactiveDismissDisabled(model.hasChanges || model.busy)
            .task {
                await model.prepare(request, session: session)
            }
            // The account's addresses may still have been loading
            .onChange(of: addresses) {
                if model.from.isEmpty, let first = addresses.first {
                    model.from = first
                }
            }
        }
    }

    private func send() {
        Task {
            guard await model.send(session: session) else { return }
            await afterChange()
            dismiss()
        }
    }

    private func saveDraft(thenClose: Bool) {
        Task {
            guard await model.saveDraft(session: session) else { return }
            await afterChange()
            if thenClose {
                dismiss()
            } else {
                model.notice = "Saved to Drafts."
            }
        }
    }

    // Lists showing Sent, Drafts or Trash change; so may unread counts
    private func afterChange() async {
        guard let client = session.client else { return }
        await mailbox.reload(client)
        await session.refreshCounts()
    }
}
