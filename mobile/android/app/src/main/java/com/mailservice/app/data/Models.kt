package com.mailservice.app.data

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The JSON maild answers with. Fields the apps don't use are left out; unknown
// keys are ignored, so a newer server stays compatible.

@Serializable
data class User(
    val id: String,
    val username: String,
    val email: String = "",
    val role: String = "user",
    val status: String = "active",
) {
    val isAdmin: Boolean get() = role == "admin"
}

@Serializable
data class LoginResponse(val token: String, val user: User)

@Serializable
data class Mailbox(
    val address: String,
    @SerialName("user_id") val userId: String = "",
)

@Serializable
data class Me(val user: User, val mailboxes: List<Mailbox>? = null)

// One address's mailbox; userId "" means no account holds it (admins read it)
@Serializable
data class Inbox(
    val address: String,
    val domain: String = "",
    @SerialName("user_id") val userId: String = "",
    val username: String? = null,
    val unread: Int = 0,
)

@Serializable
data class Email(
    val id: String,
    @SerialName("owner_id") val ownerId: String = "",
    val domain: String = "",
    val mailbox: String = "", // recipient address, "sent" or "drafts"
    val sender: String = "",
    val recipients: List<String>? = null,
    val subject: String = "",
    @SerialName("received_at") val receivedAt: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0,
    val flags: List<String>? = null,
    val favorite: Boolean = false,
    val tags: List<String>? = null, // IDs of the caller's tags on it
) {
    fun has(flag: String): Boolean = flags?.contains(flag) == true
    val isRead: Boolean get() = has("read")
}

@Serializable
data class EmailList(
    val emails: List<Email>? = null,
    val total: Int = 0,
    val limit: Int = 0,
    val offset: Int = 0,
)

@Serializable
data class UnreadCount(val inbox: Int = 0)

@Serializable
data class Attachment(
    val index: Int,
    val filename: String = "",
    @SerialName("content_type") val contentType: String = "application/octet-stream",
    @SerialName("size_bytes") val sizeBytes: Long = 0,
    @SerialName("content_id") val contentId: String? = null,
)

// A message decoded by maild (GET /api/emails/{id}/content)
@Serializable
data class Content(
    @SerialName("message_id") val messageId: String = "",
    @SerialName("in_reply_to") val inReplyTo: String? = null,
    val references: String? = null,
    val from: String = "",
    @SerialName("reply_to") val replyTo: String? = null,
    val to: String? = null,
    val cc: String? = null,
    val subject: String = "",
    val date: String? = null,
    val text: String = "",
    @SerialName("text_from_html") val textFromHtml: Boolean = false,
    val html: String? = null,
    val attachments: List<Attachment>? = null,
)

@Serializable
data class Tag(
    val id: String,
    val name: String,
    val color: String = "gray",
)

@Serializable
data class TagInput(val name: String, val color: String)

@Serializable
data class Contact(
    val id: String,
    val name: String = "",
    val email: String,
    val note: String = "",
)

// The account's signature for one address it sends from (written in the
// dashboard; text is the server's plain-text version of it)
@Serializable
data class Signature(val address: String, val text: String = "")

@Serializable
data class ContactInput(val name: String, val email: String, val note: String = "")

@Serializable
data class SavedDraft(val id: String = "")

@Serializable
data class LoginRequest(val username: String, val password: String, val code: String? = null)

// The colors a tag can have, in the dashboard's order
val TAG_COLORS = listOf("gray", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink")
const val TAG_NAME_MAX = 40
