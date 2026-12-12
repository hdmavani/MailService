package com.mailservice.app.util

import com.mailservice.app.data.Contact

object Addresses {
    /** Splits an address list on the commas between addresses, not those in quotes or <> */
    fun split(list: String?): List<String> {
        if (list.isNullOrBlank()) return emptyList()
        val out = mutableListOf<String>()
        val cur = StringBuilder()
        var quoted = false
        var angle = false
        var escaped = false
        for (c in list) {
            when {
                escaped -> escaped = false
                c == '\\' && quoted -> escaped = true
                c == '"' -> quoted = !quoted
                c == '<' && !quoted -> angle = true
                c == '>' && !quoted -> angle = false
                (c == ',' || c == ';') && !quoted && !angle -> {
                    cur.toString().trim().takeIf { it.isNotEmpty() }?.let(out::add)
                    cur.clear()
                    continue
                }
            }
            cur.append(c)
        }
        cur.toString().trim().takeIf { it.isNotEmpty() }?.let(out::add)
        return out
    }

    /** The bare address of "Name <a@b>" or "a@b", lowercased */
    fun address(entry: String): String {
        val lt = entry.lastIndexOf('<')
        val gt = entry.lastIndexOf('>')
        val raw = if (lt >= 0 && gt > lt) entry.substring(lt + 1, gt) else entry
        return raw.trim().trim('"').lowercase()
    }

    /** The name to show for "Name <a@b>": the name, else the address */
    fun displayName(entry: String): String {
        val lt = entry.lastIndexOf('<')
        if (lt > 0) {
            val name = entry.substring(0, lt).trim().trim('"').trim()
            if (name.isNotEmpty()) return name
        }
        return address(entry).ifEmpty { entry.trim() }
    }

    /**
     * A contact as written in To, Cc or Bcc: the bare address or
     * `Name <address>`, the name quoted when it holds characters that mean
     * something in an address list. Same as the dashboard's formatRecipient.
     */
    fun format(contact: Contact): String {
        val name = contact.name.trim()
        if (name.isEmpty()) return contact.email
        val plain = !Regex("[()<>\\[\\]:;@\\\\,.\"]").containsMatchIn(name)
        val shown = if (plain) name else "\"" + name.replace("\\", "\\\\").replace("\"", "\\\"") + "\""
        return "$shown <${contact.email}>"
    }

    /** The text being typed after the last separator, to suggest contacts for */
    fun lastToken(field: String): String = field.substringAfterLast(',').substringAfterLast(';').trim()

    /** The field with its last token replaced by a chosen contact, ready for the next */
    fun replaceLastToken(field: String, contact: Contact): String {
        val cut = maxOf(field.lastIndexOf(','), field.lastIndexOf(';'))
        val head = if (cut >= 0) field.substring(0, cut + 1).trimEnd() + " " else ""
        return head + format(contact) + ", "
    }

    /** Contacts whose name or address contains the query, best first */
    fun suggest(contacts: List<Contact>, query: String, already: String, limit: Int = 5): List<Contact> {
        val q = query.trim().lowercase()
        if (q.isEmpty()) return emptyList()
        val taken = split(already).map(::address).toSet()
        return contacts.asSequence()
            .filter { it.email.lowercase() !in taken }
            .filter { it.email.lowercase().contains(q) || it.name.lowercase().contains(q) }
            .sortedBy { c ->
                when {
                    c.name.lowercase().startsWith(q) || c.email.lowercase().startsWith(q) -> 0
                    else -> 1
                }
            }
            .take(limit)
            .toList()
    }
}
