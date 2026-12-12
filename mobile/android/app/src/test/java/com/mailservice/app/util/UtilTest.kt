package com.mailservice.app.util

import com.mailservice.app.data.Contact
import com.mailservice.app.data.Content
import com.mailservice.app.data.Email
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LinksTest {
    @Test
    fun plainLinkIsNotTracked() {
        val c = Links.check("https://example.com/docs?page=2")!!
        assertEquals("https://example.com/docs?page=2", c.clean)
        assertTrue(c.reasons.isEmpty())
    }

    @Test
    fun redirectIsUnwrappedAndTagsRemoved() {
        val c = Links.check(
            "https://click.news.example/r?url=https%3A%2F%2Fshop.example%2Fsale%3Futm_source%3Dmail%26id%3D7&x=1"
        )!!
        assertEquals("https://shop.example/sale?id=7", c.clean)
        assertEquals("click.news.example", c.host)
        assertEquals("shop.example", c.cleanHost)
        assertEquals(2, c.reasons.size)
    }

    @Test
    fun trackerHostIsFlagged() {
        val c = Links.check("https://t.co/abc")!!
        assertEquals(1, c.reasons.size)
        assertEquals("https://t.co/abc", c.clean)
    }

    @Test
    fun onlyWebLinks() {
        assertNull(Links.check("javascript:alert(1)"))
        assertNull(Links.check("file:///etc/passwd"))
        assertNull(Links.check("not a url"))
    }
}

class HtmlHardenerTest {
    @Test
    fun stripsWhatRunsOrLoads() {
        val doc = HtmlHardener.document(
            """<meta http-equiv="refresh" content="0;url=https://x.example"><base href="https://x.example/">""" +
                """<script>alert(1)</script><p onclick="steal()">Hi <a href="javascript:alert(1)" ping="https://t.example">x</a></p>""" +
                """<iframe src="https://x.example"></iframe><link rel="stylesheet" href="https://x.example/a.css">""" +
                """<form action="https://x.example"><input name=a></form>""",
            emptyMap(),
            allowRemoteImages = false,
        )
        val body = doc.substringAfter("<body>")
        for (bad in listOf("<script", "onclick", "javascript:", "ping=", "<iframe", "<link", "<base", "<form", "<input", "refresh")) {
            assertFalse("$bad survived: $body", body.contains(bad, ignoreCase = true))
        }
        assertTrue(body.contains("<p>Hi"))
        assertTrue(doc.contains("img-src data:;"))
    }

    @Test
    fun inlineImagesBecomeDataUris() {
        val html = """<img src="cid:logo@x"><img src='cid:other'>"""
        assertEquals(setOf("logo@x", "other"), HtmlHardener.inlineIds(html))
        val doc = HtmlHardener.document(html, mapOf("logo@x" to "data:image/png;base64,AAAA"), allowRemoteImages = false)
        assertTrue(doc.contains("""<img src="data:image/png;base64,AAAA">"""))
        assertTrue(doc.contains("<img src='about:blank'>"))
    }

    @Test
    fun remoteContentAndShowingImages() {
        assertTrue(HtmlHardener.hasRemoteContent("""<img width=1 src="https://t.example/open.gif">"""))
        assertTrue(HtmlHardener.hasRemoteContent("""<td style="background:url('//cdn.example/bg.png')">"""))
        assertFalse(HtmlHardener.hasRemoteContent("""<img src="cid:a"><a href="https://example.com">x</a>"""))
        assertTrue(HtmlHardener.document("<p>x</p>", emptyMap(), allowRemoteImages = true).contains("img-src data: https:;"))
    }

    @Test
    fun textToHtmlEscapes() {
        assertEquals("a &lt;b&gt; &amp; c<br>d", HtmlHardener.textToHtml("a <b> & c\r\nd"))
    }
}

class AddressesTest {
    @Test
    fun splitsOnlyBetweenAddresses() {
        assertEquals(
            listOf("\"Doe, Jane\" <jane@x.example>", "bob@y.example", "Ann <ann@z.example>"),
            Addresses.split("\"Doe, Jane\" <jane@x.example>, bob@y.example; Ann <ann@z.example>,"),
        )
        assertEquals("jane@x.example", Addresses.address("\"Doe, Jane\" <Jane@X.example>"))
        assertEquals("Doe, Jane", Addresses.displayName("\"Doe, Jane\" <jane@x.example>"))
        assertEquals("bob@y.example", Addresses.displayName("bob@y.example"))
    }

    @Test
    fun contactsAreWrittenSoTheyParse() {
        assertEquals("Ann Lee <ann@x.example>", Addresses.format(Contact("1", "Ann Lee", "ann@x.example")))
        assertEquals("\"Lee, Ann\" <ann@x.example>", Addresses.format(Contact("1", "Lee, Ann", "ann@x.example")))
        assertEquals("ann@x.example", Addresses.format(Contact("1", "", "ann@x.example")))
    }

    @Test
    fun suggestionsReplaceWhatIsTyped() {
        val contacts = listOf(Contact("1", "Ann Lee", "ann@x.example"), Contact("2", "Bob", "bob@y.example"))
        assertEquals("an", Addresses.lastToken("bob@y.example, an"))
        assertEquals(listOf("1"), Addresses.suggest(contacts, "an", "bob@y.example, an").map { it.id })
        // Someone already in the field isn't offered again
        assertTrue(Addresses.suggest(contacts, "bo", "bob@y.example, bo").isEmpty())
        assertEquals("bob@y.example, Ann Lee <ann@x.example>, ", Addresses.replaceLastToken("bob@y.example, an", contacts[0]))
        assertEquals("Ann Lee <ann@x.example>, ", Addresses.replaceLastToken("an", contacts[0]))
    }
}

class QuoteTest {
    private val email = Email(id = "e1", mailbox = "me@team.example", receivedAt = "2026-12-01T10:00:00Z")
    private val content = Content(
        messageId = "<m2@x.example>",
        references = "<m0@x.example> <m1@x.example>",
        from = "Ann <ann@x.example>",
        to = "me@team.example, Bob <bob@team.example>",
        cc = "carol@y.example, ann@x.example",
        subject = "Plans",
        text = "See you at nine.",
    )
    private val mine = setOf("me@team.example")

    @Test
    fun replyThreadsAndAnswersTheSender() {
        val d = Quote.reply(email, content, mine, all = false)
        assertEquals("Ann <ann@x.example>", d.to)
        assertEquals("", d.cc)
        assertEquals("Re: Plans", d.subject)
        assertEquals("me@team.example", d.from)
        assertEquals("<m2@x.example>", d.inReplyTo)
        assertEquals(listOf("<m0@x.example>", "<m1@x.example>", "<m2@x.example>"), d.references)
    }

    @Test
    fun replyAllLeavesOutYouAndTheSender() {
        val d = Quote.reply(email, content, mine, all = true)
        assertEquals("Bob <bob@team.example>, carol@y.example", d.cc)
        assertEquals("RE: Plans", Quote.prefixed("RE: Plans", "Re:")) // an existing prefix stays as written
        assertEquals("Fwd: Re: Plans", Quote.prefixed("Re: Plans", "Fwd:"))
    }

    @Test
    fun replyToHeaderWins() {
        val d = Quote.reply(email, content.copy(replyTo = "list@x.example"), mine, all = false)
        assertEquals("list@x.example", d.to)
    }

    @Test
    fun forwardCarriesAttachmentsNotThreading() {
        val d = Quote.forward(email, content.copy(attachments = listOf(com.mailservice.app.data.Attachment(0, "a.pdf"))), mine)
        assertEquals("Fwd: Plans", d.subject)
        assertEquals("", d.to)
        assertNull(d.inReplyTo)
        assertEquals("e1", d.forwarded?.emailId)
    }

    @Test
    fun htmlQuotesTheOriginalAsText() {
        val d = Quote.reply(email, content.copy(text = "<b>not html</b>"), mine, all = false)
        val html = Quote.html("Sounds good\nthanks", d, includeQuote = true)
        assertTrue(html.startsWith("Sounds good<br>thanks<br><br>"))
        assertTrue(html.contains("<blockquote"))
        assertTrue(html.contains("&lt;b&gt;not html&lt;/b&gt;"))
        assertEquals("Sounds good", Quote.html("Sounds good", d, includeQuote = false))
    }
}
