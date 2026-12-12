"use client"

import { useState } from "react"
import { Ban, Loader2 } from "lucide-react"
import { BlockedAPI, notifyMailChanged, notifyUnreadChanged } from "@/lib/api"
import { errorMessage } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Dialog } from "@/components/ui/Dialog"
import { Button } from "@/components/ui/Button"
import { FormMessage } from "@/components/ui/Field"
import { useToast } from "@/components/ui/Toast"

// Domains anyone can sign up at: blocking all of gmail.com would block
// strangers, so the whole-domain choice isn't the default there
const SHARED_DOMAINS = new Set([
    "gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com", "yahoo.com", "icloud.com",
    "me.com", "aol.com", "proton.me", "protonmail.com", "gmx.com", "zoho.com", "yandex.com", "mail.com",
])

// Blocks one sender, or everyone at their domain. Their mail keeps arriving
// and is filed under Spam, along with what's already here.
export function BlockSenderDialog({ address, onClose, onBlocked }: { address: string; onClose: () => void; onBlocked?: () => void }) {
    const domain = address.split("@")[1] ?? ""
    const [scope, setScope] = useState<"address" | "domain">("address")
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState("")
    const toast = useToast()

    const block = async () => {
        setBusy(true)
        setError("")
        try {
            const res = await BlockedAPI.add(scope === "domain" ? domain : address)
            toast({
                title: `Blocked ${scope === "domain" ? "everyone at " + domain : address}`,
                description: res.moved
                    ? `${res.moved} message${res.moved === 1 ? "" : "s"} moved to Spam.`
                    : "Their mail will go to Spam.",
            })
            notifyMailChanged()
            notifyUnreadChanged()
            onClose()
            onBlocked?.()
        } catch (err) {
            setError(errorMessage(err))
            setBusy(false)
        }
    }

    const option = (value: "address" | "domain", title: string, hint: string) => (
        <label
            className={cn(
                "flex cursor-pointer items-start gap-3 rounded-lg border px-3 py-2.5 text-[13px] transition-colors",
                scope === value ? "border-destructive/40 bg-destructive/5" : "hover:bg-accent/40"
            )}
        >
            <input
                type="radio"
                name="block-scope"
                className="mt-0.5 accent-[hsl(var(--destructive))]"
                checked={scope === value}
                onChange={() => setScope(value)}
            />
            <span className="min-w-0">
                <span className="block break-all font-medium">{title}</span>
                <span className="block text-xs text-muted-foreground">{hint}</span>
            </span>
        </label>
    )

    return (
        <Dialog
            open
            onClose={onClose}
            title="Block this sender?"
            description="Their mail is still kept, but goes to Spam instead of your inbox. You can unblock them in Settings → Blocked senders."
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button variant="destructive" onClick={block} disabled={busy} autoFocus>
                        {busy ? <Loader2 className="animate-spin" /> : <Ban />}
                        Block
                    </Button>
                </>
            }
        >
            <div className="space-y-2">
                {option("address", address, "Only this address")}
                {domain &&
                    option(
                        "domain",
                        `Everyone at ${domain}`,
                        SHARED_DOMAINS.has(domain.toLowerCase())
                            ? `${domain} is a public mail service: this blocks everyone who uses it`
                            : "Every address on this domain and its subdomains"
                    )}
                {error && <FormMessage>{error}</FormMessage>}
            </div>
        </Dialog>
    )
}
