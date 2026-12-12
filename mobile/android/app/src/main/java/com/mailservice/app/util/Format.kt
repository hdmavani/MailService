package com.mailservice.app.util

import com.mailservice.app.data.Email
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

object Dates {
    private fun parseIso(iso: String): ZonedDateTime? = try {
        OffsetDateTime.parse(iso).atZoneSameInstant(ZoneId.systemDefault())
    } catch (e: Exception) {
        null
    }

    /** A list's date: the time today, the day this year, else the full date */
    fun short(iso: String, today: LocalDate = LocalDate.now()): String {
        val t = parseIso(iso) ?: return ""
        return when {
            t.toLocalDate() == today -> t.format(DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT))
            t.year == today.year -> t.format(DateTimeFormatter.ofPattern("MMM d", Locale.getDefault()))
            else -> t.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.SHORT))
        }
    }

    /** The reader's date and time */
    fun long(iso: String): String {
        val t = parseIso(iso) ?: return iso
        return t.format(DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT))
    }

    /** The date a quote header names: the Date header, else when it arrived */
    fun quoteDate(header: String?, receivedAt: String): String {
        if (!header.isNullOrBlank()) {
            try {
                val t = ZonedDateTime.parse(header.trim().replace(Regex("\\s*\\(.*\\)$"), ""), DateTimeFormatter.RFC_1123_DATE_TIME)
                return long(t.toOffsetDateTime().toString())
            } catch (e: Exception) {
                return header.trim()
            }
        }
        return long(receivedAt)
    }
}

/** The folder a message is in now; same precedence as the server's listings */
fun folderOf(email: Email): String = when {
    email.has("deleted") -> "trash"
    email.mailbox == "sent" -> "sent"
    email.mailbox == "drafts" -> "drafts"
    email.has("spam") -> "spam"
    email.has("archived") || email.mailbox == "archive" -> "archive"
    email.has("promotion") -> "promotions"
    else -> "inbox"
}

fun humanSize(bytes: Long): String = when {
    bytes < 1024 -> "$bytes B"
    bytes < 1024 * 1024 -> "${(bytes + 512) / 1024} KB"
    else -> String.format(Locale.US, "%.1f MB", bytes / (1024.0 * 1024.0))
}
