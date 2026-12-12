"use client"

import type { Address, Email as ParsedEmail } from "postal-mime"
import { ShieldAlert, ShieldCheck } from "lucide-react"
import type { Email } from "@/lib/api"
import { formatBytes, formatDateTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { CopyButton } from "@/components/ui/CopyButton"

// Every mailbox in an address list, groups flattened
function flatten(list?: Address[]): { name: string; address: string }[] {
    return (list ?? []).flatMap((a) => (a.address ? [{ name: a.name, address: a.address }] : a.group ?? []))
}

function People({ list }: { list?: Address[] }) {
    const people = flatten(list)
    return (
        <span className="flex flex-col gap-0.5">
            {people.map((p, i) => (
                <span key={i} className="break-all">
                    {p.name ? (
                        <>
                            <span className="text-foreground">{p.name}</span>{" "}
                            <span className="text-muted-foreground">&lt;{p.address}&gt;</span>
                        </>
                    ) : (
                        <span className="text-foreground">{p.address}</span>
                    )}
                </span>
            ))}
        </span>
    )
}

// SPF, DKIM and DMARC as the receiving side recorded them, from
// Authentication-Results (Cloudflare adds it on arrival)
function authChecks(parsed: ParsedEmail): { name: string; result: string }[] {
    const header = parsed.headers.find((h) => h.key === "authentication-results")?.value ?? ""
    return ["spf", "dkim", "dmarc"]
        .map((name) => ({ name, result: header.match(new RegExp(`\\b${name}=([a-z]+)`, "i"))?.[1]?.toLowerCase() ?? "" }))
        .filter((c) => c.result)
}

// The full header fields of one message, shown on request under the sender
// line. Only fields the message has are listed.
export function HeaderDetails({ email, parsed, attachmentCount }: { email: Email; parsed: ParsedEmail; attachmentCount: number }) {
    const checks = authChecks(parsed)
    const rows: [string, React.ReactNode][] = []

    if (parsed.from) rows.push(["From", <People key="from" list={[parsed.from]} />])
    if (parsed.sender && flatten([parsed.sender])[0]?.address !== flatten([parsed.from!])[0]?.address)
        rows.push(["Sender", <People key="sender" list={[parsed.sender]} />])
    if (parsed.replyTo?.length) rows.push(["Reply-To", <People key="reply" list={parsed.replyTo} />])
    if (parsed.to?.length) rows.push(["To", <People key="to" list={parsed.to} />])
    if (parsed.cc?.length) rows.push(["Cc", <People key="cc" list={parsed.cc} />])
    if (parsed.bcc?.length) rows.push(["Bcc", <People key="bcc" list={parsed.bcc} />])
    rows.push(["Date", <span key="date" className="text-foreground">{formatDateTime(parsed.date || email.received_at)}</span>])
    if (email.mailbox.includes("@")) rows.push(["Received at", <span key="mbox" className="text-foreground">{email.mailbox}</span>])
    if (parsed.returnPath) rows.push(["Mailed by", <span key="rp" className="break-all text-foreground">{parsed.returnPath}</span>])
    if (checks.length)
        rows.push([
            "Security",
            <span key="auth" className="flex flex-wrap gap-1.5">
                {checks.map((c) => {
                    const ok = c.result === "pass"
                    const Icon = ok ? ShieldCheck : ShieldAlert
                    return (
                        <span
                            key={c.name}
                            className={cn(
                                "inline-flex h-5 items-center gap-1 rounded-full border px-2 text-[11px] font-medium uppercase",
                                ok ? "border-success/20 bg-success/10 text-success" : "border-warning/25 bg-warning/10 text-warning"
                            )}
                        >
                            <Icon className="h-3 w-3" />
                            {c.name} {c.result}
                        </span>
                    )
                })}
            </span>,
        ])
    rows.push([
        "Size",
        <span key="size" className="text-foreground">
            {formatBytes(email.size_bytes)}
            {attachmentCount > 0 && ` · ${attachmentCount} attachment${attachmentCount === 1 ? "" : "s"}`}
        </span>,
    ])
    const messageId = parsed.messageId || email.message_id
    if (messageId)
        rows.push([
            "Message-ID",
            <span key="mid" className="flex items-start gap-1">
                <code className="min-w-0 break-all font-mono text-xs text-foreground">{messageId}</code>
                <span className="-my-1 shrink-0"><CopyButton value={messageId} label="Copy Message-ID" /></span>
            </span>,
        ])
    if (parsed.inReplyTo)
        rows.push(["In reply to", <code key="irt" className="break-all font-mono text-xs text-foreground">{parsed.inReplyTo}</code>])

    return (
        <dl className="mt-3 grid grid-cols-[6.5rem_minmax(0,1fr)] gap-x-4 gap-y-2 rounded-lg border bg-muted/30 px-4 py-3 text-[13px] leading-5 animate-fade-in">
            {rows.map(([label, value]) => (
                <div key={label} className="contents">
                    <dt className="text-muted-foreground">{label}</dt>
                    <dd className="min-w-0">{value}</dd>
                </div>
            ))}
        </dl>
    )
}
