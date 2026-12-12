import SwiftUI

// Puts the account's tags on a message or takes them off, and makes new ones.
// Renaming and deleting tags is done in the dashboard.
struct TagsSheet: View {
    let email: Email
    @EnvironmentObject private var session: AppSession
    @EnvironmentObject private var mailbox: MailboxModel
    @Environment(\.dismiss) private var dismiss
    @State private var applied: [String] = []
    @State private var newName = ""
    @State private var newColor = "blue"
    @State private var busy = false
    @State private var errorText: String?

    private static let maxName = 40

    var body: some View {
        NavigationStack {
            List {
                if session.tags.isEmpty {
                    Section {
                        Text("You have no tags yet. Make one below.")
                            .foregroundStyle(.secondary)
                    }
                } else {
                    Section {
                        ForEach(session.tags) { tag in
                            Button {
                                toggle(tag)
                            } label: {
                                HStack {
                                    Image(systemName: "tag.fill")
                                        .foregroundStyle(TagColor.color(tag.color))
                                    Text(tag.name)
                                        .foregroundStyle(Color.primary)
                                    Spacer()
                                    if applied.contains(tag.id) {
                                        Image(systemName: "checkmark")
                                            .foregroundStyle(Color.accentColor)
                                    }
                                }
                            }
                            .disabled(busy)
                        }
                    }
                }

                Section("New tag") {
                    TextField("Name", text: $newName)
                        .onChange(of: newName) {
                            if newName.count > Self.maxName {
                                newName = String(newName.prefix(Self.maxName))
                            }
                        }
                    HStack(spacing: 10) {
                        ForEach(TagColor.names, id: \.self) { name in
                            Circle()
                                .fill(TagColor.color(name))
                                .frame(width: 24, height: 24)
                                .overlay(
                                    Circle()
                                        .strokeBorder(Color.primary, lineWidth: newColor == name ? 2 : 0)
                                )
                                .onTapGesture { newColor = name }
                                .accessibilityLabel(name)
                                .accessibilityAddTraits(newColor == name ? .isSelected : [])
                        }
                    }
                    Button("Add tag") { create() }
                        .disabled(busy || newName.trimmingCharacters(in: .whitespaces).isEmpty)
                }

                if let errorText {
                    Section {
                        Text(errorText).foregroundStyle(.red)
                    }
                }
            }
            .navigationTitle("Tags")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
            .onAppear { applied = email.tags ?? [] }
        }
    }

    private func toggle(_ tag: Tag) {
        set(tag, on: !applied.contains(tag.id))
    }

    private func set(_ tag: Tag, on: Bool) {
        guard let client = session.client else { return }
        busy = true
        errorText = nil
        Task {
            do {
                try await client.setTag(email.id, tag: tag.id, on: on)
                applied.removeAll { $0 == tag.id }
                if on { applied.append(tag.id) }
                mailbox.setTags(email.id, applied)
            } catch {
                errorText = error.localizedDescription
            }
            busy = false
        }
    }

    private func create() {
        guard let client = session.client else { return }
        let name = newName.trimmingCharacters(in: .whitespaces)
        guard !name.isEmpty else { return }
        busy = true
        errorText = nil
        let color = newColor
        Task {
            do {
                let tag = try await client.createTag(name: name, color: color)
                session.added(tag)
                newName = ""
                busy = false
                set(tag, on: true)
            } catch {
                errorText = error.localizedDescription
                busy = false
            }
        }
    }
}
