"use client"

import { useEffect, useState } from "react"
import PostalMime, { type Attachment, type Email as ParsedEmail } from "postal-mime"

import { MailServiceAPI, type Email } from "@/lib/api"
import { decodeMimeWords, displayName, errorMessage, formatDateTime, parseAddress } from "@/lib/format"
import { inlineImages, mailboxOf } from "@/lib/parsedMail"
import { cn } from "@/lib/utils"
import { Avatar } from "@/components/ui/Avatar"
import { Skeleton } from "@/components/ui/Skeleton"
import { AttachmentList } from "./AttachmentList"
import { MessageBody } from "./MessageBody"

interface Loaded {
    parsed: ParsedEmail
    html?: string
    attachments: Attachment[]
}

// Another message of the open conversation: one line until it's clicked,
// then its body, fetched only then
export function ThreadMessage({ email }: { email: Email }) {
    const [open, setOpen] = useState(false)
    const [loaded, setLoaded] = useState<Loaded | null>(null)
    const [error, setError] = useState<string | null>(null)

    useEffect(() => {
        if (!open || loaded) return
        let cancelled = false
        setError(null)
        MailServiceAPI.getRawEmail(email.id)
            .then(async (raw) => {
                const parsed = await new PostalMime().parse(raw)
                if (!cancelled) setLoaded({ parsed, ...inlineImages(parsed) })
            })
            .catch((err) => {
                if (!cancelled) setError(errorMessage(err))
            })
        return () => {
            cancelled = true
        }
    }, [open, loaded, email.id])

    const from = (loaded && mailboxOf(loaded.parsed.from)) || parseAddress(decodeMimeWords(email.sender || ""))
    const to = (email.recipients ?? []).map((r) => {
        const a = parseAddress(decodeMimeWords(r))
        return a.name || a.address
    })

    return (
        <div className={cn("border-b", open && "pb-5")}>
            <button
                type="button"
                onClick={() => setOpen((v) => !v)}
                aria-expanded={open}
                className="flex w-full items-center gap-3 py-3 text-left text-[13px] leading-5"
            >
                <Avatar fallback={(from.name || from.address || "?").slice(0, 1)} seed={from.address} className="h-8 w-8 shrink-0 text-xs" />
                <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{from.name || from.address}</span>
                    <span className="block truncate text-muted-foreground">
                        to {to.length ? to.slice(0, 2).join(", ") : displayName(email.mailbox)}
                        {to.length > 2 && ` +${to.length - 2}`}
                    </span>
                </span>
                <time dateTime={email.received_at} className="shrink-0 text-xs text-muted-foreground">
                    {formatDateTime(email.received_at)}
                </time>
            </button>
            {open &&
                (error ? (
                    <p className="pl-11 text-[13px] text-destructive">Couldn&apos;t open this message: {error}</p>
                ) : !loaded ? (
                    <div className="space-y-2 pl-11">
                        <Skeleton className="h-3.5 w-full" />
                        <Skeleton className="h-3.5 w-4/5" />
                    </div>
                ) : (
                    <div className="pl-11">
                        <MessageBody key={email.id} html={loaded.html} text={loaded.parsed.text} />
                        <AttachmentList attachments={loaded.attachments} />
                    </div>
                ))}
        </div>
    )
}
