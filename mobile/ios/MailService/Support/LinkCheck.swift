import Foundation

// Click tracking in email: senders wrap links in a redirect through their own
// server and tag them with campaign parameters, so a click tells them who
// clicked, when and from where. This shows where a link really goes and
// builds a version without the tracking, where that can be worked out.
// A port of the dashboard's frontend/lib/tracking.ts; keep the two in step.
struct LinkCheck: Identifiable {
    let id = UUID()
    let original: URL // as written in the message
    let clean: URL // where it lands without the redirect and tracking parameters
    let host: String // what the browser would contact first
    let cleanHost: String
    let reasons: [String] // why it looks tracked; empty when nothing was found

    var isTracked: Bool { !reasons.isEmpty }

    // Query parameters that only identify the campaign or the reader
    private static let trackingParams: [NSRegularExpression] = [
        #"^utm_"#,
        #"^(fbclid|gclid|dclid|gbraid|wbraid|msclkid|yclid|twclid|ttclid|li_fat_id|igshid)$"#,
        #"^(mc_cid|mc_eid|_hsenc|_hsmi|__hssc|__hstc|__hsfp|hsctatracking|mkt_tok|vero_id|vero_conv)$"#,
        #"^(oly_anon_id|oly_enc_id|rb_clickid|s_cid|ss_source|ss_campaign_id|trk|trkCampaign|sc_cid|ck_subscriber_id)$"#,
        #"^(_ke|_kx|ml_subscriber|ml_subscriber_hash|ref_src|spm|wickedid|cmpid|elqTrackId|elqTrack|elq|eid|sfmc_id)$"#,
    ].compactMap { try? NSRegularExpression(pattern: $0, options: .caseInsensitive) }

    // Parameters a redirect uses to carry the real destination
    private static let redirectParams = [
        "url", "u", "q", "redirect", "redirect_url", "redirect_uri", "target",
        "dest", "destination", "link", "to", "r", "goto",
    ]

    // Services that exist to count clicks, and hostname patterns they use
    private static let trackerHosts: [NSRegularExpression] = [
        #"(^|\.)list-manage\.com$"#,
        #"(^|\.)mandrillapp\.com$"#,
        #"(^|\.)sendgrid\.net$"#,
        #"(^|\.)mailchi\.mp$"#,
        #"(^|\.)awstrack\.me$"#,
        #"(^|\.)hubspotlinks\.com$"#,
        #"(^|\.)hs-sites\.com$"#,
        #"(^|\.)mailgun\.org$"#,
        #"(^|\.)mlsend\.com$"#,
        #"(^|\.)klclick\d*\.com$"#,
        #"(^|\.)exct\.net$"#,
        #"(^|\.)rs6\.net$"#,
        #"(^|\.)ct\.sendgrid\.net$"#,
        #"^t\.co$"#,
        #"^lnkd\.in$"#,
        #"^(clicks?\d*|links?|lnk|trk|track|tracking|email|url\d*)\.[^.]+\.[^.]+"#,
    ].compactMap { try? NSRegularExpression(pattern: $0, options: .caseInsensitive) }

    private static func matches(_ regex: NSRegularExpression, _ text: String) -> Bool {
        regex.firstMatch(in: text, range: NSRange(text.startIndex..., in: text)) != nil
    }

    // http and https links only
    static func parse(_ text: String) -> URL? {
        guard let comps = URLComponents(string: text),
              let scheme = comps.scheme?.lowercased(),
              scheme == "http" || scheme == "https",
              let host = comps.host, !host.isEmpty,
              let url = comps.url else {
            return nil
        }
        return url
    }

    private static func host(_ url: URL) -> String {
        URLComponents(url: url, resolvingAgainstBaseURL: false)?.host ?? url.absoluteString
    }

    // The destination a redirect link carries in its query, if any
    private static func unwrap(_ url: URL) -> URL? {
        guard let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems else { return nil }
        for key in redirectParams {
            if let value = items.first(where: { $0.name == key })?.value, let inner = parse(value) {
                return inner
            }
        }
        return nil
    }

    private static func isTracking(_ name: String) -> Bool {
        trackingParams.contains { matches($0, name) }
    }

    static func check(_ link: URL) -> LinkCheck? {
        guard let url = parse(link.absoluteString) else { return nil }

        var reasons: [String] = []
        var target = url
        // Some redirects nest; follow at most a few levels
        for _ in 0..<3 {
            guard let inner = unwrap(target) else { break }
            target = inner
        }
        let firstHost = host(url)
        if target != url {
            reasons.append("It passes through \(firstHost) before reaching \(host(target)).")
        } else if trackerHosts.contains(where: { matches($0, firstHost) }) {
            reasons.append("\(firstHost) looks like a click-tracking service. Where it leads can't be known without opening it.")
        }

        var clean = target
        if var comps = URLComponents(url: target, resolvingAgainstBaseURL: false),
           let items = comps.percentEncodedQueryItems {
            var removed: [String] = []
            let kept = items.filter { item in
                let name = item.name.removingPercentEncoding ?? item.name
                if isTracking(name) {
                    if !removed.contains(name) { removed.append(name) }
                    return false
                }
                return true
            }
            if !removed.isEmpty {
                comps.percentEncodedQueryItems = kept.isEmpty ? nil : kept
                if let url = comps.url { clean = url }
                reasons.append("It carries tracking tags (\(removed.joined(separator: ", "))).")
            }
        }

        return LinkCheck(original: url, clean: clean, host: firstHost, cleanHost: host(clean), reasons: reasons)
    }
}
