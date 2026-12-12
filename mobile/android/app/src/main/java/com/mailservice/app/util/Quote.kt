package com.mailservice.app.util

import com.mailservice.app.data.Attachment
import com.mailservice.app.data.Content
import com.mailservice.app.data.Email

/** Attachments of a stored message that a forward carries along */
data class ForwardedFiles(val emailId: String, val attachments: List<Attachment>)

/** What Compose opens with: a new message, a reply, a forward or a saved draft */
data class ComposeDraft(
    val from: String? = null, // null: the account's default address
    val to: String = "",
    val cc: String = "",
    val bcc: String = "",
    val subject: String = "",
    val body: String = "",
    val quoteHeader: String? = null, // "On …, … wrote:" or the forward header
    val quoteText: String? = null, // the original, shown below and sent quoted
    val quoteIsForward: Boolean = false,
    val inReplyTo: String? = null,
    val references: List<String> = emptyList(),
    val replacesDraftId: String? = null, // a saved draft this continues
    val forwarded: ForwardedFiles? = null,
)

object Quote {
    private val messageIds = Regex("<[^<>\\s]+>")

    fun references(header: String?): List<String> =
        messageIds.findAll(header.orEmpty()).map { it.value }.toList()

    fun prefixed(subject: String, prefix: String): String {
        val s = subject.trim()
        val already = when (prefix) {
            "Re:" -> Regex("^re\\s*:", RegexOption.IGNORE_CASE)
            else -> Regex("^(fwd?|fw)\\s*:", RegexOption.IGNORE_CASE)
        }
        return if (already.containsMatchIn(s)) s else "$prefix $s".trim()
    }

    /**
     * A reply, or a reply to everyone. mine holds the account's own
     * addresses (lowercased), which are never added as recipients.
     */
    fun reply(email: Email, content: Content, mine: Set<String>, all: Boolean): ComposeDraft {
        val fromMe = Addresses.address(content.from) in mine
        val to: List<String>
        val cc: List<String>
        if (fromMe) {
            // Replying to your own message continues it with the same people
            to = Addresses.split(content.to)
            cc = if (all) Addresses.split(content.cc) else emptyList()
        } else {
            to = listOf(content.replyTo?.takeIf { it.isNotBlank() } ?: content.from)
            cc = if (all) {
                val toAddrs = Addresses.split(to.first()).map(Addresses::address).toSet()
                (Addresses.split(content.to) + Addresses.split(content.cc))
                    .filter { Addresses.address(it) !in mine && Addresses.address(it) !in toAddrs }
                    .distinctBy(Addresses::address)
            } else {
                emptyList()
            }
        }
        val refs = (references(content.references) + listOfNotNull(content.messageId.takeIf { it.isNotBlank() }))
            .distinct()
        return ComposeDraft(
            from = senderFor(email, content, mine),
            to = to.joinToString(", "),
            cc = cc.joinToString(", "),
            subject = prefixed(content.subject, "Re:"),
            quoteHeader = "On ${Dates.quoteDate(content.date, email.receivedAt)}, ${content.from} wrote:",
            quoteText = content.text,
            inReplyTo = content.messageId.takeIf { it.isNotBlank() },
            references = refs,
        )
    }

    fun forward(email: Email, content: Content, mine: Set<String>): ComposeDraft {
        val header = buildString {
            append("---------- Forwarded message ---------\n")
            append("From: ").append(content.from).append('\n')
            append("Date: ").append(Dates.quoteDate(content.date, email.receivedAt)).append('\n')
            append("Subject: ").append(content.subject).append('\n')
            if (!content.to.isNullOrBlank()) append("To: ").append(content.to).append('\n')
            if (!content.cc.isNullOrBlank()) append("Cc: ").append(content.cc).append('\n')
        }.trimEnd()
        val files = content.attachments.orEmpty()
        return ComposeDraft(
            from = senderFor(email, content, mine),
            subject = prefixed(content.subject, "Fwd:"),
            quoteHeader = header,
            quoteText = content.text,
            quoteIsForward = true,
            forwarded = if (files.isEmpty()) null else ForwardedFiles(email.id, files),
        )
    }

    /** A saved draft, opened to carry on writing */
    fun continueDraft(email: Email, content: Content): ComposeDraft = ComposeDraft(
        from = Addresses.address(content.from).takeIf { it.isNotBlank() },
        to = content.to.orEmpty(),
        cc = content.cc.orEmpty(),
        subject = content.subject,
        body = content.text,
        inReplyTo = content.inReplyTo?.takeIf { it.isNotBlank() },
        references = references(content.references),
        replacesDraftId = email.id,
    )

    // The address to answer from: the one of yours the message was sent to
    private fun senderFor(email: Email, content: Content, mine: Set<String>): String? {
        val candidates = listOf(email.mailbox) +
            Addresses.split(content.to).map(Addresses::address) +
            Addresses.split(content.cc).map(Addresses::address) +
            listOf(Addresses.address(content.from))
        return candidates.map { it.lowercase() }.firstOrNull { it in mine }
    }

    /**
     * The HTML body sent: what was typed, then the original quoted.
     * The original goes as text, so nothing it loaded travels along.
     */
    fun html(body: String, draft: ComposeDraft, includeQuote: Boolean): String {
        val typed = HtmlHardener.textToHtml(body)
        val quote = draft.quoteText
        if (!includeQuote || quote == null || draft.quoteHeader == null) return typed
        val header = HtmlHardener.textToHtml(draft.quoteHeader)
        val original = HtmlHardener.textToHtml(quote)
        return if (draft.quoteIsForward) {
            "$typed<br><br><div>$header</div><br><div>$original</div>"
        } else {
            "$typed<br><br><div>$header</div>" +
                "<blockquote style=\"margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex\">$original</blockquote>"
        }
    }
}
