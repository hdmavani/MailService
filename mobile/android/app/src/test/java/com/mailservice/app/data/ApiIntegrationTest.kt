package com.mailservice.app.data

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test

/**
 * Runs the app's API client against a real maild. Skipped unless
 * MAILD_TEST_URL, MAILD_TEST_USER and MAILD_TEST_PASSWORD are set; the
 * account should be an admin with at least one message in its inbox and an
 * address it can send from. Run with:
 *
 *   MAILD_TEST_URL=http://127.0.0.1:9876 MAILD_TEST_USER=admin MAILD_TEST_PASSWORD=… \
 *     ./gradlew :app:testDebugUnitTest --tests '*ApiIntegrationTest*'
 */
class ApiIntegrationTest {
    private val url = System.getenv("MAILD_TEST_URL")
    private val user = System.getenv("MAILD_TEST_USER")
    private val password = System.getenv("MAILD_TEST_PASSWORD")

    @Test
    fun walksThroughTheMailFlows() = runBlocking {
        assumeTrue(url != null && user != null && password != null)
        val login = ApiClient(url!!, null).login(user!!, password!!)
        var signedOut = false
        val api = ApiClient(url, login.token) { signedOut = true }

        val me = api.me()
        assertEquals(user, me.user.username)
        val from = api.inboxes().first().address

        val inbox = api.listEmails(mapOf("folder" to "inbox", "limit" to "50"))
        val email = inbox.emails!!.first()
        val content = api.content(email.id)
        assertTrue(content.subject.isNotEmpty())
        content.attachments.orEmpty().firstOrNull()?.let { a ->
            val bytes = api.attachmentBytes(email.id, a.index, 1L shl 20)!!
            assertEquals(a.sizeBytes, bytes.size.toLong())
        }

        api.setRead(email.id, false)
        assertTrue(api.unreadCount() >= 1)
        api.setRead(email.id, true)
        api.setFavorite(email.id, true)
        assertTrue(api.listEmails(mapOf("folder" to "all", "favorite" to "1")).emails!!.any { it.id == email.id })
        api.setFavorite(email.id, false)

        val tagName = "app-test-" + System.nanoTime()
        val tag = api.createTag(tagName, "teal")
        api.setTag(email.id, tag.id, true)
        assertTrue(api.listEmails(mapOf("folder" to "all", "tag" to tag.id)).emails!!.any { it.id == email.id })
        api.setTag(email.id, tag.id, false)

        api.move(email.id, "archive")
        assertTrue(api.listEmails(mapOf("folder" to "archive")).emails!!.any { it.id == email.id })
        api.move(email.id, "inbox")

        val contact = api.createContact(ContactInput("App Test", "app-test-${System.nanoTime()}@x.example"))
        assertTrue(api.contacts().any { it.id == contact.id })

        // A draft, then a message to the account's own address (delivered
        // locally, no relay needed) with an attachment and a reply's threading
        val draftId = api.saveDraft(
            listOf(
                FormPart.Field("from", from),
                FormPart.Field("to", from),
                FormPart.Field("subject", "Draft from the app"),
                FormPart.Field("body", "Hello<br>draft"),
            )
        )
        val draft = api.content(draftId)
        assertEquals("Draft from the app", draft.subject)
        api.trash(draftId)

        val subject = "Sent from the app " + System.nanoTime()
        api.sendEmail(
            listOf(
                FormPart.Field("from", from),
                FormPart.Field("to", "Me <$from>, "),
                FormPart.Field("subject", subject),
                FormPart.Field("body", "Hi &amp; bye<br>second line"),
                FormPart.Field("in_reply_to", content.messageId),
                FormPart.Field("references", json.encodeToString(listOf(content.messageId))),
                FormPart.FilePart("attachments", "hello.txt", "text/plain") { "hello file".byteInputStream() },
            )
        )
        val arrived = api.listEmails(mapOf("folder" to "inbox", "q" to subject)).emails!!.single()
        val got = api.content(arrived.id)
        assertEquals(content.messageId, got.inReplyTo)
        assertEquals("hello.txt", got.attachments!!.single().filename)
        assertEquals("hello file", api.attachmentBytes(arrived.id, 0, 1024)!!.decodeToString())
        assertTrue(got.html!!.contains("second line"))
        api.trash(arrived.id)
        api.deleteForever(arrived.id)

        // Signing out ends the session on the server
        api.logout()
        try {
            api.me()
            error("still signed in")
        } catch (e: ApiException) {
            assertEquals(401, e.status)
        }
        assertTrue(signedOut)
    }
}
