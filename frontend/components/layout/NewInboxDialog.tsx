"use client"

import { useEffect, useState } from "react"
import { Loader2 } from "lucide-react"
import { AdminAPI, type AdminUser, type Domain, type Inbox } from "@/lib/api"
import { errorMessage } from "@/lib/format"
import { Button } from "@/components/ui/Button"
import { Dialog } from "@/components/ui/Dialog"
import { Field, FormMessage, Select } from "@/components/ui/Field"
import { Input } from "@/components/ui/Input"

// Creates an address on a domain. It can go to an account, or to no one, in
// which case admins read it and send as it.
export function NewInboxDialog({
    domain,
    onClose,
    onCreated,
}: {
    domain: Domain | null
    onClose: () => void
    onCreated: (inbox: Inbox) => void
}) {
    const [local, setLocal] = useState("")
    const [userId, setUserId] = useState("")
    const [users, setUsers] = useState<AdminUser[]>([])
    const [saving, setSaving] = useState(false)
    const [error, setError] = useState<string | null>(null)

    useEffect(() => {
        if (!domain) return
        AdminAPI.listUsers()
            .then((all) => setUsers(all.filter((u) => u.status === "active")))
            .catch(() => setUsers([]))
    }, [domain])

    const close = () => {
        setLocal("")
        setUserId("")
        setError(null)
        onClose()
    }

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault()
        if (!domain) return
        setSaving(true)
        setError(null)
        try {
            const inbox = await AdminAPI.createInbox({
                address: `${local.trim()}@${domain.name}`,
                user_id: userId || undefined,
            })
            setLocal("")
            setUserId("")
            onCreated(inbox)
        } catch (err) {
            setError(errorMessage(err))
        } finally {
            setSaving(false)
        }
    }

    return (
        <Dialog
            open={domain !== null}
            onClose={close}
            title={domain ? `New inbox on ${domain.name}` : "New inbox"}
            description="Mail to this address shows up here as soon as the domain is connected to Cloudflare."
            footer={
                <>
                    <Button variant="ghost" onClick={close}>Cancel</Button>
                    <Button type="submit" form="new-inbox" disabled={saving || !local.trim()}>
                        {saving && <Loader2 className="animate-spin" />}
                        Create inbox
                    </Button>
                </>
            }
        >
            <form id="new-inbox" onSubmit={handleSubmit} className="space-y-4">
                <Field label="Address" htmlFor="inbox-local">
                    <div className="flex items-center gap-2">
                        <Input
                            id="inbox-local"
                            placeholder="sales"
                            value={local}
                            onChange={(e) => setLocal(e.target.value.replace(/@.*$/, ""))}
                            autoFocus
                            autoComplete="off"
                        />
                        <span className="shrink-0 text-[13px] text-muted-foreground">@{domain?.name}</span>
                    </div>
                </Field>
                <Field
                    label="Who reads it"
                    htmlFor="inbox-user"
                    hint="With no one, only admins read it and send as it. You can give it to someone later in Admin."
                >
                    <Select id="inbox-user" value={userId} onChange={(e) => setUserId(e.target.value)}>
                        <option value="">No one (managed by admins)</option>
                        {users.map((u) => (
                            <option key={u.id} value={u.id}>
                                {u.username}
                                {u.role === "admin" ? " (admin)" : ""}
                            </option>
                        ))}
                    </Select>
                </Field>
                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    )
}
