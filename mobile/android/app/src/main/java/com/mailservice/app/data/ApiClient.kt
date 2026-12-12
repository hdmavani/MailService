package com.mailservice.app.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.net.URLEncoder
import java.util.UUID

// An error maild answered with. Its message is the plain text maild sent,
// which is written for people.
// twoFactor: sign-in needs a code from the authenticator app (or the one
// sent was wrong); the server says so with X-Two-Factor
class ApiException(
    val status: Int,
    message: String,
    val retryAfter: Int? = null,
    val twoFactor: Boolean = false,
) : IOException(message)

// The server address as typed, checked and normalized: https, or http only
// for a maild on this machine or the emulator's host
object ServerAddress {
    private val devHosts = setOf("localhost", "127.0.0.1", "10.0.2.2")

    fun normalize(input: String): String {
        var s = input.trim().trimEnd('/')
        require(s.isNotEmpty()) { "Enter your server's address." }
        if (!s.contains("://")) s = "https://$s"
        val uri = try {
            URI(s)
        } catch (e: Exception) {
            throw IllegalArgumentException("That isn't a valid address.")
        }
        val scheme = uri.scheme?.lowercase()
        val host = uri.host?.lowercase() ?: throw IllegalArgumentException("That isn't a valid address.")
        when {
            scheme == "https" -> Unit
            scheme == "http" && host in devHosts -> Unit
            scheme == "http" -> throw IllegalArgumentException("Use https://. Plain http is only for a server on this device.")
            else -> throw IllegalArgumentException("Use an https:// address.")
        }
        // The dashboard's address may be pasted with a path: keep only the origin
        val port = if (uri.port != -1) ":${uri.port}" else ""
        return "$scheme://$host$port"
    }
}

// A part of a multipart/form-data body
sealed class FormPart {
    data class Field(val name: String, val value: String) : FormPart()
    data class FilePart(
        val name: String,
        val filename: String,
        val contentType: String,
        val open: () -> InputStream,
    ) : FormPart()
}

val json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
}

/**
 * Calls maild's REST API with the session token. Every call runs on the IO
 * dispatcher. A 401 means the session ended: onUnauthorized runs before the
 * error is thrown, so the app can return to sign-in.
 */
class ApiClient(
    val server: String,
    private val token: String?,
    private val onUnauthorized: () -> Unit = {},
) {
    private fun url(path: String): URL = URL(server + path)

    private suspend fun <T> call(
        method: String,
        path: String,
        contentType: String? = null,
        writeBody: ((OutputStream) -> Unit)? = null,
        streaming: Boolean = false,
        read: (InputStream) -> T,
    ): T = withContext(Dispatchers.IO) {
        val conn = url(path).openConnection() as HttpURLConnection
        try {
            conn.requestMethod = method
            conn.connectTimeout = 20_000
            conn.readTimeout = if (streaming) 600_000 else 60_000
            conn.instanceFollowRedirects = false // never carry the token elsewhere
            conn.useCaches = false
            conn.setRequestProperty("Accept", "application/json")
            if (token != null) conn.setRequestProperty("Authorization", "Bearer $token")
            if (writeBody != null) {
                conn.doOutput = true
                if (contentType != null) conn.setRequestProperty("Content-Type", contentType)
                if (streaming) conn.setChunkedStreamingMode(0)
                conn.outputStream.use { writeBody(it) }
            }
            val status = conn.responseCode
            if (status !in 200..299) {
                val message = (conn.errorStream ?: conn.inputStreamOrNull())
                    ?.use { it.readBytes().decodeToString(throwOnInvalidSequence = false) }
                    ?.trim()
                    .orEmpty()
                    .take(500)
                val retryAfter = conn.getHeaderField("Retry-After")?.toIntOrNull()
                if (status == 401 && token != null) onUnauthorized()
                val twoFactor = conn.getHeaderField("X-Two-Factor") == "required"
                throw ApiException(status, message.ifEmpty { defaultMessage(status) }, retryAfter, twoFactor)
            }
            conn.inputStream.use(read)
        } finally {
            conn.disconnect()
        }
    }

    private fun HttpURLConnection.inputStreamOrNull(): InputStream? = try {
        inputStream
    } catch (e: IOException) {
        null
    }

    private fun defaultMessage(status: Int) = when (status) {
        401 -> "Your session ended. Sign in again."
        403 -> "You don't have access to that."
        404 -> "Not found."
        413 -> "That's too large to send."
        429 -> "Too many requests. Try again shortly."
        in 500..599 -> "The server had a problem ($status)."
        else -> "Request failed ($status)."
    }

    private suspend inline fun <reified T> get(path: String): T =
        call("GET", path) { json.decodeFromString<T>(it.readBytes().decodeToString()) }

    private suspend fun send(method: String, path: String) {
        call(method, path) { it.readBytes() }
    }

    private suspend inline fun <reified B, reified T> sendJson(method: String, path: String, body: B): T {
        val bytes = json.encodeToString(body).toByteArray()
        return call(method, path, "application/json", { it.write(bytes) }) {
            json.decodeFromString<T>(it.readBytes().decodeToString())
        }
    }

    private suspend fun multipart(path: String, parts: List<FormPart>): ByteArray {
        val boundary = "----MailService" + UUID.randomUUID().toString().replace("-", "")
        return call("POST", path, "multipart/form-data; boundary=$boundary", { out ->
            writeMultipart(out, boundary, parts)
        }, streaming = true) { it.readBytes() }
    }

    // --- Session ---

    // code: from the authenticator app, or a recovery code, for accounts with
    // two-step sign-in; sent again together with the password
    suspend fun login(username: String, password: String, code: String? = null): LoginResponse =
        sendJson("POST", "/api/login", LoginRequest(username, password, code?.takeIf { it.isNotBlank() }))

    suspend fun logout() = send("POST", "/api/logout")

    suspend fun me(): Me = get("/api/me")

    suspend fun inboxes(): List<Inbox> = get<List<Inbox>?>("/api/inboxes").orEmpty()

    // --- Mail ---

    suspend fun listEmails(query: Map<String, String>): EmailList = get("/api/emails" + queryString(query))

    suspend fun unreadCount(): Int = get<UnreadCount>("/api/emails/unread-count").inbox

    suspend fun content(id: String): Content = get("/api/emails/${seg(id)}/content")

    suspend fun attachmentBytes(id: String, index: Int, maxBytes: Long): ByteArray? =
        call("GET", "/api/emails/${seg(id)}/attachments/$index", streaming = true) { input ->
            val buf = java.io.ByteArrayOutputStream()
            val chunk = ByteArray(16 * 1024)
            var total = 0L
            while (true) {
                val n = input.read(chunk)
                if (n < 0) break
                total += n
                if (total > maxBytes) return@call null
                buf.write(chunk, 0, n)
            }
            buf.toByteArray()
        }

    suspend fun downloadAttachment(id: String, index: Int, to: File) {
        call("GET", "/api/emails/${seg(id)}/attachments/$index", streaming = true) { input ->
            to.outputStream().use { input.copyTo(it) }
        }
    }

    suspend fun setRead(id: String, read: Boolean) = send(if (read) "POST" else "DELETE", "/api/emails/${seg(id)}/read")

    suspend fun setFavorite(id: String, on: Boolean) =
        send(if (on) "POST" else "DELETE", "/api/emails/${seg(id)}/favorite")

    // "archive", "restore", "spam", "promotion" or "inbox"
    suspend fun move(id: String, action: String) = send("POST", "/api/emails/${seg(id)}/$action")

    suspend fun trash(id: String) = send("DELETE", "/api/emails/${seg(id)}")

    suspend fun deleteForever(id: String) = send("DELETE", "/api/emails/${seg(id)}/permanent")

    suspend fun sendEmail(parts: List<FormPart>) {
        multipart("/api/emails/send", parts)
    }

    // Returns the new draft's ID
    suspend fun saveDraft(parts: List<FormPart>): String {
        val res = multipart("/api/emails/draft", parts).decodeToString()
        return json.decodeFromString<SavedDraft>(res).id
    }

    // --- Tags and contacts ---

    suspend fun tags(): List<Tag> = get<List<Tag>?>("/api/tags").orEmpty()

    suspend fun createTag(name: String, color: String): Tag = sendJson("POST", "/api/tags", TagInput(name, color))

    suspend fun setTag(id: String, tagId: String, on: Boolean) =
        send(if (on) "POST" else "DELETE", "/api/emails/${seg(id)}/tags/${seg(tagId)}")

    suspend fun signatures(): List<Signature> = get<List<Signature>?>("/api/signatures").orEmpty()

    suspend fun contacts(): List<Contact> = get<List<Contact>?>("/api/contacts").orEmpty()

    suspend fun createContact(input: ContactInput): Contact = sendJson("POST", "/api/contacts", input)

    companion object {
        fun seg(s: String): String = URLEncoder.encode(s, "UTF-8").replace("+", "%20")

        fun queryString(query: Map<String, String>): String {
            val pairs = query.filterValues { it.isNotEmpty() }
            if (pairs.isEmpty()) return ""
            return "?" + pairs.entries.joinToString("&") { (k, v) -> "${seg(k)}=${seg(v)}" }
        }

        fun writeMultipart(out: OutputStream, boundary: String, parts: List<FormPart>) {
            val crlf = "\r\n"
            fun quoted(s: String) = s.replace("\"", "%22").replace("\r", "").replace("\n", "")
            for (part in parts) {
                out.write("--$boundary$crlf".toByteArray())
                when (part) {
                    is FormPart.Field -> {
                        out.write("Content-Disposition: form-data; name=\"${quoted(part.name)}\"$crlf$crlf".toByteArray())
                        out.write(part.value.toByteArray())
                    }
                    is FormPart.FilePart -> {
                        out.write(
                            ("Content-Disposition: form-data; name=\"${quoted(part.name)}\"; " +
                                "filename=\"${quoted(part.filename)}\"$crlf").toByteArray()
                        )
                        out.write("Content-Type: ${quoted(part.contentType)}$crlf$crlf".toByteArray())
                        part.open().use { it.copyTo(out) }
                    }
                }
                out.write(crlf.toByteArray())
            }
            out.write("--$boundary--$crlf".toByteArray())
        }
    }
}
