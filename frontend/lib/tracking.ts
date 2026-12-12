// Click tracking in email: senders wrap links in a redirect through their own
// server (and tag them with campaign parameters), so a click tells them who
// clicked, when and from where. These helpers show where a link really goes
// and build a version without the tracking, where that can be worked out.

// Query parameters that only identify the campaign or the reader
const TRACKING_PARAMS = [
    /^utm_/i,
    /^(fbclid|gclid|dclid|gbraid|wbraid|msclkid|yclid|twclid|ttclid|li_fat_id|igshid)$/i,
    /^(mc_cid|mc_eid|_hsenc|_hsmi|__hssc|__hstc|__hsfp|hsctatracking|mkt_tok|vero_id|vero_conv)$/i,
    /^(oly_anon_id|oly_enc_id|rb_clickid|s_cid|ss_source|ss_campaign_id|trk|trkCampaign|sc_cid|ck_subscriber_id)$/i,
    /^(_ke|_kx|ml_subscriber|ml_subscriber_hash|ref_src|spm|wickedid|cmpid|elqTrackId|elqTrack|elq|eid|sfmc_id)$/i,
]

// Parameters a redirect uses to carry the real destination
const REDIRECT_PARAMS = ["url", "u", "q", "redirect", "redirect_url", "redirect_uri", "target", "dest", "destination", "link", "to", "r", "goto"]

// Services that exist to count clicks, and hostname patterns they use
const TRACKER_HOSTS = [
    /(^|\.)list-manage\.com$/i,
    /(^|\.)mandrillapp\.com$/i,
    /(^|\.)sendgrid\.net$/i,
    /(^|\.)mailchi\.mp$/i,
    /(^|\.)awstrack\.me$/i,
    /(^|\.)hubspotlinks\.com$/i,
    /(^|\.)hs-sites\.com$/i,
    /(^|\.)mailgun\.org$/i,
    /(^|\.)mlsend\.com$/i,
    /(^|\.)klclick\d*\.com$/i,
    /(^|\.)exct\.net$/i,
    /(^|\.)rs6\.net$/i,
    /(^|\.)ct\.sendgrid\.net$/i,
    /^t\.co$/i,
    /^lnkd\.in$/i,
    // Subdomains senders' tools set up only for counting clicks, like
    // click.example.com or email.mg.example.com (not mail.* or news.*)
    /^(clicks?\d*|links?|lnk|trk|track|tracking|email|url\d*)\.[^.]+\.[^.]+/i,
]

export interface LinkCheck {
    // The link as written in the message
    original: string
    // Where it lands without the redirect and tracking parameters
    clean: string
    // Host the reader's browser would contact first
    host: string
    // Host of the clean link
    cleanHost: string
    // Why the link looks tracked; empty when nothing was found
    reasons: string[]
}

function parse(href: string): URL | null {
    try {
        const url = new URL(href)
        return url.protocol === "http:" || url.protocol === "https:" ? url : null
    } catch {
        return null
    }
}

// The destination a redirect link carries in its query, if any
function unwrap(url: URL): URL | null {
    for (const key of REDIRECT_PARAMS) {
        const value = url.searchParams.get(key)
        const inner = value ? parse(value) : null
        if (inner) return inner
    }
    return null
}

export function checkLink(href: string): LinkCheck | null {
    const url = parse(href)
    if (!url) return null

    const reasons: string[] = []
    let target = url
    // Some redirects nest; follow at most a few levels
    for (let i = 0; i < 3; i++) {
        const inner = unwrap(target)
        if (!inner) break
        target = inner
    }
    if (target !== url) reasons.push(`It passes through ${url.hostname} before reaching ${target.hostname}.`)
    else if (TRACKER_HOSTS.some((re) => re.test(url.hostname)))
        reasons.push(`${url.hostname} looks like a click-tracking service. Where it leads can't be known without opening it.`)

    const clean = new URL(target.href)
    const removed = [...clean.searchParams.keys()].filter((k) => TRACKING_PARAMS.some((re) => re.test(k)))
    removed.forEach((k) => clean.searchParams.delete(k))
    if (removed.length) reasons.push(`It carries tracking tags (${[...new Set(removed)].join(", ")}).`)

    return { original: url.href, clean: clean.href, host: url.hostname, cleanHost: clean.hostname, reasons }
}
