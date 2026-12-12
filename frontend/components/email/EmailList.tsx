"use client"

import { Archive, CheckCheck, Clock, FileText, Inbox, Search, Send, ShieldCheck, Star, Tag, Tags, Trash2 } from "lucide-react"
import { EmailListItem } from "./EmailListItem"
import { Email, folderOf, type MailView } from "@/lib/api"
import { Skeleton } from "@/components/ui/Skeleton"
import { EmptyState } from "@/components/ui/EmptyState"

interface EmailListProps {
    emails: Email[]
    folder: MailView
    loading?: boolean
    searchTerm?: string
    unreadOnly?: boolean
    selectedId?: string | null
    onSelect?: (id: string) => void
    onToggleFavorite?: (id: string, on: boolean) => void
}

const empty = {
    inbox: { icon: Inbox, title: "You're all caught up", description: "New mail for your domains will show up here." },
    sent: { icon: Send, title: "Nothing sent yet", description: "Messages you send are kept here." },
    scheduled: { icon: Clock, title: "Nothing scheduled", description: "Messages waiting to go out wait here. Use the arrow next to Send to schedule one." },
    drafts: { icon: FileText, title: "No drafts", description: "Drafts you save while composing are kept here." },
    archive: { icon: Archive, title: "Archive is empty", description: "Archive messages to keep them out of your inbox." },
    trash: { icon: Trash2, title: "Trash is empty", description: "Deleted messages stay here until you delete them forever." },
    spam: { icon: ShieldCheck, title: "No spam", description: "Mail from senders you block, and mail that fails sender checks, is kept here." },
    promotions: { icon: Tag, title: "No promotions", description: "Newsletters and marketing mail are sorted here, away from your inbox." },
    favorites: { icon: Star, title: "No favorites yet", description: "Star a message to keep it here, whichever folder it ends up in. Only you see your favorites." },
    tag: { icon: Tags, title: "Nothing has this tag", description: "Open a message and choose Tag to put it here." },
}

export function EmailList({
    emails,
    folder,
    loading,
    searchTerm,
    unreadOnly,
    selectedId,
    onSelect,
    onToggleFavorite,
}: EmailListProps) {
    // Favorites and tags gather mail from every folder
    const gathered = folder === "favorites" || folder === "tag"

    if (loading) {
        return (
            <div className="px-2 py-1">
                {[...Array(8)].map((_, i) => (
                    <div key={i} className="space-y-2 py-3 pl-[30px] pr-3">
                        <div className="flex justify-between">
                            <Skeleton className="h-3.5 w-32" />
                            <Skeleton className="h-3 w-10" />
                        </div>
                        <Skeleton className="h-3.5 w-56" />
                        <Skeleton className="h-3 w-24" />
                    </div>
                ))}
            </div>
        )
    }

    if (emails.length === 0) {
        if (searchTerm) {
            return (
                <EmptyState
                    icon={Search}
                    title="No results"
                    description={<>Nothing here matches &ldquo;{searchTerm}&rdquo;.</>}
                />
            )
        }
        if (unreadOnly) {
            return <EmptyState icon={CheckCheck} title="No unread mail" description="Everything here has been read." />
        }
        return <EmptyState {...empty[folder]} />
    }

    return (
        <div className="space-y-px px-2 pb-2 pt-1">
            {emails.map((email) => (
                <EmailListItem
                    key={email.id}
                    email={email}
                    folder={gathered ? folderOf(email) : folder}
                    showFolder={gathered}
                    isSelected={selectedId === email.id}
                    onClick={() => onSelect?.(email.id)}
                    onToggleFavorite={onToggleFavorite && ((on) => onToggleFavorite(email.id, on))}
                />
            ))}
        </div>
    )
}
