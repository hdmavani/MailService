package com.mailservice.app.util

/**
 * Prepares a message's HTML for the reader's web view so that reading it
 * never reports back to the sender and nothing in it runs. The web view also
 * has JavaScript off and network loads blocked (MessageWebView); this is the
 * second layer, and the CSP is the third.
 */
object HtmlHardener {
    private val opt = setOf(RegexOption.IGNORE_CASE, RegexOption.DOT_MATCHES_ALL)

    // Elements dropped with everything inside them
    private val blocks = Regex("<(script|iframe|object|applet|template|noscript|title)\\b[^>]*>.*?</\\1\\s*>", opt)

    // Tags dropped, their content kept (forms) or with nothing to keep
    private val tags = Regex(
        "</?(script|iframe|object|applet|embed|link|meta|base|frame|frameset|form|input|button|textarea|select|option|portal)\\b[^>]*>",
        RegexOption.IGNORE_CASE,
    )

    private val comments = Regex("<!--.*?-->", opt)

    // Event handlers, ping= and other attributes that act or load
    private val attributes = Regex(
        "\\s(on[a-z]+|ping|formaction|srcdoc|http-equiv)\\s*=\\s*(\"[^\"]*\"|'[^']*'|[^\\s>]+)",
        RegexOption.IGNORE_CASE,
    )

    // javascript:, vbscript: and data: links (data: images stay; they're in src)
    private val scriptHrefs = Regex(
        "(\\shref\\s*=\\s*[\"']?)\\s*(javascript|vbscript|data):",
        RegexOption.IGNORE_CASE,
    )

    private val cid = Regex("cid:([^\"'\\s)>]+)", RegexOption.IGNORE_CASE)

    private val remote = listOf(
        Regex("<img\\b[^>]*\\ssrc\\s*=\\s*[\"']?\\s*(https?:)?//", RegexOption.IGNORE_CASE),
        Regex("url\\(\\s*[\"']?\\s*(https?:)?//", RegexOption.IGNORE_CASE),
        Regex("\\sbackground\\s*=\\s*[\"']?\\s*(https?:)?//", RegexOption.IGNORE_CASE),
        Regex("<(video|audio|source|picture)\\b[^>]*\\ssrcset?\\s*=\\s*[\"']?\\s*(https?:)?//", RegexOption.IGNORE_CASE),
    )

    /** Whether the message loads images or styles from the internet */
    fun hasRemoteContent(html: String): Boolean = remote.any { it.containsMatchIn(html) }

    /** The Content-IDs the HTML shows inline, as written after cid: */
    fun inlineIds(html: String): Set<String> =
        cid.findAll(html).map { it.groupValues[1] }.toSet()

    /**
     * The whole document to load. inline maps a Content-ID to a data: URI;
     * allowRemoteImages lets https images load (the reader asked to show them).
     */
    fun document(html: String, inline: Map<String, String>, allowRemoteImages: Boolean): String {
        var body = html
        body = comments.replace(body, "")
        body = blocks.replace(body, "")
        body = tags.replace(body, "")
        body = attributes.replace(body, "")
        body = scriptHrefs.replace(body) { it.groupValues[1] + "#blocked:" }
        body = cid.replace(body) { m -> inline[m.groupValues[1]] ?: inline[m.groupValues[1].trim('<', '>')] ?: "about:blank" }

        val images = if (allowRemoteImages) "data: https:" else "data:"
        val csp = "default-src 'none'; img-src $images; style-src 'unsafe-inline'; font-src data:; " +
            "media-src 'none'; form-action 'none'; base-uri 'none'"
        return """<!DOCTYPE html><html><head><meta charset="utf-8">""" +
            """<meta http-equiv="Content-Security-Policy" content="$csp">""" +
            """<meta name="referrer" content="no-referrer">""" +
            """<meta name="viewport" content="width=device-width, initial-scale=1">""" +
            "<style>html,body{margin:0;padding:0;background:#fff;color:#111}" +
            "body{padding:12px;font-family:sans-serif;font-size:15px;line-height:1.45;overflow-wrap:anywhere}" +
            "img{max-width:100%;height:auto}table{max-width:100%}pre{white-space:pre-wrap}" +
            "blockquote{margin:0 0 0 .8ex;border-left:2px solid #ccc;padding-left:1ex}</style>" +
            "</head><body>" + body + "</body></html>"
    }

    /** Plain text as HTML that shows it as written: escaped, line breaks kept */
    fun textToHtml(text: String): String =
        escape(text).replace("\r\n", "\n").replace("\n", "<br>")

    fun escape(text: String): String = buildString(text.length) {
        for (c in text) when (c) {
            '&' -> append("&amp;")
            '<' -> append("&lt;")
            '>' -> append("&gt;")
            '"' -> append("&quot;")
            '\'' -> append("&#39;")
            else -> append(c)
        }
    }
}
