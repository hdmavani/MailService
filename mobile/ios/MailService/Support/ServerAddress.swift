import Foundation

// The server address someone typed, checked and tidied. HTTPS only, except
// for local development servers.
enum ServerAddress {
    static let developmentHosts: Set<String> = ["localhost", "127.0.0.1", "10.0.2.2"]

    static func normalize(_ input: String) throws -> URL {
        var text = input.trimmingCharacters(in: .whitespacesAndNewlines)
        if text.isEmpty {
            throw APIError(status: 0, message: "Enter your server's address.")
        }
        if !text.contains("://") {
            text = "https://" + text
        }
        guard var comps = URLComponents(string: text),
              let scheme = comps.scheme?.lowercased(),
              let host = comps.host?.lowercased(), !host.isEmpty else {
            throw APIError(status: 0, message: "That doesn't look like a web address.")
        }
        switch scheme {
        case "https":
            break
        case "http" where developmentHosts.contains(host):
            break
        case "http":
            throw APIError(status: 0, message: "Use an https:// address. Plain http is only for a server on this device.")
        default:
            throw APIError(status: 0, message: "Use an https:// address.")
        }
        comps.scheme = scheme
        comps.host = host
        comps.user = nil
        comps.password = nil
        comps.query = nil
        comps.fragment = nil
        var path = comps.path
        while path.hasSuffix("/") { path.removeLast() }
        // Someone may paste the dashboard's sign-in page
        if path.hasSuffix("/login") { path.removeLast("/login".count) }
        comps.path = path
        guard let url = comps.url else {
            throw APIError(status: 0, message: "That doesn't look like a web address.")
        }
        return url
    }
}
