import Foundation
import Security

// What the app remembers between launches. The password is never kept.
struct SavedSession: Codable, Sendable {
    let server: String
    let token: String
    let username: String
}

// The session lives in the Keychain, readable only on this device after it
// has been unlocked once: never backed up to another device or synced
enum KeychainStore {
    private static let service = "com.mailservice.app.session"
    private static let account = "session"

    private static var baseQuery: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
    }

    static func load() -> SavedSession? {
        var query = baseQuery
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess,
              let data = item as? Data else {
            return nil
        }
        return try? JSONDecoder().decode(SavedSession.self, from: data)
    }

    @discardableResult
    static func save(_ session: SavedSession) -> Bool {
        delete()
        guard let data = try? JSONEncoder().encode(session) else { return false }
        var attributes = baseQuery
        attributes[kSecValueData as String] = data
        attributes[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        return SecItemAdd(attributes as CFDictionary, nil) == errSecSuccess
    }

    static func delete() {
        SecItemDelete(baseQuery as CFDictionary)
    }
}
