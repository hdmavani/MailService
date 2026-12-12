"use client"

import { Suspense, useCallback, useEffect, useState } from "react"
import Link from "next/link"
import { usePathname, useRouter, useSearchParams } from "next/navigation"
import {
    Archive,
    ChevronRight,
    ChevronsUpDown,
    Clock,
    FileText,
    Inbox,
    Layers,
    LogOut,
    Monitor,
    Moon,
    PenSquare,
    Plus,
    Send,
    Settings,
    ShieldAlert,
    Star,
    Sun,
    Tag,
    Trash2,
    type LucideIcon,
} from "lucide-react"

import { cn } from "@/lib/utils"
import { useMailCheck } from "@/lib/mailCheck"
import { MAIL_CHANGED, MailServiceAPI, UNREAD_CHANGED, type Domain, type Inbox as InboxInfo } from "@/lib/api"
import { formatNumber } from "@/lib/format"
import { useBranding } from "@/lib/branding"
import { Button } from "@/components/ui/Button"
import { Avatar } from "@/components/ui/Avatar"
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu"
import { segmentItem, segmentTrack } from "@/components/ui/Segmented"
import { useAuth } from "@/lib/context/AuthContext"
import { useDomain } from "@/lib/context/DomainContext"
import { useCompose } from "@/lib/context/ComposeContext"
import { useTags } from "@/lib/context/TagsContext"
import { useTheme, type Theme } from "@/components/layout/ThemeProvider"
import { NewInboxDialog } from "@/components/layout/NewInboxDialog"
import { TagDialog } from "@/components/tags/TagDialog"
import { TagDot } from "@/components/tags/TagChip"

const folders = [
    { href: "/", label: "Inbox", icon: Inbox },
    { href: "/favorites", label: "Favorites", icon: Star },
    { href: "/promotions", label: "Promotions", icon: Tag },
    { href: "/sent", label: "Sent", icon: Send },
    { href: "/scheduled", label: "Scheduled", icon: Clock },
    { href: "/drafts", label: "Drafts", icon: FileText },
    { href: "/archive", label: "Archive", icon: Archive },
    { href: "/spam", label: "Spam", icon: ShieldAlert },
    { href: "/trash", label: "Trash", icon: Trash2 },
]

// A monogram and the name; the mark inverts with the theme
// The square with the product's initial; className sizes it (login uses a large one)
export function BrandMark({ className }: { className?: string }) {
    const { name } = useBranding()
    return (
        <span
            className={cn("flex h-5 w-5 shrink-0 items-center justify-center rounded-[5px] bg-brand text-[11px] font-bold text-white", className)}
            aria-hidden
        >
            {name.charAt(0).toUpperCase()}
        </span>
    )
}

export function Brand() {
    const { name } = useBranding()
    return (
        <Link href="/" className="flex min-w-0 items-center gap-2 rounded-sm text-sm font-semibold tracking-tight">
            <BrandMark />
            <span className="truncate">{name}</span>
        </Link>
    )
}

// Calls refresh now, whenever mail or read state changes, and when new mail
// may have arrived (an interval, and coming back to the tab), so the counts
// stay right on every page, settings included
function useMailRefresh(refresh: () => void) {
    useEffect(() => {
        refresh()
        window.addEventListener(UNREAD_CHANGED, refresh)
        window.addEventListener(MAIL_CHANGED, refresh)
        return () => {
            window.removeEventListener(UNREAD_CHANGED, refresh)
            window.removeEventListener(MAIL_CHANGED, refresh)
        }
    }, [refresh])
    useMailCheck(refresh)
}

function useUnreadCount(domainId?: string, address?: string) {
    const [count, setCount] = useState(0)
    const refresh = useCallback(() => {
        MailServiceAPI.unreadCount({ domain: domainId, address })
            .then(setCount)
            .catch(() => {}) // A missed refresh just leaves the last count
    }, [domainId, address])
    useMailRefresh(refresh)
    return count
}

// The inboxes the account reads, with their unread counts
function useInboxes() {
    const [inboxes, setInboxes] = useState<InboxInfo[]>([])
    const refresh = useCallback(() => {
        MailServiceAPI.listInboxes()
            .then(setInboxes)
            .catch(() => {})
    }, [])
    useMailRefresh(refresh)
    return { inboxes, refresh }
}

function NavItem({
    href,
    label,
    icon: Icon,
    active,
    count = 0,
}: {
    href: string
    label: string
    icon: LucideIcon
    active: boolean
    count?: number
}) {
    return (
        <Link
            href={href}
            className={cn(
                "flex h-8 items-center gap-2.5 rounded-md px-2 text-[13px] transition-colors",
                active
                    ? "bg-foreground/[0.08] font-medium text-foreground"
                    : "text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground"
            )}
        >
            <Icon className={cn("h-4 w-4", active && "text-brand")} strokeWidth={active ? 2 : 1.75} />
            <span className="flex-1">{label}</span>
            {count > 0 && (
                <span className="flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-brand/15 px-1.5 text-[11px] font-semibold tabular-nums text-brand" aria-label={`${count} unread`}>
                    {formatNumber(count)}
                </span>
            )}
        </Link>
    )
}

const rowClass = (active: boolean) =>
    cn(
        "group flex w-full items-center gap-2.5 rounded-md px-2 text-left text-[13px] transition-colors",
        active
            ? "bg-foreground/[0.08] font-medium text-foreground"
            : "text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground"
    )

function UnreadPill({ count }: { count: number }) {
    if (count <= 0) return null
    return (
        <span
            className="flex h-[18px] min-w-[18px] shrink-0 items-center justify-center rounded-full bg-brand/15 px-1.5 text-[11px] font-semibold tabular-nums text-brand"
            aria-label={`${count} unread`}
        >
            {formatNumber(count)}
        </span>
    )
}

// A domain: a tile with its initial (one color per domain), the name, and a
// chevron when it has inboxes to open. Closed domains show their unread total.
function DomainItem({
    name,
    active,
    open,
    expandable,
    unread,
    onClick,
}: {
    name: string
    active: boolean
    open: boolean
    expandable: boolean
    unread: number
    onClick: () => void
}) {
    return (
        <button type="button" onClick={onClick} aria-expanded={expandable ? open : undefined} className={cn(rowClass(active), "h-8")}>
            <Avatar fallback={name.charAt(0)} seed={name} className="h-5 w-5 rounded-[5px] text-[10px] font-semibold" />
            <span className="min-w-0 flex-1 truncate">{name}</span>
            {!open && <UnreadPill count={unread} />}
            {expandable && (
                <ChevronRight
                    className={cn(
                        "h-3.5 w-3.5 shrink-0 text-muted-foreground/70 transition-transform",
                        open && "rotate-90",
                        !open && unread > 0 && "hidden"
                    )}
                />
            )}
        </button>
    )
}

// One address under its domain. Admins see who reads it: that account's
// initial, or a dashed circle when no one holds it (then admins read it).
function InboxItem({ inbox, active, showOwner, onClick }: { inbox: InboxInfo; active: boolean; showOwner: boolean; onClick: () => void }) {
    const local = inbox.address.slice(0, inbox.address.lastIndexOf("@"))
    const unassigned = inbox.user_id === ""
    const title = !showOwner
        ? inbox.address
        : unassigned
            ? `${inbox.address}: no one holds it, so admins read it`
            : `${inbox.address}: read by ${inbox.username || "an account"}`
    return (
        <button type="button" onClick={onClick} title={title} className={cn(rowClass(active), "h-7 gap-2")}>
            <span className="min-w-0 flex-1 truncate">{local}</span>
            <UnreadPill count={inbox.unread} />
            {showOwner &&
                (unassigned ? (
                    <span className="h-4 w-4 shrink-0 rounded-full border border-dashed border-muted-foreground/50" aria-label="No one holds it" />
                ) : (
                    <Avatar
                        fallback={(inbox.username || "?").charAt(0)}
                        seed={inbox.username}
                        className="h-4 w-4 text-[9px]"
                        aria-label={`Read by ${inbox.username}`}
                    />
                ))}
        </button>
    )
}

// The page that lists one tag's messages
const TAG_ROUTE = "/tagged"

const sectionLabel = "px-2 pb-1.5 text-[11px] font-medium uppercase tracking-wide text-muted-foreground/80"

// Your tags, each opening the messages that carry it, and a way to make
// one. The open tag is named in the query string, which a static page only
// knows in the browser, hence the Suspense around this.
function TagNav() {
    const pathname = usePathname()
    const open = useSearchParams().get("tag")
    const { tags } = useTags()
    const [creating, setCreating] = useState(false)

    return (
        <div>
            <p className={sectionLabel}>Tags</p>
            <div className="space-y-0.5">
                {tags.map((t) => {
                    const active = pathname === TAG_ROUTE && open === t.id
                    return (
                        <Link
                            key={t.id}
                            href={`${TAG_ROUTE}?tag=${t.id}`}
                            aria-current={active ? "page" : undefined}
                            className={cn(rowClass(active), "h-8")}
                        >
                            {/* Centered in the width an icon takes, so names line up with the folders */}
                            <span className="flex h-4 w-4 shrink-0 items-center justify-center">
                                <TagDot color={t.color} />
                            </span>
                            <span className="min-w-0 flex-1 truncate">{t.name}</span>
                        </Link>
                    )
                })}
                <button
                    type="button"
                    onClick={() => setCreating(true)}
                    className="flex h-7 w-full items-center gap-2.5 rounded-md px-2 text-left text-xs text-muted-foreground/80 transition-colors hover:bg-foreground/[0.05] hover:text-foreground"
                >
                    <Plus className="h-4 w-4 p-px" />
                    New tag
                </button>
            </div>
            {creating && <TagDialog onClose={() => setCreating(false)} />}
        </div>
    )
}

const themes: { value: Theme; label: string; icon: LucideIcon }[] = [
    { value: "light", label: "Light", icon: Sun },
    { value: "dark", label: "Dark", icon: Moon },
    { value: "system", label: "System", icon: Monitor },
]

function AccountMenu() {
    const { me, signOut } = useAuth()
    const { theme, setTheme } = useTheme()
    const router = useRouter()

    return (
        <Menu
            side="top"
            align="start"
            className="w-56"
            trigger={
                <button
                    type="button"
                    className="flex w-full items-center gap-2.5 rounded-md p-1.5 text-left transition-colors hover:bg-foreground/[0.05]"
                >
                    <Avatar fallback={me.user.username.slice(0, 1)} className="h-7 w-7" />
                    <span className="min-w-0 flex-1 leading-4">
                        <span className="block truncate text-[13px] font-medium">{me.user.username}</span>
                        <span className="block truncate text-xs text-muted-foreground">
                            {me.user.role === "admin" ? "Administrator" : me.mailboxes[0]?.address ?? "No address yet"}
                        </span>
                    </span>
                    <ChevronsUpDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                </button>
            }
        >
            <div className="px-2 py-1.5">
                <p className="truncate text-[13px] font-medium">{me.user.username}</p>
                <p className="truncate text-xs text-muted-foreground">{me.user.email || "No email on file"}</p>
            </div>
            <MenuSeparator />
            <div className={cn(segmentTrack, "flex")}>
                {themes.map(({ value, label, icon: Icon }) => (
                    <button
                        key={value}
                        type="button"
                        onClick={() => setTheme(value)}
                        title={label}
                        aria-pressed={theme === value}
                        className={segmentItem(theme === value, "h-7 flex-1")}
                    >
                        <Icon className="h-4 w-4" />
                    </button>
                ))}
            </div>
            <MenuSeparator />
            <MenuItem icon={Settings} onSelect={() => router.push("/settings")}>Settings</MenuItem>
            <MenuItem icon={LogOut} onSelect={signOut}>Sign out</MenuItem>
        </Menu>
    )
}

export function Sidebar() {
    const pathname = usePathname()
    const router = useRouter()
    const { isAdmin } = useAuth()
    const { domains, currentDomain, setCurrentDomain, currentInbox, setCurrentInbox } = useDomain()
    const { openCompose } = useCompose()
    const unread = useUnreadCount(currentDomain?.id, currentInbox ?? undefined)
    const { inboxes, refresh: refreshInboxes } = useInboxes()
    const [newInboxFor, setNewInboxFor] = useState<Domain | null>(null)

    const onMailRoute = pathname === TAG_ROUTE || folders.some((f) => f.href === pathname)

    // Picking a domain anywhere should show that domain's mail
    const pickDomain = (domain: typeof currentDomain) => {
        setCurrentDomain(domain)
        if (!onMailRoute) router.push("/")
    }

    // Picking an inbox shows only that address's mail
    const pickInbox = (domain: Domain, address: string) => {
        setCurrentDomain(domain)
        setCurrentInbox(address)
        if (!onMailRoute) router.push("/")
    }

    // Inboxes show under the selected domain, or always when there's just one
    const expanded = (d: Domain) => domains.length === 1 || currentDomain?.id === d.id

    return (
        <div className="flex h-full flex-col">
            <div className="flex h-14 shrink-0 items-center px-4">
                <Brand />
            </div>

            <div className="px-3">
                <Button className="w-full" onClick={() => openCompose()}>
                    <PenSquare />
                    Compose
                </Button>
            </div>

            <nav className="mt-4 min-h-0 flex-1 space-y-6 overflow-y-auto px-3 pb-3">
                <div className="space-y-0.5">
                    {folders.map((f) => (
                        <NavItem key={f.href} {...f} active={pathname === f.href} count={f.href === "/" ? unread : 0} />
                    ))}
                </div>

                <Suspense>
                    <TagNav />
                </Suspense>

                {domains.length > 0 && (domains.length > 1 || inboxes.length > 0 || isAdmin) && (
                    <div>
                        <p className={sectionLabel}>Domains</p>
                        <div className="space-y-0.5">
                            {domains.length > 1 && (
                                <button type="button" onClick={() => pickDomain(null)} className={cn(rowClass(!currentDomain), "h-8")}>
                                    <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-[5px] bg-foreground/[0.06]">
                                        <Layers className={cn("h-3 w-3", !currentDomain && "text-brand")} />
                                    </span>
                                    <span className="flex-1">All domains</span>
                                </button>
                            )}
                            {domains.map((d) => {
                                const own = inboxes.filter((b) => b.domain === d.name)
                                const open = expanded(d)
                                return (
                                    <div key={d.id}>
                                        <DomainItem
                                            name={d.name}
                                            active={currentDomain?.id === d.id && !currentInbox}
                                            open={open}
                                            expandable={own.length > 0 || isAdmin}
                                            unread={own.reduce((n, b) => n + b.unread, 0)}
                                            onClick={() => pickDomain(d)}
                                        />
                                        {open && (own.length > 0 || isAdmin) && (
                                            // Inboxes hang off a guide line under the domain's tile
                                            <div className="mb-1 ml-[17px] mt-0.5 space-y-0.5 border-l pl-2 animate-fade-in">
                                                {own.map((b) => (
                                                    <InboxItem
                                                        key={b.address}
                                                        inbox={b}
                                                        active={currentInbox === b.address}
                                                        showOwner={isAdmin}
                                                        onClick={() => pickInbox(d, b.address)}
                                                    />
                                                ))}
                                                {isAdmin && (
                                                    <button
                                                        type="button"
                                                        onClick={() => setNewInboxFor(d)}
                                                        className="flex h-7 w-full items-center gap-1.5 rounded-md px-2 text-left text-xs text-muted-foreground/80 transition-colors hover:bg-foreground/[0.05] hover:text-foreground"
                                                    >
                                                        <Plus className="h-3.5 w-3.5" />
                                                        New inbox
                                                    </button>
                                                )}
                                            </div>
                                        )}
                                    </div>
                                )
                            })}
                        </div>
                    </div>
                )}
            </nav>

            <NewInboxDialog
                domain={newInboxFor}
                onClose={() => setNewInboxFor(null)}
                onCreated={(created) => {
                    const d = newInboxFor
                    setNewInboxFor(null)
                    refreshInboxes()
                    if (d) pickInbox(d, created.address)
                }}
            />

            <div className="space-y-0.5 p-3">
                <AccountMenu />
            </div>
        </div>
    )
}
