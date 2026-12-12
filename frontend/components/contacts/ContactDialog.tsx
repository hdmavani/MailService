"use client"

import { useState } from "react"
import { Loader2 } from "lucide-react"
import { CONTACT_NAME_MAX, CONTACT_NOTE_MAX, type Contact } from "@/lib/api"
import { errorMessage } from "@/lib/format"
import { cn } from "@/lib/utils"
import { useContacts } from "@/lib/context/ContactsContext"
import { Button } from "@/components/ui/Button"
import { Dialog } from "@/components/ui/Dialog"
import { Field, FormMessage } from "@/components/ui/Field"
import { Input, fieldStyles } from "@/components/ui/Input"

// Saves a new contact, or edits the one given. `initial` fills in a new one
// from a message's sender. Mount it while it should show.
export function ContactDialog({
    contact,
    initial,
    onClose,
    onSaved,
}: {
    contact?: Contact | null
    initial?: { name?: string; email?: string }
    onClose: () => void
    onSaved?: (contact: Contact) => void
}) {
    const { create, update } = useContacts()
    const [name, setName] = useState(contact?.name ?? initial?.name ?? "")
    const [email, setEmail] = useState(contact?.email ?? initial?.email ?? "")
    const [note, setNote] = useState(contact?.note ?? "")
    const [saving, setSaving] = useState(false)
    const [error, setError] = useState<string | null>(null)

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault()
        setSaving(true)
        setError(null)
        try {
            const input = { name: name.trim(), email: email.trim(), note: note.trim() }
            const saved = contact ? await update(contact.id, input) : await create(input)
            onSaved?.(saved)
            onClose()
        } catch (err) {
            setError(errorMessage(err))
            setSaving(false)
        }
    }

    // Start in the first field still to fill in
    const focusEmail = !contact && !initial?.email && !!initial?.name

    return (
        <Dialog
            open
            onClose={onClose}
            title={contact ? "Edit contact" : "New contact"}
            description={
                contact
                    ? undefined
                    : "Saved contacts are offered as you type in To, Cc or Bcc. Only you see your contacts."
            }
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" form="contact-form" disabled={saving || !email.trim()}>
                        {saving && <Loader2 className="animate-spin" />}
                        {contact ? "Save" : "Save contact"}
                    </Button>
                </>
            }
        >
            <form id="contact-form" onSubmit={handleSubmit} className="space-y-4">
                <Field label="Name" htmlFor="contact-name">
                    <Input
                        id="contact-name"
                        placeholder="Priya Raman"
                        value={name}
                        maxLength={CONTACT_NAME_MAX}
                        onChange={(e) => setName(e.target.value)}
                        autoFocus={!focusEmail}
                        autoComplete="off"
                    />
                </Field>
                <Field label="Email address" htmlFor="contact-email">
                    {/* Plain text, not type="email": an address pasted as "Name <address>" is accepted */}
                    <Input
                        id="contact-email"
                        inputMode="email"
                        autoCapitalize="none"
                        autoCorrect="off"
                        spellCheck={false}
                        placeholder="priya@example.com"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                        autoFocus={focusEmail}
                        autoComplete="off"
                        required
                    />
                </Field>
                <Field label="Note" htmlFor="contact-note" hint="Optional. Who they are, to find them by: “Accountant”, “Landlord”.">
                    <textarea
                        id="contact-note"
                        rows={2}
                        value={note}
                        maxLength={CONTACT_NOTE_MAX}
                        onChange={(e) => setNote(e.target.value)}
                        className={cn(fieldStyles, "block resize-none px-2.5 py-1.5 leading-5")}
                    />
                </Field>
                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    )
}
