import SwiftUI
import UIKit

// What a tapped link really does, before anything is opened
struct LinkSheet: View {
    let check: LinkCheck
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss
    @State private var copied = false

    private var differs: Bool { check.clean != check.original }

    var body: some View {
        NavigationStack {
            List {
                Section("This link goes to") {
                    Text(check.cleanHost)
                        .font(.headline)
                    Text(check.clean.absoluteString)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                }

                if check.isTracked {
                    Section("Tracking") {
                        ForEach(check.reasons, id: \.self) { reason in
                            Label(reason, systemImage: "eye.trianglebadge.exclamationmark")
                                .font(.subheadline)
                        }
                    }
                }

                Section {
                    if differs {
                        Button {
                            openURL(check.clean)
                            dismiss()
                        } label: {
                            Label("Open without tracking", systemImage: "safari")
                        }
                    }
                    Button {
                        openURL(check.original)
                        dismiss()
                    } label: {
                        Label(differs ? "Open link as written" : "Open link", systemImage: differs ? "arrow.up.right.square" : "safari")
                    }
                    Button {
                        UIPasteboard.general.string = check.clean.absoluteString
                        copied = true
                    } label: {
                        Label(copied ? "Copied" : "Copy link", systemImage: copied ? "checkmark" : "doc.on.doc")
                    }
                }

                if differs {
                    Section("As written in the message") {
                        Text(check.original.absoluteString)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                    }
                }
            }
            .navigationTitle("Open link?")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }
}
