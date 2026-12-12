"use client"

import { cn } from "@/lib/utils"
import { decodeMimeWords, displayName, formatListDate, parseAddress } from "@/lib/format"
import { hasUnread, type Email, type Folder } from "@/lib/api"
import { useTags } from "@/lib/context/TagsContext"
import { Badge } from "@/components/ui/Badge"
import { Avatar } from "@/components/ui/Avatar"
import { TagChip } from "@/components/tags/TagChip"
import { FavoriteButton } from "./FavoriteButton"
import { CodeChip } from "./CodeChip"

interface EmailListItemProps {
    email: Email
    // The folder the message is in
    folder: Folder
    // Say which folder that is: the list gathers mail from several
    showFolder?: boolean
    isSelected?: boolean
    onClick?: () => void
    onToggleFavorite?: (on: boolean) => void
}

const folderNames: Record<Folder, string> = {
    inbox: "Inbox",
    sent: "Sent",
    scheduled: "Scheduled",
    drafts: "Draft",
    archive: "Archive",
    trash: "Trash",
    spam: "Spam",
    promotions: "Promotions",
}

// A row has room for this many tags; the rest are counted
const MAX_TAGS = 2

export function EmailListItem({ email, folder, showFolder, isSelected, onClick, onToggleFavorite }: EmailListItemProps) {
    const { byId } = useTags()
    const outgoing = folder === "sent" || folder === "drafts" || folder === "scheduled"
    const unread = hasUnread(email) && !outgoing
    // A conversation shows how many messages it has
    const count = email.thread_count && email.thread_count > 1 ? email.thread_count : 0

    // Outgoing mail is identified by who it goes to; everything else by who sent it
    const counterpart = outgoing
        ? `To ${displayName(email.recipients?.[0] ?? "")}`
        : displayName(email.sender || "")

    const delivery = folder === "scheduled"
        ? ({ label: "Scheduled", variant: "outline" } as const)
        : email.flags?.includes("failed")
        ? ({ label: "Not sent", variant: "danger" } as const)
        : email.flags?.includes("sending")
            ? ({ label: "Sending", variant: "outline" } as const)
            : null

    // The receiving address matters with catch-all routing across many mailboxes
    const address = email.mailbox.includes("@") ? email.mailbox : email.domain
    // Who the avatar stands for: the other side of the conversation
    const person = outgoing ? (email.recipients?.[0] ?? "") : email.sender || ""
    // Tags deleted since the list loaded have no entry any more
    const tags = (email.tags ?? []).map(byId).filter((t) => t !== undefined)
    // Drafts are replaced each time they are saved, so a star wouldn't last
    const canFavorite = !!onToggleFavorite && folder !== "drafts"
    // A sign-in code found in it, copied from the list without opening it
    const code = !outgoing && email.code ? email.code : ""

    return (
        // The star is a button of its own, so it sits beside the row's button, not inside it
        <div className="group relative">
            <button
                type="button"
                onClick={onClick}
                aria-current={isSelected ? "true" : undefined}
                className={cn(
                    "relative flex w-full gap-3 rounded-lg py-2.5 pl-2.5 pr-3 text-left transition-colors focus-visible:bg-accent focus-visible:outline-none",
                    isSelected ? "bg-accent" : "hover:bg-accent/60"
                )}
            >
                {isSelected && <span className="absolute inset-y-2 left-0 w-0.5 rounded-full bg-brand" aria-hidden />}
                {/* The avatar carries the unread dot, so read and unread rows share one text edge */}
                <span className="relative mt-0.5">
                    <Avatar fallback={displayName(person).slice(0, 1) || "?"} seed={parseAddress(person).address || person} />
                    {unread && (
                        <span className="absolute -right-0.5 -top-0.5 h-2.5 w-2.5 rounded-full border-2 border-background bg-brand" aria-label="Unread" />
                    )}
                </span>

                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="flex items-baseline justify-between gap-3">
                        <span className="flex min-w-0 items-baseline gap-1.5">
                            <span className={cn("truncate text-[13px] leading-5", unread ? "font-semibold" : "text-foreground/85")}>
                                {counterpart}
                            </span>
                            {count > 0 && (
                                <span className="shrink-0 text-xs tabular-nums text-muted-foreground" aria-label={`${count} messages`}>
                                    {count}
                                </span>
                            )}
                        </span>
                        <time className={cn("shrink-0 text-xs tabular-nums", unread ? "text-foreground" : "text-muted-foreground")}>
                            {formatListDate(email.received_at)}
                        </time>
                    </span>

                    {/* Leaves room at the end for the code */}
                    <span className={cn("flex items-center gap-2 text-[13px] leading-5", unread ? "text-foreground" : "text-muted-foreground", code && "pr-24")}>
                        {/* The relay refused or never received it; without this it reads as delivered */}
                        {delivery && <Badge variant={delivery.variant}>{delivery.label}</Badge>}
                        {showFolder && folder !== "inbox" && <Badge variant="outline" className="border-border">{folderNames[folder]}</Badge>}
                        <span className="truncate">{decodeMimeWords(email.subject) || "(no subject)"}</span>
                    </span>

                    {/* Leaves room at the end for the star */}
                    <span className={cn("flex h-[18px] items-center gap-1.5", canFavorite && "pr-6")}>
                        <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground/70">{address}</span>
                        {tags.slice(0, MAX_TAGS).map((t) => (
                            <TagChip key={t.id} tag={t} className="h-[18px] max-w-[88px] shrink-0 gap-1 px-1.5 text-[11px]" />
                        ))}
                        {tags.length > MAX_TAGS && (
                            <span className="shrink-0 text-[11px] text-muted-foreground" title={tags.slice(MAX_TAGS).map((t) => t.name).join(", ")}>
                                +{tags.length - MAX_TAGS}
                            </span>
                        )}
                    </span>
                </span>
            </button>
            {code && <CodeChip code={code} className="absolute right-3 top-[30px]" />}
            {canFavorite && (
                <FavoriteButton
                    on={email.favorite}
                    onToggle={onToggleFavorite}
                    // Always shown once starred; otherwise on hover or focus, and on touch screens, which have no hover
                    className={cn(
                        "absolute bottom-[5px] right-1.5",
                        !email.favorite &&
                            "[@media(hover:hover)]:opacity-0 [@media(hover:hover)]:focus-visible:opacity-100 [@media(hover:hover)]:group-hover:opacity-100"
                    )}
                />
            )}
        </div>
    )
}
