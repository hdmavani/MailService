import Foundation

// Makes a message's HTML safe to show: nothing in it may run, load from the
// network or tell the sender it was opened. The web view also has JavaScript
// off and network loads blocked; this is the first of those layers.
enum HTMLHardener {
    // Elements removed with everything inside them
    private static let blocks = #"(?is)<(script|iframe|object|embed|applet|frameset|noscript|template|audio|video)\b[^>]*>.*?</\1\s*>"#
    // Tags removed on their own (stray, self-closing or unclosed ones of the
    // above, and those that load, redirect or submit)
    private static let tags = #"(?i)</?(script|iframe|frame|frameset|object|embed|applet|noscript|template|audio|video|source|track|link|meta|base|form|portal)\b[^>]*>"#
    // Event handlers, ping= and other attributes that act or load
    private static let attributes = #"(?i)\s(on[a-z]+|ping|srcset|formaction|action|background)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)"#

    static func harden(_ html: String, inlineImages: [String: String], allowRemoteImages: Bool) -> String {
        var body = replace(html, blocks)
        body = replace(body, tags)
        body = replace(body, attributes)
        // Inline images (cid:) were fetched through the API as data: URIs
        for (cid, uri) in inlineImages {
            body = body.replacingOccurrences(of: "cid:" + cid, with: uri, options: .caseInsensitive)
        }

        let images = allowRemoteImages ? "data: https:" : "data:"
        let csp = "default-src 'none'; img-src \(images); style-src 'unsafe-inline'"
        let head = """
        <!DOCTYPE html><html><head><meta charset="utf-8">
        <meta http-equiv="Content-Security-Policy" content="\(csp)">
        <meta name="referrer" content="no-referrer">
        <meta name="viewport" content="width=device-width, initial-scale=1">
        <style>
        :root { color-scheme: light; }
        html, body { margin: 0; background: #ffffff; }
        body { padding: 12px 16px; font: -apple-system-body; color: #111111; overflow-wrap: anywhere; -webkit-text-size-adjust: 100%; }
        img { max-width: 100%; height: auto; }
        pre { white-space: pre-wrap; }
        blockquote { margin: 0 0 0 4px; padding-left: 10px; border-left: 3px solid #d0d0d0; }
        </style></head><body>
        """
        return head + body + "</body></html>"
    }

    // Images the sender would serve: showing them reveals the open
    static func hasRemoteImages(_ html: String) -> Bool {
        let pattern = #"(?i)(<img\b[^>]*\bsrc\s*=\s*["']?\s*https?:|url\(\s*["']?\s*https?:|\bbackground\s*=\s*["']?\s*https?:)"#
        guard let re = try? NSRegularExpression(pattern: pattern) else { return false }
        return re.firstMatch(in: html, range: NSRange(html.startIndex..., in: html)) != nil
    }

    private static func replace(_ text: String, _ pattern: String) -> String {
        guard let re = try? NSRegularExpression(pattern: pattern) else { return text }
        return re.stringByReplacingMatches(in: text, range: NSRange(text.startIndex..., in: text), withTemplate: "")
    }
}
