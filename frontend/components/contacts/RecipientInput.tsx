"use client"

import { useId, useState } from "react"
import { formatRecipient, type Contact } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useContacts } from "@/lib/context/ContactsContext"
import { Avatar } from "@/components/ui/Avatar"

const MAX_SUGGESTIONS = 6

// Where the recipient being typed starts: after the last comma that isn't
// inside a quoted name ("Shah, Dev" <dev@example.com> is one recipient)
function tokenStart(value: string): number {
    let quoted = false
    let start = 0
    for (let i = 0; i < value.length; i++) {
        const ch = value[i]
        if (ch === "\\" && quoted) i++
        else if (ch === '"') quoted = !quoted
        else if (ch === "," && !quoted) start = i + 1
    }
    return start
}

// Contacts that fit what is being typed, the closest first: a name or
// address that starts with it, then a later word of the name, then anywhere
// in the name or address, then the note ("accountant")
function suggest(contacts: Contact[], value: string): Contact[] {
    const start = tokenStart(value)
    const typed = value.slice(start).trim().toLowerCase()
    if (!typed) return []
    const already = value.slice(0, start).toLowerCase()

    const rank = (c: Contact) => {
        const name = c.name.toLowerCase()
        if (name.startsWith(typed) || c.email.startsWith(typed)) return 0
        if (name.split(/\s+/).some((word) => word.startsWith(typed))) return 1
        if (name.includes(typed) || c.email.includes(typed)) return 2
        if (c.note.toLowerCase().includes(typed)) return 3
        return -1
    }
    return contacts
        .map((contact) => ({ contact, rank: rank(contact) }))
        .filter(({ contact, rank }) => rank >= 0 && !already.includes(contact.email))
        .sort((a, b) => a.rank - b.rank)
        .slice(0, MAX_SUGGESTIONS)
        .map(({ contact }) => contact)
}

interface RecipientInputProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, "value" | "onChange"> {
    value: string
    onChange: (value: string) => void
}

// A To, Cc or Bcc field: plain text holding addresses separated by commas,
// which offers your saved contacts as you type one. Arrow keys choose, Enter
// or Tab takes the choice, Escape puts the list away.
export function RecipientInput({ value, onChange, className, onKeyDown, onBlur, onFocus, ...props }: RecipientInputProps) {
    const { contacts } = useContacts()
    const listId = useId()
    const [focused, setFocused] = useState(false)
    // Typing in the middle of the field isn't adding a recipient
    const [atEnd, setAtEnd] = useState(true)
    const [active, setActive] = useState(0)
    // The text the list was put away for; typing more brings it back
    const [dismissed, setDismissed] = useState<string | null>(null)

    const suggestions = focused && atEnd && dismissed !== value ? suggest(contacts, value) : []
    const open = suggestions.length > 0
    const index = Math.min(active, suggestions.length - 1)

    const pick = (contact: Contact) => {
        const before = value.slice(0, tokenStart(value)).trimEnd()
        const next = `${before ? `${before} ` : ""}${formatRecipient(contact)}, `
        onChange(next)
        setActive(0)
        setAtEnd(true)
    }

    return (
        <div className="relative min-w-0 flex-1">
            {/* Plain text, not type="email": several addresses and "Name <address>" are valid here */}
            <input
                {...props}
                role="combobox"
                aria-expanded={open}
                aria-controls={listId}
                aria-autocomplete="list"
                aria-activedescendant={open ? `${listId}-${index}` : undefined}
                inputMode="email"
                autoCapitalize="none"
                autoCorrect="off"
                autoComplete="off"
                spellCheck={false}
                className={className}
                value={value}
                onChange={(e) => {
                    onChange(e.target.value)
                    setAtEnd(e.target.selectionStart === e.target.value.length)
                    setActive(0)
                }}
                onFocus={(e) => {
                    setFocused(true)
                    onFocus?.(e)
                }}
                onBlur={(e) => {
                    setFocused(false)
                    onBlur?.(e)
                }}
                onKeyDown={(e) => {
                    if (open) {
                        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                            e.preventDefault()
                            const step = e.key === "ArrowDown" ? 1 : -1
                            setActive((index + step + suggestions.length) % suggestions.length)
                            return
                        }
                        if (e.key === "Enter" || e.key === "Tab") {
                            // Enter would send the message; here it takes the suggestion
                            e.preventDefault()
                            pick(suggestions[index])
                            return
                        }
                        if (e.key === "Escape") {
                            e.preventDefault()
                            e.stopPropagation()
                            setDismissed(value)
                            return
                        }
                    }
                    onKeyDown?.(e)
                }}
            />
            {open && (
                <ul
                    id={listId}
                    role="listbox"
                    aria-label="Contacts"
                    className="absolute left-0 right-0 top-full z-10 mt-2 overflow-hidden rounded-lg border bg-popover p-1 text-popover-foreground shadow-xl shadow-black/20"
                >
                    {suggestions.map((contact, i) => (
                        <li
                            key={contact.id}
                            id={`${listId}-${i}`}
                            role="option"
                            aria-selected={i === index}
                            // Keeps the caret in the field, so the list doesn't close before the click lands
                            onMouseDown={(e) => e.preventDefault()}
                            onClick={() => pick(contact)}
                            onMouseEnter={() => setActive(i)}
                            className={cn(
                                "flex cursor-pointer items-center gap-2.5 rounded-md px-2 py-1.5 text-[13px]",
                                i === index && "bg-accent"
                            )}
                        >
                            <Avatar fallback={(contact.name || contact.email).slice(0, 1)} seed={contact.email} className="h-6 w-6 text-[10px]" />
                            <span className="min-w-0 flex-1 truncate">
                                <span className="font-medium">{contact.name || contact.email}</span>
                                {contact.name && <span className="ml-1.5 text-muted-foreground">{contact.email}</span>}
                            </span>
                            {contact.note && (
                                <span className="hidden max-w-[35%] shrink-0 truncate text-xs text-muted-foreground sm:block">{contact.note}</span>
                            )}
                        </li>
                    ))}
                </ul>
            )}
        </div>
    )
}
