"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { ArrowUpCircle, Ban, BarChart3, BookUser, Bot, DatabaseBackup, ListFilter, Palette, ShieldBan, Webhook, Download, FileText, Globe, PenLine, ShieldCheck, Smartphone, Tags, UserRound, type LucideIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { useAuth } from "@/lib/context/AuthContext";
import { AboutAPI, UpdatesAPI } from "@/lib/api";
import { cn } from "@/lib/utils";

interface Page {
    key: string;
    href: string;
    label: string;
    icon: LucideIcon;
    title: string;
    description: string;
    admin?: boolean;
}

// Grouped by whose settings they are: your own, then the server's (admins)
const groups: { label: string; pages: Page[] }[] = [
    {
        label: "Your account",
        pages: [
            { key: "account", href: "/settings", label: "Account", icon: UserRound, title: "Account", description: "Your addresses, profile, password, two-step sign-in, notifications and undo send." },
            { key: "contacts", href: "/settings/contacts", label: "Contacts", icon: BookUser, title: "Contacts", description: "People you write to, saved to pick by name when you compose. Only you see your contacts." },
            { key: "signatures", href: "/settings/signatures", label: "Signatures", icon: PenLine, title: "Signatures", description: "Added to the messages you write, one for each address you send from." },
            { key: "templates", href: "/settings/templates", label: "Templates", icon: FileText, title: "Templates", description: "Saved replies you can drop into any message." },
            { key: "tags", href: "/settings/tags", label: "Tags", icon: Tags, title: "Tags", description: "Names you put on messages to find them again. Only you see your tags." },
            { key: "blocked", href: "/settings/blocked", label: "Blocked senders", icon: Ban, title: "Blocked senders", description: "Senders whose mail goes to Spam instead of your inbox." },
            { key: "rules", href: "/settings/rules", label: "Rules", icon: ListFilter, title: "Rules", description: "File, mark, star or tag arriving mail automatically. Your rules are tried in order, top first." },
            { key: "agents", href: "/settings/agents", label: "Agent access", icon: Bot, title: "Agent access", description: "Tokens that let AI agents and scripts read and send your mail." },
            { key: "webhooks", href: "/settings/webhooks", label: "Webhooks", icon: Webhook, title: "Webhooks", description: "Tell a URL of yours when mail arrives, signed so it can trust the request." },
            { key: "mobile", href: "/settings/mobile", label: "Mobile app", icon: Smartphone, title: "Mobile app", description: "Read and send your mail from your phone." },
        ],
    },
    {
        label: "Server",
        pages: [
            { key: "admin", href: "/settings/admin", label: "Accounts", icon: ShieldCheck, title: "Accounts", description: "Create accounts and give each one the addresses it reads. Administrators read every mailbox.", admin: true },
            { key: "domains", href: "/settings/domains", label: "Domains", icon: Globe, title: "Domains", description: "The domains this server receives mail for, and how each one sends.", admin: true },
            { key: "import", href: "/settings/import", label: "Import mail", icon: Download, title: "Import mail", description: "Bring in mail from Resend or from .eml files into any inbox.", admin: true },
            { key: "stats", href: "/settings/stats", label: "Statistics", icon: BarChart3, title: "Statistics", description: "How many accounts, domains and messages the server has, mail per day, and disk use.", admin: true },
            { key: "blocklist", href: "/settings/blocklist", label: "Server block list", icon: ShieldBan, title: "Server block list", description: "Senders, subjects and text whose mail goes to Spam for everyone on this server.", admin: true },
            { key: "branding", href: "/settings/branding", label: "Branding", icon: Palette, title: "Branding", description: "The service’s name, the sign-in picture, and an announcement for everyone.", admin: true },
            { key: "updates", href: "/settings/updates", label: "Updates", icon: ArrowUpCircle, title: "Updates", description: "The version this server runs, and installing new releases from here.", admin: true },
            { key: "backups", href: "/settings/backups", label: "Backups", icon: DatabaseBackup, title: "Backups", description: "Daily copies of the database, a full download of the server’s mail, and how long trash and spam are kept.", admin: true },
        ],
    },
];

export default function SettingsLayout({ children }: { children: React.ReactNode }) {
    const pathname = usePathname();
    const { isAdmin } = useAuth();
    // The version the server runs, shown to everyone below the list; admins
    // also see when a newer release is out (from maild's last check)
    const [version, setVersion] = useState("");
    const [updateReady, setUpdateReady] = useState(false);
    useEffect(() => {
        AboutAPI.get().then((a) => setVersion(a.version)).catch(() => {});
    }, []);
    useEffect(() => {
        if (!isAdmin) return;
        UpdatesAPI.status().then((s) => setUpdateReady(s.update_available)).catch(() => {});
    }, [isAdmin, pathname]);

    const visible = groups
        .map((g) => ({ ...g, pages: g.pages.filter((p) => !p.admin || isAdmin) }))
        .filter((g) => g.pages.length > 0);
    const all = visible.flatMap((g) => g.pages);
    // The most specific match wins, so /settings/domains/setup is Domains
    const active =
        all.filter((p) => p.href !== "/settings" && pathname.startsWith(p.href)).sort((a, b) => b.href.length - a.href.length)[0] ??
        all[0];

    return (
        <div className="h-full overflow-y-auto">
            <div className="mx-auto flex max-w-6xl flex-col gap-6 px-4 py-6 md:flex-row md:gap-10 md:px-8 md:py-10">
                <aside className="md:w-52 md:shrink-0">
                    <h1 className="mb-4 hidden px-2 text-lg font-semibold md:block">Settings</h1>
                    {/* A row of chips on phones, a grouped list beside the page from md up */}
                    <nav aria-label="Settings" className="-mx-4 flex gap-1 overflow-x-auto px-4 [scrollbar-width:none] md:mx-0 md:flex-col md:gap-5 md:overflow-visible md:px-0">
                        {visible.map((group) => (
                            <div key={group.label} className="flex gap-1 md:flex-col md:gap-0.5">
                                <p className="hidden px-2 pb-1 text-[11px] font-medium uppercase tracking-wide text-muted-foreground/80 md:block">
                                    {group.label}
                                </p>
                                {group.pages.map((page) => {
                                    const current = page.key === active.key;
                                    return (
                                        <Link
                                            key={page.key}
                                            href={page.href}
                                            aria-current={current ? "page" : undefined}
                                            className={cn(
                                                "flex h-8 shrink-0 items-center gap-2 whitespace-nowrap rounded-md px-2.5 text-[13px] transition-colors",
                                                current
                                                    ? "bg-accent font-medium text-foreground"
                                                    : "text-muted-foreground hover:bg-accent/60 hover:text-foreground"
                                            )}
                                        >
                                            <page.icon className={cn("h-4 w-4", current && "text-brand")} />
                                            {page.label}
                                            {page.key === "updates" && updateReady && (
                                                <span className="h-1.5 w-1.5 rounded-full bg-brand" aria-label="Update available" />
                                            )}
                                        </Link>
                                    );
                                })}
                            </div>
                        ))}
                    </nav>
                    {version && (
                        <p className="mt-2 px-2 text-[11px] text-muted-foreground/80 md:mt-6">
                            MailService <span className="font-mono">{version}</span>
                        </p>
                    )}
                </aside>

                <main className="min-w-0 flex-1">
                    <header className="mb-6 border-b pb-5">
                        <h2 className="text-xl font-semibold">{active.title}</h2>
                        <p className="mt-1 text-[13px] text-muted-foreground">{active.description}</p>
                    </header>
                    {children}
                </main>
            </div>
        </div>
    );
}
