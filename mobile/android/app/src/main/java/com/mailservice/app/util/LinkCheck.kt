package com.mailservice.app.util

import java.net.URI
import java.net.URLDecoder

/**
 * Where a link in a message really goes. Senders wrap links in a redirect
 * through their own server and tag them with campaign parameters, so a click
 * tells them who clicked. The same rules as the dashboard's
 * frontend/lib/tracking.ts: keep the two in step.
 */
data class LinkCheck(
    val original: String, // the link as written
    val clean: String, // where it lands without the redirect and tracking parameters
    val host: String, // host the browser would contact first
    val cleanHost: String,
    val reasons: List<String>, // why it looks tracked; empty when nothing was found
)

object Links {
    private val trackingParams = listOf(
        Regex("^utm_", RegexOption.IGNORE_CASE),
        Regex("^(fbclid|gclid|dclid|gbraid|wbraid|msclkid|yclid|twclid|ttclid|li_fat_id|igshid)$", RegexOption.IGNORE_CASE),
        Regex("^(mc_cid|mc_eid|_hsenc|_hsmi|__hssc|__hstc|__hsfp|hsctatracking|mkt_tok|vero_id|vero_conv)$", RegexOption.IGNORE_CASE),
        Regex("^(oly_anon_id|oly_enc_id|rb_clickid|s_cid|ss_source|ss_campaign_id|trk|trkCampaign|sc_cid|ck_subscriber_id)$", RegexOption.IGNORE_CASE),
        Regex("^(_ke|_kx|ml_subscriber|ml_subscriber_hash|ref_src|spm|wickedid|cmpid|elqTrackId|elqTrack|elq|eid|sfmc_id)$", RegexOption.IGNORE_CASE),
    )

    private val redirectParams = listOf(
        "url", "u", "q", "redirect", "redirect_url", "redirect_uri", "target", "dest", "destination", "link", "to", "r", "goto",
    )

    private val trackerHosts = listOf(
        Regex("(^|\\.)list-manage\\.com$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)mandrillapp\\.com$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)sendgrid\\.net$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)mailchi\\.mp$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)awstrack\\.me$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)hubspotlinks\\.com$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)hs-sites\\.com$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)mailgun\\.org$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)mlsend\\.com$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)klclick\\d*\\.com$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)exct\\.net$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)rs6\\.net$", RegexOption.IGNORE_CASE),
        Regex("(^|\\.)ct\\.sendgrid\\.net$", RegexOption.IGNORE_CASE),
        Regex("^t\\.co$", RegexOption.IGNORE_CASE),
        Regex("^lnkd\\.in$", RegexOption.IGNORE_CASE),
        Regex("^(clicks?\\d*|links?|lnk|trk|track|tracking|email|url\\d*)\\.[^.]+\\.[^.]+", RegexOption.IGNORE_CASE),
    )

    private class Param(val raw: String, val key: String, val value: String)

    private class Parsed(val uri: URI, val params: List<Param>) {
        val host: String get() = uri.host.lowercase()

        // The URL with only some of its query parameters kept, as text
        fun withParams(keep: List<Param>): String {
            val sb = StringBuilder()
            sb.append(uri.scheme.lowercase()).append("://").append(uri.rawAuthority)
            sb.append(uri.rawPath.ifEmpty { "/" })
            if (keep.isNotEmpty()) sb.append('?').append(keep.joinToString("&") { it.raw })
            uri.rawFragment?.let { sb.append('#').append(it) }
            return sb.toString()
        }

        fun get(key: String): String? = params.firstOrNull { it.key == key }?.value
    }

    private fun decode(s: String): String = try {
        URLDecoder.decode(s, "UTF-8")
    } catch (e: IllegalArgumentException) {
        s
    }

    private fun parse(href: String): Parsed? {
        val uri = try {
            URI(href.trim())
        } catch (e: Exception) {
            return null
        }
        val scheme = uri.scheme?.lowercase()
        if ((scheme != "http" && scheme != "https") || uri.host.isNullOrEmpty()) return null
        val params = uri.rawQuery.orEmpty().split('&').filter { it.isNotEmpty() }.map { pair ->
            val i = pair.indexOf('=')
            if (i < 0) Param(pair, decode(pair), "") else Param(pair, decode(pair.substring(0, i)), decode(pair.substring(i + 1)))
        }
        return Parsed(uri, params)
    }

    // The destination a redirect link carries in its query, if any
    private fun unwrap(url: Parsed): Parsed? {
        for (key in redirectParams) {
            val inner = url.get(key)?.let(::parse)
            if (inner != null) return inner
        }
        return null
    }

    fun check(href: String): LinkCheck? {
        val url = parse(href) ?: return null
        val reasons = mutableListOf<String>()
        var target = url
        // Some redirects nest; follow at most a few levels
        repeat(3) {
            val inner = unwrap(target) ?: return@repeat
            target = inner
        }
        if (target !== url) {
            reasons += "It passes through ${url.host} before reaching ${target.host}."
        } else if (trackerHosts.any { it.containsMatchIn(url.host) }) {
            reasons += "${url.host} looks like a click-tracking service. Where it leads can't be known without opening it."
        }

        val removed = target.params.filter { p -> trackingParams.any { it.containsMatchIn(p.key) } }
        val clean = target.withParams(target.params - removed.toSet())
        if (removed.isNotEmpty()) {
            reasons += "It carries tracking tags (${removed.map { it.key }.distinct().joinToString(", ")})."
        }
        return LinkCheck(
            original = url.withParams(url.params),
            clean = clean,
            host = url.host,
            cleanHost = target.host,
            reasons = reasons,
        )
    }
}
