"use client"

import { useEffect, useRef, useState } from "react"
import PostalMime, { type Address, type Attachment, type Email as ParsedEmail } from "postal-mime"
import { inlineImages, mailboxOf } from "@/lib/parsedMail"
import {
    Archive,
    ArrowLeft,
    CalendarX2,
    Clock,
    Ban,
    ChevronDown,
    Download,
    FileCode2,
    Inbox,
    Mail,
    MailOpen,
    Pencil,
    Printer,
    Reply,
    ShieldAlert,
    ShieldCheck,
    Tag as TagIcon,
    Trash2,
    Undo2,
    UserCheck,
    UserPlus,
} from "lucide-react"

import { MailServiceAPI, notifyMailChanged, type Email, type Folder } from "@/lib/api"
import { decodeMimeWords, displayName, errorMessage, formatDateTime, parseAddress } from "@/lib/format"
import { Avatar } from "@/components/ui/Avatar"
import { Button } from "@/components/ui/Button"
import { Skeleton } from "@/components/ui/Skeleton"
import { EmptyState } from "@/components/ui/EmptyState"
import { useCompose } from "@/lib/context/ComposeContext"
import { useTags } from "@/lib/context/TagsContext"
import { useContacts } from "@/lib/context/ContactsContext"
import { useToast } from "@/components/ui/Toast"
import { TagChip } from "@/components/tags/TagChip"
import { TagMenu } from "@/components/tags/TagMenu"
import { ContactDialog } from "@/components/contacts/ContactDialog"
import { CodeChip } from "./CodeChip"
import { FavoriteButton } from "./FavoriteButton"
import { MessageBody, type MessageBodyHandle } from "./MessageBody"
import { AttachmentList } from "./AttachmentList"
import { ThreadMessage } from "./ThreadMessage"
import { printEmail } from "@/lib/print"
import { HeaderDetails } from "./HeaderDetails"
import { OriginalDialog } from "./OriginalDialog"
import { BlockSenderDialog } from "./BlockSenderDialog"
import { cn } from "@/lib/utils"

export type EmailAction = "archive" | "delete" | "restore" | "destroy" | "spam" | "inbox"

interface ReadingPaneProps {
    emailId: string | null
    folder: Folder
    read: boolean
    // The reader's own marks as the list has them; the message's own when left out
    favorite?: boolean
    tags?: string[]
    onClose: () => void
    onAction: (id: string, action: EmailAction) => void
    onToggleRead: (id: string, read: boolean) => void
    onToggleFavorite: (id: string, on: boolean) => void
    onToggleTag: (id: string, tagId: string, on: boolean) => void
    // Every message of the open conversation the reader can see, once loaded
    onThreadLoaded?: (messages: Email[]) => void
}

interface LoadedMessage {
    email: Email
    parsed: ParsedEmail
    raw: ArrayBuffer // the stored .eml, for View original
    html?: string
    attachments: Attachment[]
}

// The address the user received this message at, used as From when replying
function identityFor(email: Email): string {
    if (email.mailbox.includes("@")) return email.mailbox
    const own = (email.recipients ?? [])
        .map((r) => parseAddress(r).address)
        .find((a) => a.toLowerCase().endsWith(`@${email.domain.toLowerCase()}`))
    return own ?? `support@${email.domain}`
}

// Reply (or Edit draft) leads in the brand color; delete is red
const primaryAction = "bg-brand/10 text-brand hover:bg-brand/15 hover:text-brand"
const dangerAction = "text-destructive hover:bg-destructive/10 hover:text-destructive"

export function ReadingPane({
    emailId,
    folder,
    read,
    favorite,
    tags,
    onClose,
    onAction,
    onToggleRead,
    onToggleFavorite,
    onToggleTag,
    onThreadLoaded,
}: ReadingPaneProps) {
    const [message, setMessage] = useState<LoadedMessage | null>(null)
    // The rest of the conversation: what came before and after this message
    const [thread, setThread] = useState<Email[]>([])
    const threadLoaded = useRef(onThreadLoaded)
    threadLoaded.current = onThreadLoaded
    const [loading, setLoading] = useState(false)
    const [error, setError] = useState<string | null>(null)
    const [attempt, setAttempt] = useState(0)
    const [translatedSubject, setTranslatedSubject] = useState<string | null>(null)
    // Full header fields (Cc, Bcc, Reply-To, Message-ID…) are hidden until asked for
    const [showDetails, setShowDetails] = useState(false)
    const [showOriginal, setShowOriginal] = useState(false)
    const [blocking, setBlocking] = useState(false)
    const [editingContact, setEditingContact] = useState(false)
    const bodyRef = useRef<MessageBodyHandle>(null)
    // Set once a message is shown; Ctrl/Cmd+P calls it
    const printRef = useRef<(() => void) | null>(null)
    const { openCompose, openDraft } = useCompose()
    const { byId: tagById } = useTags()
    const { byEmail: contactByEmail, loaded: contactsLoaded } = useContacts()
    const toast = useToast()

    useEffect(() => {
        setTranslatedSubject(null)
        setShowDetails(false)
        setShowOriginal(false)
        setEditingContact(false)
        setBlocking(false)
        if (!emailId) {
            setMessage(null)
            return
        }

        let cancelled = false
        setLoading(true)
        setError(null)

        Promise.all([MailServiceAPI.getEmail(emailId), MailServiceAPI.getRawEmail(emailId)])
            .then(async ([email, raw]) => {
                const parsed = await new PostalMime().parse(raw)
                if (!cancelled) setMessage({ email, parsed, raw, ...inlineImages(parsed) })
            })
            .catch((err) => {
                if (!cancelled) setError(errorMessage(err))
            })
            .finally(() => {
                if (!cancelled) setLoading(false)
            })

        // The conversation loads beside it; the message shows without it
        setThread([])
        MailServiceAPI.getThread(emailId)
            .then((messages) => {
                if (cancelled) return
                setThread(messages)
                threadLoaded.current?.(messages)
            })
            .catch((err) => console.error(err))

        return () => {
            cancelled = true
        }
    }, [emailId, attempt])

    // Ctrl/Cmd+P prints the open message instead of the whole dashboard
    useEffect(() => {
        const onKey = (e: KeyboardEvent) => {
            if (!(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey || e.key.toLowerCase() !== "p") return
            if (!printRef.current) return
            e.preventDefault()
            printRef.current()
        }
        window.addEventListener("keydown", onKey)
        return () => window.removeEventListener("keydown", onKey)
    }, [])

    if (!emailId || loading || error || !message) printRef.current = null

    if (!emailId) {
        return (
            <div className="flex h-full items-center justify-center">
                <EmptyState icon={MailOpen} title="No message selected" description="Choose a message from the list to read it here." />
            </div>
        )
    }

    if (loading || (!message && !error)) {
        return (
            <div className="space-y-6 px-5 py-6 md:px-8">
                <Skeleton className="h-7 w-2/3" />
                <div className="space-y-2">
                    <Skeleton className="h-3.5 w-64" />
                    <Skeleton className="h-3.5 w-48" />
                    <Skeleton className="h-3.5 w-56" />
                </div>
                <div className="space-y-2.5 pt-2">
                    <Skeleton className="h-3.5 w-full" />
                    <Skeleton className="h-3.5 w-full" />
                    <Skeleton className="h-3.5 w-4/5" />
                </div>
            </div>
        )
    }

    if (error || !message) {
        return (
            <div className="flex h-full flex-col items-center justify-center gap-3 px-6 text-center">
                <p className="text-sm text-muted-foreground">Couldn&apos;t open this message: {error}</p>
                <Button variant="outline" size="sm" onClick={() => setAttempt((n) => n + 1)}>Try again</Button>
            </div>
        )
    }

    const { email, parsed, html, attachments } = message
    const others = thread.filter((m) => m.id !== email.id)
    const openAt = Date.parse(email.received_at)
    const earlier = others.filter((m) => Date.parse(m.received_at) <= openAt)
    const later = others.filter((m) => Date.parse(m.received_at) > openAt)
    const isSent = email.mailbox === "sent"
    const from = mailboxOf(parsed.from) ?? parseAddress(decodeMimeWords(email.sender || ""))
    const mailboxes = (list?: Address[]) =>
        (list ?? []).map((a) => mailboxOf(a)).filter((a): a is { name: string; address: string } => !!a)
    const names = (list?: Address[]) => mailboxes(list).map((a) => a.name || a.address)
    // A recipient field as it would be typed into compose
    const addressLine = (list?: Address[]) => mailboxes(list).map((a) => a.address).join(", ")

    const recipients = names(parsed.to)
    const copied = names(parsed.cc)
    // Only the sender's own copy carries Bcc; received mail never does
    const blindCopied = names(parsed.bcc)
    const subject = parsed.subject || decodeMimeWords(email.subject) || "(no subject)"

    // The sender as a saved contact, if they are one. Mail you sent or are
    // drafting is from you, so there is nobody to save.
    const senderContact = contactByEmail(from.address)
    const canSaveSender = contactsLoaded && !isSent && folder !== "drafts" && from.address.includes("@")

    // A draft is replaced each time it is saved, so marks on one wouldn't last
    const canMark = folder !== "drafts"
    const isFavorite = favorite ?? email.favorite
    const tagIds = tags ?? email.tags ?? []
    // Tags deleted while the message was open have no entry any more
    const messageTags = tagIds.map(tagById).filter((t) => t !== undefined)

    const reply = () => {
        // Replying to sent mail continues the thread with its recipient
        const to = isSent
            ? parseAddress(email.recipients?.[0] ?? "").address
            : mailboxOf(parsed.replyTo?.[0])?.address || from.address

        openCompose({
            messageId: email.message_id,
            // The thread so far, so every mail program keeps the reply with it
            references: parsed.references?.match(/<[^<>\s]+>/g) ?? [],
            sender: to,
            myIdentity: isSent ? parseAddress(email.sender).address : identityFor(email),
            subject,
            body: parsed.text || "",
            originalHtml: parsed.html,
            date: email.received_at,
        })
    }

    const editDraft = (withFiles?: boolean) => {
        openDraft({
            // A message taken out of the schedule keeps its attachments
            attachments: withFiles
                ? attachments.map((a) => new File([a.content], a.filename || "attachment", { type: a.mimeType }))
                : undefined,
            id: email.id,
            to: addressLine(parsed.to) || parseAddress(email.recipients?.[0] ?? "").address,
            cc: addressLine(parsed.cc),
            bcc: addressLine(parsed.bcc),
            subject: email.subject || parsed.subject || "",
            body: parsed.html || (parsed.text ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/\n/g, "<br>"),
            fromAddress: parseAddress(email.sender).address,
            inReplyTo: parsed.inReplyTo?.trim() || undefined,
            references: parsed.references?.match(/<[^<>\s]+>/g) ?? [],
        })
    }

    // Stops a scheduled message and opens it to edit, as a draft
    const cancelSend = async () => {
        try {
            await MailServiceAPI.cancelSend(email.id)
            editDraft(true)
            toast({ title: "Send cancelled", description: "It's in Drafts until you send it again." })
            notifyMailChanged()
            onClose()
        } catch (err) {
            toast({ title: "Couldn't cancel", description: errorMessage(err), tone: "error" })
        }
    }

    const download = () => {
        MailServiceAPI.downloadRawEmail(email.id).catch((err) =>
            toast({ title: "Download failed", description: errorMessage(err), tone: "error" })
        )
    }

    const act = (action: EmailAction) => () => onAction(email.id, action)

    const fullLine = (list?: Address[]) =>
        mailboxes(list).map((a) => (a.name ? `${a.name} <${a.address}>` : a.address)).join(", ")

    const print = () => {
        const body = bodyRef.current?.printable()
        if (!body) return
        printEmail(
            {
                subject: translatedSubject ?? subject,
                from: from.name ? `${from.name} <${from.address}>` : from.address,
                to: fullLine(parsed.to) || (email.recipients ?? []).join(", "),
                cc: fullLine(parsed.cc),
                bcc: fullLine(parsed.bcc),
                date: formatDateTime(email.received_at),
                attachments: attachments.map((a) => a.filename || "attachment"),
            },
            body
        )
    }
    printRef.current = print

    return (
        <div className="flex h-full flex-col">
            <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b px-2.5">
                <div className="flex items-center gap-0.5">
                    <Button variant="ghost" size="icon-sm" className="md:hidden" onClick={onClose} aria-label="Back to list">
                        <ArrowLeft />
                    </Button>
                    {/* The main action, in the brand color */}
                    {folder === "scheduled" && (
                        <Button variant="ghost" size="sm" onClick={cancelSend} className={primaryAction}>
                            <CalendarX2 />
                            Cancel send
                        </Button>
                    )}
                    {folder === "drafts" && (
                        <Button variant="ghost" size="sm" onClick={() => editDraft()} className={primaryAction}>
                            <Pencil />
                            Edit draft
                        </Button>
                    )}
                    {folder !== "trash" && folder !== "drafts" && folder !== "scheduled" && (
                        <Button variant="ghost" size="sm" onClick={reply} className={primaryAction}>
                            <Reply />
                            Reply
                        </Button>
                    )}
                    {/* Filing actions, grouped; each takes its own color on hover */}
                    {folder !== "sent" && folder !== "drafts" && folder !== "scheduled" && (
                        <div className="ml-1.5 flex items-center rounded-md border p-0.5">
                            <Button
                                variant="ghost"
                                size="icon-sm"
                                onClick={() => onToggleRead(email.id, !read)}
                                title={read ? "Mark as unread" : "Mark as read"}
                                aria-label={read ? "Mark as unread" : "Mark as read"}
                                className="h-7 w-7 text-muted-foreground hover:bg-brand/10 hover:text-brand"
                            >
                                {read ? <Mail /> : <MailOpen />}
                            </Button>
                            {(folder === "inbox" || folder === "promotions") && (
                                <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    onClick={act("archive")}
                                    title="Archive"
                                    aria-label="Archive"
                                    className="h-7 w-7 text-muted-foreground hover:bg-success/10 hover:text-success"
                                >
                                    <Archive />
                                </Button>
                            )}
                            {folder === "promotions" && (
                                <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    onClick={act("inbox")}
                                    title="Not a promotion: move to inbox"
                                    aria-label="Move to inbox"
                                    className="h-7 w-7 text-muted-foreground hover:bg-brand/10 hover:text-brand"
                                >
                                    <Inbox />
                                </Button>
                            )}
                            {(folder === "inbox" || folder === "promotions" || folder === "archive") && (
                                <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    onClick={act("spam")}
                                    title="Report spam"
                                    aria-label="Report spam"
                                    className="h-7 w-7 text-muted-foreground hover:bg-warning/10 hover:text-warning"
                                >
                                    <ShieldAlert />
                                </Button>
                            )}
                            {folder === "spam" && (
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={act("inbox")}
                                    title="Not spam: move to inbox"
                                    className="h-7 text-muted-foreground hover:bg-success/10 hover:text-success"
                                >
                                    <ShieldCheck />
                                    Not spam
                                </Button>
                            )}
                            {(folder === "archive" || folder === "trash") && (
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={act("restore")}
                                    title={folder === "trash" ? "Restore" : "Move to inbox"}
                                    className="h-7 text-muted-foreground hover:bg-success/10 hover:text-success"
                                >
                                    <Undo2 />
                                    {folder === "trash" ? "Restore" : "Move to inbox"}
                                </Button>
                            )}
                            {from.address && (
                                <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    onClick={() => setBlocking(true)}
                                    title={`Block ${from.address}`}
                                    aria-label="Block sender"
                                    className="h-7 w-7 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                                >
                                    <Ban />
                                </Button>
                            )}
                        </div>
                    )}
                </div>

                {/* Print, source and download, then delete on its own past a divider so it isn't hit by mistake */}
                <div className="flex items-center gap-1">
                    <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={print}
                        title="Print (Ctrl+P)"
                        aria-label="Print"
                        className="text-muted-foreground hover:text-foreground"
                    >
                        <Printer />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => setShowOriginal(true)}
                        title="View original"
                        aria-label="View original"
                        className="text-muted-foreground hover:text-foreground"
                    >
                        <FileCode2 />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={download}
                        title="Download .eml"
                        aria-label="Download .eml"
                        className="text-muted-foreground hover:text-foreground"
                    >
                        <Download />
                    </Button>
                    <span className="mx-1 h-5 w-px bg-border" aria-hidden />
                    {folder === "trash" ? (
                        <Button variant="ghost" size="sm" onClick={act("destroy")} className={dangerAction}>
                            <Trash2 />
                            Delete forever
                        </Button>
                    ) : (
                        <Button variant="ghost" size="sm" onClick={act("delete")} title="Move to trash" className={dangerAction}>
                            <Trash2 />
                            <span className="hidden sm:inline">Delete</span>
                        </Button>
                    )}
                </div>
            </div>

            <OriginalDialog
                open={showOriginal}
                onClose={() => setShowOriginal(false)}
                raw={message.raw}
                subject={subject}
                onDownload={download}
            />
            {editingContact && (
                <ContactDialog
                    contact={senderContact}
                    initial={{ name: from.name, email: from.address }}
                    onClose={() => setEditingContact(false)}
                    onSaved={(saved) =>
                        toast({ title: senderContact ? "Contact saved" : "Saved to contacts", description: saved.name || saved.email })
                    }
                />
            )}
            {blocking && (
                <BlockSenderDialog
                    address={from.address}
                    onClose={() => setBlocking(false)}
                    // The message just moved to Spam, out of this folder
                    onBlocked={folder !== "spam" ? onClose : undefined}
                />
            )}

            <div className="min-h-0 flex-1 overflow-y-auto">
                <article className="px-5 py-6 md:px-8">
                    {folder === "scheduled" && (
                        <p className="mb-4 flex items-center gap-2 rounded-md bg-brand/10 px-3 py-2 text-[13px] text-brand">
                            <Clock className="h-4 w-4 shrink-0" />
                            Sends {formatDateTime(email.received_at)}. Until then you can cancel it and edit it as a draft.
                        </p>
                    )}
                    <div className="flex items-start justify-between gap-3">
                        <h1 className="min-w-0 text-xl font-semibold leading-snug">{translatedSubject ?? subject}</h1>
                        {email.code && !["sent", "drafts", "scheduled"].includes(folder) && (
                            <CodeChip code={email.code} large className="ml-auto" />
                        )}
                        {canMark && (
                            <FavoriteButton
                                on={isFavorite}
                                onToggle={(on) => onToggleFavorite(email.id, on)}
                                className="-mr-1.5 -mt-0.5 h-8 w-8"
                            />
                        )}
                    </div>

                    {/* Your tags on this message; only you see them */}
                    {canMark && (
                        <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                            {messageTags.map((t) => (
                                <TagChip key={t.id} tag={t} onRemove={() => onToggleTag(email.id, t.id, false)} />
                            ))}
                            <TagMenu
                                selected={tagIds}
                                onToggle={(tagId, on) => onToggleTag(email.id, tagId, on)}
                                trigger={
                                    <button
                                        type="button"
                                        title="Tag this message to find it again"
                                        className="inline-flex h-[22px] items-center gap-1 rounded-full border border-dashed border-foreground/20 px-2 text-xs text-muted-foreground transition-colors hover:border-foreground/40 hover:text-foreground"
                                    >
                                        <TagIcon className="h-3 w-3" />
                                        Tag
                                    </button>
                                }
                            />
                        </div>
                    )}

                    {/* Earlier messages of the conversation, one line each */}
                    {earlier.length > 0 && (
                        <div className="mt-4 border-t">
                            {earlier.map((m) => (
                                <ThreadMessage key={m.id} email={m} />
                            ))}
                        </div>
                    )}

                    {/* Who it's from carries the weight; everything else waits behind Details */}
                    <div className="mt-5 flex items-start gap-3">
                        <Avatar
                            fallback={(from.name || from.address || "?").slice(0, 1)}
                            seed={from.address}
                            className="mt-0.5 h-10 w-10 text-sm"
                        />
                        <div className="min-w-0 flex-1 text-[13px] leading-5">
                            <div className="flex items-baseline justify-between gap-4">
                                <div className="flex min-w-0 items-center gap-1">
                                    <p className="truncate">
                                        <span className="font-semibold">{from.name || from.address}</span>
                                        {from.name && <span className="ml-1.5 text-muted-foreground">&lt;{from.address}&gt;</span>}
                                    </p>
                                    {canSaveSender && (
                                        <button
                                            type="button"
                                            onClick={() => setEditingContact(true)}
                                            aria-label={senderContact ? "Edit contact" : "Save to contacts"}
                                            title={senderContact ? "In your contacts" : "Save to contacts"}
                                            className={cn(
                                                "flex h-5 w-5 shrink-0 items-center justify-center rounded transition-colors hover:bg-accent",
                                                senderContact ? "text-brand" : "text-muted-foreground hover:text-foreground"
                                            )}
                                        >
                                            {senderContact ? <UserCheck className="h-3.5 w-3.5" /> : <UserPlus className="h-3.5 w-3.5" />}
                                        </button>
                                    )}
                                </div>
                                <time dateTime={email.received_at} className="shrink-0 text-xs text-muted-foreground" title={formatDateTime(email.received_at)}>
                                    {formatDateTime(email.received_at)}
                                </time>
                            </div>
                            <div className="flex items-center gap-1 text-muted-foreground">
                                <span className="truncate">
                                    to {recipients.length ? recipients.slice(0, 2).join(", ") : displayName(email.mailbox)}
                                    {recipients.length > 2 && ` +${recipients.length - 2}`}
                                    {copied.length > 0 && `, cc ${copied.length}`}
                                    {blindCopied.length > 0 && `, bcc ${blindCopied.length}`}
                                </span>
                                <button
                                    type="button"
                                    onClick={() => setShowDetails((v) => !v)}
                                    aria-expanded={showDetails}
                                    className="ml-1 inline-flex shrink-0 items-center gap-0.5 rounded px-1 text-xs font-medium text-foreground/80 hover:bg-accent hover:text-foreground"
                                >
                                    Details
                                    <ChevronDown className={cn("h-3.5 w-3.5 transition-transform", showDetails && "rotate-180")} />
                                </button>
                            </div>
                            {showDetails && <HeaderDetails email={email} parsed={parsed} attachmentCount={attachments.length} />}
                        </div>
                    </div>

                    <div className="mt-5 border-t pt-5">
                        <MessageBody
                            key={email.id}
                            html={html}
                            text={parsed.text}
                            subject={subject}
                            onSubjectTranslated={setTranslatedSubject}
                            printRef={bodyRef}
                        />
                    </div>

                    <AttachmentList attachments={attachments} />

                    {/* Later messages of the conversation */}
                    {later.length > 0 && (
                        <div className="mt-8 border-t">
                            {later.map((m) => (
                                <ThreadMessage key={m.id} email={m} />
                            ))}
                        </div>
                    )}
                </article>
            </div>
        </div>
    )
}
