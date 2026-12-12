package com.mailservice.app.ui

import android.app.Application
import android.net.Uri
import android.provider.OpenableColumns
import android.util.Base64
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.mailservice.app.data.ApiClient
import com.mailservice.app.data.ApiException
import com.mailservice.app.data.Contact
import com.mailservice.app.data.ContactInput
import com.mailservice.app.data.Content
import com.mailservice.app.data.Email
import com.mailservice.app.data.FormPart
import com.mailservice.app.data.Inbox
import com.mailservice.app.data.Me
import com.mailservice.app.data.SavedSession
import com.mailservice.app.data.ServerAddress
import com.mailservice.app.data.Tag
import com.mailservice.app.data.TokenStore
import com.mailservice.app.util.Addresses
import com.mailservice.app.util.ComposeDraft
import com.mailservice.app.util.HtmlHardener
import com.mailservice.app.util.Quote
import com.mailservice.app.util.folderOf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import com.mailservice.app.notify.NewMail
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException
import java.io.InputStream

/** Which messages a mailbox screen lists */
data class MailView(
    val title: String,
    val folder: String = "inbox", // inbox, sent, drafts, archive, trash, spam, promotions or all
    val address: String? = null, // one inbox
    val favorites: Boolean = false,
    val tagId: String? = null,
) {
    fun query(q: String): Map<String, String> = buildMap {
        put("folder", folder)
        address?.let { put("address", it) }
        if (favorites) put("favorite", "1")
        tagId?.let { put("tag", it) }
        if (q.isNotBlank()) put("q", q.trim())
    }

    companion object {
        val INBOX = MailView("Inbox")
    }
}

sealed interface Screen {
    data object Mailbox : Screen
    data class Reader(val email: Email) : Screen
    data class Compose(val draft: ComposeDraft) : Screen
}

/** A file to send: picked by the person, or carried along by a forward */
data class OutgoingFile(val name: String, val type: String, val size: Long, val open: () -> InputStream)

class ReaderState(email: Email) {
    var email by mutableStateOf(email)
    var content by mutableStateOf<Content?>(null)
    var error by mutableStateOf<String?>(null)
    var inline by mutableStateOf<Map<String, String>>(emptyMap()) // Content-ID → data: URI
    var showImages by mutableStateOf(false)
    var busy by mutableStateOf(false)
}

// The signature as it goes at the end of the body: "-- " on its own line
private fun signatureBlock(text: String?): String =
    if (text.isNullOrBlank()) "" else "\n\n-- \n" + text.trim()

class ComposeState(
    val draft: ComposeDraft,
    from: String,
    // The account's signature for an address; a saved draft keeps its own
    private val signatureFor: (String) -> String? = { null },
) {
    var from by mutableStateOf(from)
        private set
    private var signature: String? = if (draft.replacesDraftId == null) signatureFor(from) else null
    var to by mutableStateOf(draft.to)
    var cc by mutableStateOf(draft.cc)
    var bcc by mutableStateOf(draft.bcc)
    var showCcBcc by mutableStateOf(draft.cc.isNotBlank() || draft.bcc.isNotBlank())
    var subject by mutableStateOf(draft.subject)
    var body by mutableStateOf(draft.body + signatureBlock(signature))
    private val startBody = body
    var includeQuote by mutableStateOf(true)
    var replaces: String? = draft.replacesDraftId // the saved draft this one supersedes
    val files = mutableStateListOf<OutgoingFile>()
    var preparing by mutableStateOf(false) // forwarded attachments still downloading
    var sending by mutableStateOf(false)
    var error by mutableStateOf<String?>(null)

    val changed: Boolean
        get() = to != draft.to || cc != draft.cc || bcc != draft.bcc || subject != draft.subject ||
            body != startBody || files.isNotEmpty() && draft.forwarded == null

    /** Sends from another address, swapping in its signature unless the old one was edited */
    fun pickFrom(address: String) {
        val old = signatureBlock(signature)
        if (draft.replacesDraftId == null && (old.isEmpty() || body.endsWith(old))) {
            signature = signatureFor(address)
            body = body.removeSuffix(old) + signatureBlock(signature)
        }
        from = address
    }
}

class AppViewModel(app: Application) : AndroidViewModel(app) {
    private val store = TokenStore(app)
    private var api: ApiClient? = null

    var restoring by mutableStateOf(true)
        private set
    var signedIn by mutableStateOf(false)
        private set
    var server by mutableStateOf(store.lastServer().orEmpty())
        private set
    var username by mutableStateOf(store.lastUsername().orEmpty())
        private set

    var me by mutableStateOf<Me?>(null)
        private set
    var inboxes by mutableStateOf<List<Inbox>>(emptyList())
        private set
    var tags by mutableStateOf<List<Tag>>(emptyList())
        private set
    var contacts by mutableStateOf<List<Contact>>(emptyList())
        private set
    // The account's signatures, by lowercase address
    private var signatures: Map<String, String> = emptyMap()
    var inboxUnread by mutableIntStateOf(0)
        private set

    // Navigation: a stack of screens, the mailbox at the bottom
    var stack by mutableStateOf<List<Screen>>(listOf(Screen.Mailbox))
        private set

    // A short message for a snackbar
    var notice by mutableStateOf<String?>(null)

    // --- The mailbox list ---
    var view by mutableStateOf(MailView.INBOX)
        private set
    var search by mutableStateOf("")
    val emails = mutableStateListOf<Email>()
    var total by mutableIntStateOf(0)
        private set
    var loading by mutableStateOf(false)
        private set
    var refreshing by mutableStateOf(false)
        private set
    var listError by mutableStateOf<String?>(null)
        private set
    private var listJob: Job? = null

    var reader by mutableStateOf<ReaderState?>(null)
        private set
    var compose by mutableStateOf<ComposeState?>(null)
        private set

    init {
        val saved = store.load()
        if (saved != null) {
            start(saved)
        }
        restoring = false
    }

    private fun client(session: SavedSession) = ApiClient(session.server, session.token) {
        // A 401: the session ended on the server. Called off the main thread.
        viewModelScope.launch(Dispatchers.Main) { endSession("Your session ended. Sign in again.") }
    }

    // New-mail notifications, this phone's choice
    var notificationsOn by mutableStateOf(NewMail.enabled(app) && NewMail.permitted(app))
        private set

    fun setNotifications(on: Boolean) {
        val context = getApplication<Application>()
        NewMail.setEnabled(context, on)
        notificationsOn = on && NewMail.permitted(context)
    }

    private fun start(session: SavedSession) {
        NewMail.schedule(getApplication())
        api = client(session)
        server = session.server
        username = session.username
        signedIn = true
        stack = listOf(Screen.Mailbox)
        view = MailView.INBOX
        loadAccount()
        reload()
    }

    // --- Session ---

    // What a sign-in attempt came to: signed in (no error, no code needed),
    // a message to show, or a request for the two-step code
    data class SignInResult(val error: String? = null, val needCode: Boolean = false)

    suspend fun signIn(serverInput: String, user: String, password: String, code: String? = null): SignInResult {
        val address = try {
            ServerAddress.normalize(serverInput)
        } catch (e: IllegalArgumentException) {
            return SignInResult(e.message)
        }
        if (user.isBlank() || password.isEmpty()) return SignInResult("Enter your username and password.")
        return try {
            val res = ApiClient(address, null).login(user.trim(), password, code?.trim())
            val session = SavedSession(address, res.user.username, res.token)
            store.save(session)
            start(session)
            SignInResult()
        } catch (e: ApiException) {
            when {
                // The password was right; ask for the code (without a message
                // the first time)
                e.twoFactor && code.isNullOrBlank() -> SignInResult(needCode = true)
                e.twoFactor -> SignInResult(e.message, needCode = true)
                else -> SignInResult(e.message)
            }
        } catch (e: IOException) {
            SignInResult("Couldn't reach $address. Check the address and your connection.")
        }
    }

    fun signOut() {
        val current = api
        viewModelScope.launch {
            try {
                current?.logout()
            } catch (_: IOException) {
                // Offline: the token is forgotten here anyway
            }
        }
        endSession(null)
    }

    private fun endSession(message: String?) {
        if (!signedIn) return
        NewMail.cancel(getApplication())
        store.clear()
        api = null
        signedIn = false
        me = null
        inboxes = emptyList()
        tags = emptyList()
        contacts = emptyList()
        signatures = emptyMap()
        inboxUnread = 0
        emails.clear()
        total = 0
        reader = null
        compose = null
        stack = listOf(Screen.Mailbox)
        notice = message
        viewModelScope.launch(Dispatchers.IO) {
            File(getApplication<Application>().cacheDir, "attachments").deleteRecursively()
        }
    }

    // Runs an API call, turning failures into a notice. Returns null on failure.
    private suspend fun <T> attempt(block: suspend (ApiClient) -> T): T? {
        val c = api ?: return null
        return try {
            block(c)
        } catch (e: ApiException) {
            if (e.status != 401) notice = e.message
            null
        } catch (e: IOException) {
            notice = "Couldn't reach the server."
            null
        }
    }

    private fun loadAccount() {
        viewModelScope.launch {
            attempt { me = it.me() }
            attempt { tags = it.tags() }
            attempt { contacts = it.contacts() }
            // Quietly: a server from before signatures has none to offer
            try {
                signatures = api?.signatures().orEmpty().associate { it.address.lowercase() to it.text }
            } catch (_: ApiException) {
            } catch (_: IOException) {
            }
            refreshCounts()
        }
    }

    fun refreshCounts() {
        viewModelScope.launch {
            val c = api ?: return@launch
            try {
                inboxUnread = c.unreadCount()
                inboxes = c.inboxes()
            } catch (_: IOException) {
                // Counts are a nicety; the list shows connection problems
            }
        }
    }

    /** Addresses this account sends as (every inbox, for admins) */
    val sendable: List<String>
        get() {
            val own = me?.mailboxes.orEmpty().map { it.address.lowercase() }
            val all = if (me?.user?.isAdmin == true) inboxes.map { it.address.lowercase() } else emptyList()
            return (own + all).distinct().sorted()
        }

    /** Addresses that are this person's own, left out of reply-all */
    private val mine: Set<String>
        get() {
            val m = me ?: return emptySet()
            val own = m.mailboxes.orEmpty().map { it.address.lowercase() }
            val unheld = if (m.user.isAdmin) inboxes.filter { it.userId.isEmpty() || it.userId == m.user.id }
                .map { it.address.lowercase() } else emptyList()
            return (own + unheld).toSet()
        }

    // --- Navigation ---

    fun back(): Boolean {
        if (stack.size <= 1) return false
        when (stack.last()) {
            is Screen.Reader -> reader = null
            is Screen.Compose -> compose = null
            Screen.Mailbox -> Unit
        }
        stack = stack.dropLast(1)
        // Whatever is underneath shows again: bring back its state
        when (val top = stack.last()) {
            is Screen.Reader -> if (reader?.email?.id != top.email.id) reader = ReaderState(top.email).also(::loadContent)
            else -> Unit
        }
        return true
    }

    fun select(newView: MailView) {
        view = newView
        search = ""
        stack = listOf(Screen.Mailbox)
        reader = null
        compose = null
        reload()
    }

    // --- The list ---

    fun reload(pull: Boolean = false) {
        listJob?.cancel()
        refreshing = pull
        listJob = viewModelScope.launch {
            loading = true
            listError = null
            val c = api
            try {
                if (c != null) {
                    val page = c.listEmails(view.query(search) + mapOf("limit" to PAGE.toString(), "offset" to "0"))
                    emails.clear()
                    emails.addAll(page.emails.orEmpty())
                    total = page.total
                }
            } catch (e: ApiException) {
                if (e.status != 401) listError = e.message
            } catch (e: IOException) {
                listError = "Couldn't reach the server. Pull down to try again."
            } finally {
                loading = false
                refreshing = false
            }
        }
        if (pull) {
            refreshCounts()
            viewModelScope.launch { attempt { tags = it.tags() } }
        }
    }

    fun loadMore() {
        if (loading || emails.size >= total) return
        listJob = viewModelScope.launch {
            loading = true
            try {
                val c = api ?: return@launch
                val page = c.listEmails(view.query(search) + mapOf("limit" to PAGE.toString(), "offset" to emails.size.toString()))
                val have = emails.map { it.id }.toSet()
                emails.addAll(page.emails.orEmpty().filter { it.id !in have })
                total = page.total
            } catch (e: ApiException) {
                if (e.status != 401) listError = e.message
            } catch (e: IOException) {
                listError = "Couldn't reach the server."
            } finally {
                loading = false
            }
        }
    }

    private fun replaceEmail(updated: Email) {
        val i = emails.indexOfFirst { it.id == updated.id }
        if (i >= 0) emails[i] = updated
        reader?.let { if (it.email.id == updated.id) it.email = updated }
        stack = stack.map { if (it is Screen.Reader && it.email.id == updated.id) Screen.Reader(updated) else it }
    }

    // Whether a message still belongs in the list on screen
    private fun belongs(email: Email): Boolean {
        val folder = folderOf(email)
        return when {
            view.folder == "all" -> folder != "trash" && (!view.favorites || email.favorite) &&
                (view.tagId == null || email.tags.orEmpty().contains(view.tagId))
            else -> folder == view.folder && (!view.favorites || email.favorite)
        }
    }

    private fun withFlags(email: Email, add: List<String>, remove: List<String>): Email {
        val flags = (email.flags.orEmpty() - remove.toSet() + add).distinct()
        return email.copy(flags = flags)
    }

    // --- Actions on one message ---

    fun open(email: Email) {
        if (email.mailbox == "drafts") {
            // A draft opens in Compose to carry on
            viewModelScope.launch {
                val content = attempt { it.content(email.id) } ?: return@launch
                openCompose(Quote.continueDraft(email, content))
            }
            return
        }
        val state = ReaderState(email)
        reader = state
        stack = stack + Screen.Reader(email)
        loadContent(state)
        if (!email.isRead) setRead(email, true)
    }

    private fun loadContent(state: ReaderState) {
        viewModelScope.launch {
            val c = api ?: return@launch
            try {
                val content = c.content(state.email.id)
                state.inline = inlineImages(c, state.email.id, content)
                state.content = content
            } catch (e: ApiException) {
                if (e.status != 401) state.error = e.message
            } catch (e: IOException) {
                state.error = "Couldn't reach the server."
            }
        }
    }

    // Inline images (cid:) the HTML shows, fetched through the API and
    // embedded, so showing them contacts no one but maild
    private suspend fun inlineImages(c: ApiClient, id: String, content: Content): Map<String, String> {
        val html = content.html ?: return emptyMap()
        val wanted = HtmlHardener.inlineIds(html)
        if (wanted.isEmpty()) return emptyMap()
        val out = mutableMapOf<String, String>()
        var budget = MAX_INLINE_BYTES
        for (a in content.attachments.orEmpty()) {
            val cid = a.contentId ?: continue
            if (cid !in wanted || !a.contentType.startsWith("image/") || a.sizeBytes > budget) continue
            val bytes = try {
                c.attachmentBytes(id, a.index, budget)
            } catch (e: IOException) {
                null
            } ?: continue
            budget -= bytes.size
            val type = a.contentType.substringBefore(';').trim()
            out[cid] = "data:$type;base64," + withContext(Dispatchers.Default) {
                Base64.encodeToString(bytes, Base64.NO_WRAP)
            }
        }
        return out
    }

    fun setRead(email: Email, read: Boolean) {
        replaceEmail(if (read) withFlags(email, listOf("read"), emptyList()) else withFlags(email, emptyList(), listOf("read")))
        viewModelScope.launch {
            attempt { it.setRead(email.id, read) }
            refreshCounts()
        }
    }

    fun toggleFavorite(email: Email) {
        val on = !email.favorite
        replaceEmail(email.copy(favorite = on))
        viewModelScope.launch {
            if (attempt { it.setFavorite(email.id, on) } == null) replaceEmail(email)
            else if (!on && view.favorites) emails.removeAll { it.id == email.id }
        }
    }

    /**
     * Moves a message: "archive", "restore", "spam", "promotion", "inbox",
     * "trash" or "delete" (for good, from the trash). Leaves the reader.
     */
    fun move(email: Email, action: String) {
        val index = emails.indexOfFirst { it.id == email.id }
        val moved = when (action) {
            "archive" -> withFlags(email, listOf("archived"), listOf("spam", "promotion"))
            "inbox" -> withFlags(email, emptyList(), listOf("archived", "spam", "promotion"))
            "spam" -> withFlags(email, listOf("spam"), listOf("promotion"))
            "promotion" -> withFlags(email, listOf("promotion"), listOf("spam"))
            "trash" -> withFlags(email, listOf("deleted"), emptyList())
            "restore" -> withFlags(email, emptyList(), listOf("deleted"))
            else -> null
        }
        if (moved == null || !belongs(moved)) emails.removeAll { it.id == email.id } else replaceEmail(moved)
        if (stack.lastOrNull() is Screen.Reader) back()

        viewModelScope.launch {
            val ok = attempt {
                when (action) {
                    "trash" -> it.trash(email.id)
                    "delete" -> it.deleteForever(email.id)
                    else -> it.move(email.id, action)
                }
            }
            if (ok == null) {
                // Put it back where it was
                if (emails.none { it.id == email.id }) emails.add(index.coerceIn(0, emails.size), email)
                else replaceEmail(email)
            } else {
                notice = when (action) {
                    "archive" -> "Archived"
                    "trash" -> "Moved to Trash"
                    "delete" -> "Deleted for good"
                    "spam" -> "Moved to Spam"
                    "promotion" -> "Moved to Promotions"
                    "inbox", "restore" -> "Moved to Inbox"
                    else -> null
                }
            }
            refreshCounts()
        }
    }

    fun setTag(email: Email, tagId: String, on: Boolean) {
        val tags = email.tags.orEmpty()
        val updated = email.copy(tags = if (on) (tags + tagId).distinct() else tags - tagId)
        replaceEmail(updated)
        viewModelScope.launch {
            if (attempt { it.setTag(email.id, tagId, on) } == null) replaceEmail(email)
        }
    }

    fun createTag(email: Email, name: String, color: String) {
        viewModelScope.launch {
            val tag = attempt { it.createTag(name.trim(), color) } ?: return@launch
            tags = (tags + tag).sortedBy { it.name.lowercase() }
            setTag(reader?.email ?: email, tag.id, true)
        }
    }

    fun saveSender(content: Content) {
        val address = Addresses.address(content.from)
        if (address.isEmpty()) return
        if (contacts.any { it.email.equals(address, ignoreCase = true) }) {
            notice = "$address is already in your contacts"
            return
        }
        val name = Addresses.displayName(content.from).takeIf { !it.equals(address, ignoreCase = true) }.orEmpty()
        viewModelScope.launch {
            val saved = attempt { it.createContact(ContactInput(name, address)) } ?: return@launch
            contacts = (contacts + saved).sortedBy { (it.name.ifEmpty { it.email }).lowercase() }
            notice = "Saved ${saved.name.ifEmpty { saved.email }} to contacts"
        }
    }

    /** Downloads an attachment into the cache, for the system to open or share */
    suspend fun download(email: Email, index: Int, filename: String): File? {
        val c = api ?: return null
        val safe = filename.replace(Regex("[/\\\\\\p{Cntrl}]"), "_").trim('.', ' ').ifEmpty { "attachment-${index + 1}" }
        val dir = File(getApplication<Application>().cacheDir, "attachments/${email.id}/$index")
        val file = File(dir, safe)
        if (file.exists() && file.length() > 0) return file
        return try {
            withContext(Dispatchers.IO) { dir.mkdirs() }
            c.downloadAttachment(email.id, index, file)
            file
        } catch (e: ApiException) {
            file.delete()
            if (e.status != 401) notice = e.message
            null
        } catch (e: IOException) {
            file.delete()
            notice = "Couldn't download $filename."
            null
        }
    }

    // --- Compose ---

    fun openCompose(draft: ComposeDraft) {
        val choices = sendable
        val from = draft.from?.lowercase()?.takeIf { it in choices }
            ?: view.address?.takeIf { it in choices }
            ?: me?.mailboxes?.firstOrNull()?.address?.lowercase()
            ?: choices.firstOrNull()
            .orEmpty()
        val state = ComposeState(draft, from) { signatures[it.lowercase()] }
        compose = state
        stack = stack + Screen.Compose(draft)
        draft.forwarded?.let { fwd ->
            state.preparing = true
            viewModelScope.launch {
                val email = reader?.email
                for (a in fwd.attachments) {
                    val file = if (email != null && email.id == fwd.emailId) download(email, a.index, a.filename) else null
                    if (file != null) {
                        state.files += OutgoingFile(file.name, a.contentType, file.length()) { file.inputStream() }
                    }
                }
                state.preparing = false
            }
        }
    }

    fun reply(all: Boolean) {
        val r = reader ?: return
        val content = r.content ?: return
        openCompose(Quote.reply(r.email, content, mine, all))
    }

    fun forward() {
        val r = reader ?: return
        val content = r.content ?: return
        openCompose(Quote.forward(r.email, content, mine))
    }

    fun mailto(address: String) {
        openCompose(ComposeDraft(to = address))
    }

    fun addFile(uri: Uri) {
        val state = compose ?: return
        val resolver = getApplication<Application>().contentResolver
        var name = uri.lastPathSegment ?: "attachment"
        var size = -1L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { cur ->
            if (cur.moveToFirst()) {
                cur.getString(0)?.let { name = it }
                if (!cur.isNull(1)) size = cur.getLong(1)
            }
        }
        val type = resolver.getType(uri) ?: "application/octet-stream"
        val total = state.files.sumOf { it.size.coerceAtLeast(0) } + size.coerceAtLeast(0)
        if (total > MAX_ATTACHMENT_BYTES) {
            state.error = "Attachments are limited to 25 MB per message."
            return
        }
        state.files += OutgoingFile(name, type, size) {
            resolver.openInputStream(uri) ?: throw IOException("Couldn't read $name")
        }
    }

    private fun parts(state: ComposeState, withFiles: Boolean): List<FormPart> = buildList {
        add(FormPart.Field("from", state.from))
        add(FormPart.Field("to", state.to.trim().trimEnd(',').trim()))
        if (state.cc.isNotBlank()) add(FormPart.Field("cc", state.cc.trim().trimEnd(',').trim()))
        if (state.bcc.isNotBlank()) add(FormPart.Field("bcc", state.bcc.trim().trimEnd(',').trim()))
        add(FormPart.Field("subject", state.subject))
        add(FormPart.Field("body", Quote.html(state.body, state.draft, state.includeQuote)))
        state.draft.inReplyTo?.let { add(FormPart.Field("in_reply_to", it)) }
        if (state.draft.references.isNotEmpty()) {
            add(FormPart.Field("references", com.mailservice.app.data.json.encodeToString(state.draft.references)))
        }
        if (withFiles) {
            for (f in state.files) add(FormPart.FilePart("attachments", f.name, f.type, f.open))
        }
    }

    fun send() {
        val state = compose ?: return
        state.error = when {
            state.from.isEmpty() -> "You have no address that can send yet."
            Addresses.split(state.to).isEmpty() -> "Add at least one recipient."
            state.preparing -> "Attachments are still downloading."
            else -> null
        }
        if (state.error != null) return
        state.sending = true
        viewModelScope.launch {
            val c = api
            try {
                c?.sendEmail(parts(state, true))
                // A sent draft is done with; it stays recoverable in Trash
                state.replaces?.let { id -> attempt { it.trash(id) } }
                if (compose === state) back()
                notice = "Message sent"
                if (view.folder == "sent" || view.folder == "drafts") reload()
            } catch (e: ApiException) {
                state.error = e.message
            } catch (e: IOException) {
                state.error = e.message?.takeIf { it.startsWith("Couldn't read") } ?: "Couldn't reach the server. Not sent."
            } finally {
                state.sending = false
            }
        }
    }

    fun saveDraft(thenClose: Boolean) {
        val state = compose ?: return
        if (state.from.isEmpty()) {
            state.error = "You have no address that can send yet."
            return
        }
        state.sending = true
        viewModelScope.launch {
            try {
                val saved = api?.saveDraft(parts(state, false)) ?: return@launch
                state.replaces?.let { id -> attempt { it.trash(id) } }
                state.replaces = saved.ifEmpty { null }
                notice = "Draft saved"
                if (thenClose && compose === state) back()
                if (view.folder == "drafts") reload()
            } catch (e: ApiException) {
                state.error = e.message
            } catch (e: IOException) {
                state.error = "Couldn't reach the server. Draft not saved."
            } finally {
                state.sending = false
            }
        }
    }

    companion object {
        const val PAGE = 50
        const val MAX_ATTACHMENT_BYTES = 25L shl 20
        const val MAX_INLINE_BYTES = 8L shl 20
    }
}
