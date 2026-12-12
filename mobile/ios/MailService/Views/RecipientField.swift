import SwiftUI

// To, Cc or Bcc: comma-separated addresses, with the account's contacts
// offered as you type. A pick is written as `Name <address>, `.
struct RecipientField: View {
    let label: String
    @Binding var text: String
    let contacts: [Contact]
    @FocusState private var focused: Bool

    // What is being typed: the text after the last comma
    private var token: String {
        let tail: Substring
        if let comma = text.lastIndex(of: ",") {
            tail = text[text.index(after: comma)...]
        } else {
            tail = text[...]
        }
        return tail.trimmingCharacters(in: .whitespaces)
    }

    private var suggestions: [Contact] {
        let query = token.lowercased()
        guard !query.isEmpty else { return [] }
        let present = Set(Addresses.split(text).map { Addresses.key(of: $0) })
        let matches = contacts.filter { contact in
            !present.contains(contact.email.lowercased())
                && (contact.name.lowercased().contains(query) || contact.email.lowercased().contains(query))
        }
        return Array(matches.prefix(5))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Text(label)
                    .foregroundStyle(.secondary)
                    .frame(width: 44, alignment: .leading)
                TextField("", text: $text, axis: .vertical)
                    .keyboardType(.emailAddress)
                    .textContentType(.emailAddress)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .focused($focused)
            }
            if focused {
                ForEach(suggestions) { contact in
                    Button {
                        pick(contact)
                    } label: {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(contact.name.isEmpty ? contact.email : contact.name)
                                .foregroundStyle(Color.primary)
                            if !contact.name.isEmpty {
                                Text(contact.email)
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                        }
                        .padding(.leading, 52)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                }
            }
        }
    }

    private func pick(_ contact: Contact) {
        var kept = ""
        if let comma = text.lastIndex(of: ",") {
            kept = String(text[...comma]) + " "
        }
        text = kept + Addresses.format(name: contact.name, email: contact.email) + ", "
    }
}
