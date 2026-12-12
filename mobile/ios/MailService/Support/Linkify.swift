import Foundation

// Plain-text bodies with their web addresses made tappable. Taps go through
// the same link check as HTML links.
enum Linkify {
    static func attributed(_ text: String) -> AttributedString {
        var result = AttributedString(text)
        guard text.utf16.count < 200_000,
              let detector = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue) else {
            return result
        }
        let matches = detector.matches(in: text, range: NSRange(text.startIndex..., in: text))
        for match in matches {
            guard let url = match.url,
                  let range = Range(match.range, in: text),
                  let attributedRange = Range<AttributedString.Index>(range, in: result) else {
                continue
            }
            result[attributedRange].link = url
        }
        return result
    }
}
