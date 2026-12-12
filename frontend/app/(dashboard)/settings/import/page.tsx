"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import {
    AlertCircle,
    ArrowUpRight,
    Check,
    CircleDashed,
    CloudDownload,
    FileUp,
    KeyRound,
    Loader2,
    ShieldOff,
    Upload,
    X,
} from "lucide-react";
import {
    ImportAPI,
    MailServiceAPI,
    notifyMailChanged,
    type Domain,
    type ImportResult,
    type Inbox,
    type ResendKey,
    type ResendMessage,
} from "@/lib/api";
import { displayName, errorMessage, formatBytes, formatListDate } from "@/lib/format";
import { useAuth } from "@/lib/context/AuthContext";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/Button";
import { Badge } from "@/components/ui/Badge";
import { Field, FormMessage, Select } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { EmptyState } from "@/components/ui/EmptyState";
import { segmentItem, segmentTrack } from "@/components/ui/Segmented";

const RESEND_KEYS = "https://resend.com/api-keys";

// Where one message stands in an import
type Status = "new" | "present" | "working" | "imported" | "duplicate" | "failed";

const statusBadge: Record<Status, { label: string; variant: "outline" | "success" | "danger" | "secondary" | "brand" }> = {
    new: { label: "New", variant: "brand" },
    present: { label: "Already here", variant: "secondary" },
    working: { label: "Importing", variant: "outline" },
    imported: { label: "Imported", variant: "success" },
    duplicate: { label: "Already here", variant: "secondary" },
    failed: { label: "Failed", variant: "danger" },
};

function outcome(res: ImportResult): Status {
    return res.duplicate ? "duplicate" : "imported";
}

// What an import writes to: one inbox, or (from Resend) every address on a domain
const DOMAIN_PREFIX = "domain:";

export default function ImportPage() {
    const { isAdmin } = useAuth();
    const [inboxes, setInboxes] = useState<Inbox[] | null>(null);
    const [domains, setDomains] = useState<Domain[]>([]);
    const [target, setTarget] = useState("");
    const [source, setSource] = useState<"resend" | "eml">("resend");

    useEffect(() => {
        if (!isAdmin) return;
        Promise.all([MailServiceAPI.listInboxes(), MailServiceAPI.listDomains()])
            .then(([list, ds]) => {
                const sorted = [...list].sort((a, b) => a.address.localeCompare(b.address));
                const names = [...ds].sort((a, b) => a.name.localeCompare(b.name));
                setInboxes(sorted);
                setDomains(names);
                // A whole domain first: that's how Resend held the mail
                setTarget((current) => current || (names[0] ? DOMAIN_PREFIX + names[0].name : sorted[0]?.address ?? ""));
            })
            .catch(() => setInboxes([]));
    }, [isAdmin]);

    if (!isAdmin) {
        return (
            <EmptyState
                icon={ShieldOff}
                title="Administrators only"
                description="An administrator can import old mail into your inbox."
            />
        );
    }

    if (inboxes === null) {
        return (
            <div className="flex justify-center py-16 text-muted-foreground">
                <Loader2 className="h-5 w-5 animate-spin" />
            </div>
        );
    }

    if (domains.length === 0) {
        return (
            <div className="rounded-xl border">
                <EmptyState
                    icon={CloudDownload}
                    title="Add a domain first"
                    description="Mail is imported into the addresses of a domain on this server."
                    action={<Link href="/settings/domains" className="text-[13px] font-medium underline underline-offset-4">Go to domains</Link>}
                />
            </div>
        );
    }

    // .eml files carry no routing, so they always go into one inbox
    const domainTarget = target.startsWith(DOMAIN_PREFIX) && source === "resend" ? target.slice(DOMAIN_PREFIX.length) : "";
    const inboxTarget = target.startsWith(DOMAIN_PREFIX)
        ? inboxes.find((i) => i.domain === target.slice(DOMAIN_PREFIX.length))?.address ?? ""
        : target;
    const holder = inboxes.find((i) => i.address === inboxTarget);

    return (
        <div className="space-y-6">
            <section className="rounded-xl border bg-card p-5">
                <div className="grid gap-5 md:grid-cols-[minmax(0,1fr)_auto] md:items-end">
                    <Field
                        label="Import into"
                        htmlFor="import-inbox"
                        hint={domainTarget
                            ? <>Every message Resend received for an address on <span className="text-foreground">{domainTarget}</span> goes into that address&apos;s inbox here, and belongs to whoever reads it.</>
                            : holder?.user_id
                                ? <>Imported mail belongs to <span className="text-foreground">{holder.username}</span>, who reads this address.</>
                                : "No one holds this address yet, so only administrators will see the imported mail until it's assigned."}
                    >
                        <Select
                            id="import-inbox"
                            value={source === "eml" ? inboxTarget : target}
                            onChange={(e) => setTarget(e.target.value)}
                        >
                            {domains.map((d) => {
                                const own = inboxes.filter((i) => i.domain === d.name);
                                if (source === "eml" && own.length === 0) return null;
                                return (
                                    <optgroup key={d.id} label={d.name}>
                                        {source === "resend" && (
                                            <option value={DOMAIN_PREFIX + d.name}>Every address on {d.name}</option>
                                        )}
                                        {own.map((i) => (
                                            <option key={i.address} value={i.address}>
                                                {i.address}{i.username ? ` (${i.username})` : ""}
                                            </option>
                                        ))}
                                    </optgroup>
                                );
                            })}
                        </Select>
                    </Field>
                    <div className="space-y-1.5">
                        <p className="text-[13px] font-medium">From</p>
                        <div className={segmentTrack} role="tablist" aria-label="Where the mail comes from">
                            {([["resend", "Resend", CloudDownload], ["eml", ".eml files", FileUp]] as const).map(([key, label, Icon]) => (
                                <button
                                    key={key}
                                    type="button"
                                    role="tab"
                                    aria-selected={source === key}
                                    onClick={() => setSource(key)}
                                    className={segmentItem(source === key, "h-7 gap-1.5 px-3")}
                                >
                                    <Icon className="h-3.5 w-3.5" />
                                    {label}
                                </button>
                            ))}
                        </div>
                    </div>
                </div>
            </section>

            {/* Keyed by target: switching starts that import afresh */}
            {source === "resend" ? (
                <ResendImport
                    key={target}
                    domain={domainTarget}
                    address={domainTarget ? "" : inboxTarget}
                    targetDomain={domainTarget || inboxTarget.split("@")[1] || ""}
                />
            ) : inboxTarget ? (
                <EmlImport key={inboxTarget} address={inboxTarget} />
            ) : (
                <p className="text-[13px] text-muted-foreground">Create an inbox from the sidebar to import .eml files into it.</p>
            )}

            <p className="text-xs leading-5 text-muted-foreground">
                Messages an inbox already has (same Message-ID) are skipped, so an import can be run again safely.
                Each message keeps the time it was first received.
            </p>
        </div>
    );
}

// A numbered part of an import
function Panel({ n, title, description, children, muted }: {
    n: number;
    title: string;
    description?: React.ReactNode;
    children?: React.ReactNode;
    muted?: boolean;
}) {
    return (
        <section className={cn("rounded-xl border bg-card", muted && "opacity-60")}>
            <div className="flex gap-3 px-5 pt-5">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-secondary text-xs font-medium tabular-nums">{n}</span>
                <div className="min-w-0 pt-0.5">
                    <h3 className="text-sm font-medium leading-tight">{title}</h3>
                    {description && <p className="mt-1 text-[13px] leading-5 text-muted-foreground">{description}</p>}
                </div>
            </div>
            <div className="space-y-4 p-5 pl-14">{children}</div>
        </section>
    );
}

function Progress({ done, total, label }: { done: number; total: number; label: string }) {
    const pct = total ? Math.round((done / total) * 100) : 0;
    return (
        <div className="space-y-1.5" role="status">
            <div className="flex justify-between text-xs text-muted-foreground">
                <span>{label}</span>
                <span className="tabular-nums">{done} / {total}</span>
            </div>
            <div className="h-1.5 overflow-hidden rounded-full bg-secondary">
                <div className="h-full rounded-full bg-brand transition-[width] duration-300" style={{ width: `${pct}%` }} />
            </div>
        </div>
    );
}

function Summary({ counts }: { counts: Partial<Record<Status, number>> }) {
    const parts = [
        counts.imported ? `${counts.imported} imported` : null,
        counts.duplicate ? `${counts.duplicate} already there` : null,
        counts.failed ? `${counts.failed} failed` : null,
    ].filter(Boolean);
    if (!parts.length) return null;
    return (
        <p className={cn("flex items-center gap-2 text-[13px]", counts.failed ? "text-destructive" : "text-success")}>
            {counts.failed ? <AlertCircle className="h-4 w-4" /> : <Check className="h-4 w-4" />}
            {parts.join(", ")}.
        </p>
    );
}

const keyOption = (on: boolean, disabled: boolean) =>
    cn(
        "flex items-center gap-3 rounded-lg border px-3 py-2.5 text-[13px] transition-colors",
        on ? "border-brand/50 bg-brand/5" : "hover:bg-accent/40",
        disabled ? "opacity-60" : "cursor-pointer"
    );

function tally<T extends { status: Status }>(rows: T[]) {
    const counts: Partial<Record<Status, number>> = {};
    for (const r of rows) counts[r.status] = (counts[r.status] ?? 0) + 1;
    return counts;
}

interface ResendRow extends ResendMessage {
    key: string; // one message can go to several inboxes on a domain
    status: Status;
    error?: string;
}

// Where the Resend API key comes from: a domain's saved relay password, or typed in
type KeyChoice = { kind: "saved"; domainId: string } | { kind: "typed" };

function ResendImport({ address, domain, targetDomain }: { address: string; domain: string; targetDomain: string }) {
    const [savedKeys, setSavedKeys] = useState<{ id: string; name: string }[] | null>(null);
    const [keyChoice, setKeyChoice] = useState<KeyChoice>({ kind: "typed" });
    const [apiKey, setApiKey] = useState("");
    const [resendAddress, setResendAddress] = useState("");
    const [rows, setRows] = useState<ResendRow[] | null>(null);
    const [next, setNext] = useState("");
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const [running, setRunning] = useState(false);
    const [progress, setProgress] = useState({ done: 0, total: 0 });
    const stop = useRef(false);

    // Offer saved keys; prefer the one of the domain being imported
    useEffect(() => {
        ImportAPI.resendKeys()
            .then((keys) => {
                setSavedKeys(keys);
                const own = keys.find((k) => k.name === targetDomain) ?? keys[0];
                if (own) setKeyChoice({ kind: "saved", domainId: own.id });
            })
            .catch(() => setSavedKeys([]));
    }, [targetDomain]);

    const key: ResendKey = keyChoice.kind === "saved" ? { key_domain: keyChoice.domainId } : { api_key: apiKey.trim() };
    const hasKey = keyChoice.kind === "saved" || !!apiKey.trim();
    const lookup = domain
        ? { ...key, domain }
        : { ...key, address, source: resendAddress.trim() || undefined };
    const scope = domain ? `addresses on ${domain}` : resendAddress.trim() || address;

    async function find(more = false) {
        setLoading(true);
        setError("");
        try {
            const page = await ImportAPI.resendList({ ...lookup, after: more ? next : undefined });
            const fresh: ResendRow[] = page.emails.map((m) => ({
                ...m,
                address: m.address || address,
                key: `${m.id}:${m.address || address}`,
                status: m.imported ? "present" : "new",
            }));
            setRows((prev) => (more && prev ? [...prev, ...fresh] : fresh));
            setNext(page.next);
            // Everything not already here starts selected
            setSelected((prev) => {
                const s = more ? new Set(prev) : new Set<string>();
                fresh.filter((r) => r.status === "new").forEach((r) => s.add(r.key));
                return s;
            });
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setLoading(false);
        }
    }

    async function run() {
        if (!rows) return;
        const queue = rows.filter((r) => selected.has(r.key) && (r.status === "new" || r.status === "failed"));
        stop.current = false;
        setRunning(true);
        setProgress({ done: 0, total: queue.length });
        const update = (key: string, patch: Partial<ResendRow>) =>
            setRows((prev) => prev && prev.map((r) => (r.key === key ? { ...r, ...patch } : r)));

        for (const [i, row] of queue.entries()) {
            if (stop.current) break;
            update(row.key, { status: "working", error: undefined });
            try {
                const res = await ImportAPI.resendImport({ ...key, address: row.address, id: row.id });
                update(row.key, { status: outcome(res) });
            } catch (err) {
                update(row.key, { status: "failed", error: errorMessage(err) });
            }
            setProgress({ done: i + 1, total: queue.length });
        }
        setSelected(new Set());
        setRunning(false);
        notifyMailChanged();
    }

    const importable = rows?.filter((r) => selected.has(r.key) && (r.status === "new" || r.status === "failed")) ?? [];
    const selectable = rows?.filter((r) => r.status === "new" || r.status === "failed") ?? [];
    const allSelected = selectable.length > 0 && selectable.every((r) => selected.has(r.key));
    const counts = useMemo(() => tally(rows ?? []), [rows]);

    const toggle = (k: string) =>
        setSelected((prev) => {
            const s = new Set(prev);
            if (s.has(k)) s.delete(k);
            else s.add(k);
            return s;
        });

    return (
        <div className="space-y-4">
            <Panel
                n={1}
                title="Connect to Resend"
                description={savedKeys?.length
                    ? "Use the API key a domain already sends with (Resend's SMTP password is an API key), or paste another."
                    : <>Create an API key with <span className="text-foreground">Full access</span> in Resend, then paste it here. It&apos;s used only while this page is open and is never saved.</>}
            >
                <form
                    className="space-y-4"
                    onSubmit={(e) => {
                        e.preventDefault();
                        find();
                    }}
                >
                    {savedKeys && savedKeys.length > 0 && (
                        <div className="space-y-2" role="radiogroup" aria-label="Resend API key">
                            {savedKeys.map((k) => {
                                const on = keyChoice.kind === "saved" && keyChoice.domainId === k.id;
                                return (
                                    <label key={k.id} className={keyOption(on, running)}>
                                        <input
                                            type="radio"
                                            name="resend-key-choice"
                                            className="accent-[hsl(var(--brand))]"
                                            checked={on}
                                            disabled={running}
                                            onChange={() => setKeyChoice({ kind: "saved", domainId: k.id })}
                                        />
                                        <span className="min-w-0 flex-1">
                                            <span className="block font-medium">Saved key from {k.name}</span>
                                            <span className="block text-xs text-muted-foreground">The SMTP password {k.name} sends with. It stays on the server.</span>
                                        </span>
                                        <KeyRound className="h-4 w-4 text-muted-foreground" />
                                    </label>
                                );
                            })}
                            <label className={keyOption(keyChoice.kind === "typed", running)}>
                                <input
                                    type="radio"
                                    name="resend-key-choice"
                                    className="accent-[hsl(var(--brand))]"
                                    checked={keyChoice.kind === "typed"}
                                    disabled={running}
                                    onChange={() => setKeyChoice({ kind: "typed" })}
                                />
                                <span className="min-w-0 flex-1">
                                    <span className="block font-medium">Paste a different key</span>
                                    <span className="block text-xs text-muted-foreground">Used only while this page is open, never saved.</span>
                                </span>
                            </label>
                        </div>
                    )}
                    <div className="grid gap-4 lg:grid-cols-2">
                        {keyChoice.kind === "typed" && (
                            <Field label="API key" htmlFor="resend-key">
                                <div className="relative">
                                    <KeyRound className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                                    <Input
                                        id="resend-key"
                                        type="password"
                                        className="pl-8 font-mono"
                                        autoComplete="off"
                                        placeholder="re_…"
                                        value={apiKey}
                                        onChange={(e) => setApiKey(e.target.value)}
                                        disabled={running}
                                    />
                                </div>
                            </Field>
                        )}
                        {!domain && (
                            <Field
                                label="Address in Resend"
                                htmlFor="resend-address"
                                hint="Only if it's written differently there: Resend matches upper and lower case exactly."
                            >
                                <Input
                                    id="resend-address"
                                    placeholder={address}
                                    value={resendAddress}
                                    onChange={(e) => setResendAddress(e.target.value)}
                                    disabled={running}
                                />
                            </Field>
                        )}
                    </div>
                    <div className="flex flex-wrap items-center gap-3">
                        <Button type="submit" disabled={!hasKey || loading || running}>
                            {loading && !rows ? <Loader2 className="animate-spin" /> : <CloudDownload />}
                            Find messages
                        </Button>
                        <a
                            href={RESEND_KEYS}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex items-center gap-0.5 text-[13px] text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
                        >
                            Open Resend API keys
                            <ArrowUpRight className="h-3 w-3" />
                        </a>
                    </div>
                    {error && <FormMessage>{error}</FormMessage>}
                </form>
            </Panel>

            <Panel
                n={2}
                title="Choose messages"
                muted={!rows}
                description={rows
                    ? rows.length
                        ? `${rows.length} message${rows.length === 1 ? "" : "s"} Resend received for ${scope}${next ? " so far" : ""}.`
                        : next
                            ? `Nothing for ${scope} on this page of Resend's mail yet; load more to keep looking.`
                            : `Resend has no mail for ${scope}. Resend keeps received mail only for your plan's retention period.`
                    : `The messages Resend still has for ${scope} appear here.`}
            >
                {rows && (rows.length > 0 || next) && (
                    <>
                        {rows.length > 0 && <div className="overflow-hidden rounded-lg border">
                            <div className="flex h-9 items-center gap-3 border-b bg-muted/40 px-3 text-xs text-muted-foreground">
                                <input
                                    type="checkbox"
                                    aria-label="Select all new messages"
                                    className="h-3.5 w-3.5 accent-[hsl(var(--brand))]"
                                    checked={allSelected}
                                    disabled={running || selectable.length === 0}
                                    onChange={() => setSelected(allSelected ? new Set() : new Set(selectable.map((r) => r.key)))}
                                />
                                <span className="flex-1">Message</span>
                                <span className="hidden w-24 sm:block">Received</span>
                                <span className="w-24 text-right">Status</span>
                            </div>
                            <ul className="max-h-[420px] divide-y overflow-y-auto">
                                {rows.map((row) => {
                                    const canPick = row.status === "new" || row.status === "failed";
                                    return (
                                        <li key={row.key}>
                                            <label className={cn("flex items-center gap-3 px-3 py-2.5 text-[13px]", canPick && !running && "cursor-pointer hover:bg-accent/50")}>
                                                <input
                                                    type="checkbox"
                                                    className="h-3.5 w-3.5 accent-[hsl(var(--brand))]"
                                                    checked={selected.has(row.key)}
                                                    disabled={!canPick || running}
                                                    onChange={() => toggle(row.key)}
                                                />
                                                <span className="min-w-0 flex-1">
                                                    <span className="block truncate font-medium">{row.subject || "(no subject)"}</span>
                                                    <span className="block truncate text-xs text-muted-foreground">
                                                        {row.error ? <span className="text-destructive">{row.error}</span> : displayName(row.from)}
                                                        {domain && !row.error && (
                                                            <> → <span className="text-foreground/80">{row.address.split("@")[0]}</span></>
                                                        )}
                                                    </span>
                                                </span>
                                                <span className="hidden w-24 shrink-0 text-xs tabular-nums text-muted-foreground sm:block">
                                                    {row.received_at ? formatListDate(row.received_at) : ""}
                                                </span>
                                                <span className="flex w-24 shrink-0 justify-end">
                                                    <Badge variant={statusBadge[row.status].variant}>
                                                        {row.status === "working" && <Loader2 className="h-3 w-3 animate-spin" />}
                                                        {statusBadge[row.status].label}
                                                    </Badge>
                                                </span>
                                            </label>
                                        </li>
                                    );
                                })}
                            </ul>
                        </div>}
                        {next && (
                            <Button variant="outline" size="sm" onClick={() => find(true)} disabled={loading || running}>
                                {loading && <Loader2 className="animate-spin" />}
                                Load more
                            </Button>
                        )}
                    </>
                )}
            </Panel>

            <Panel n={3} title="Import" muted={!rows || rows.length === 0}>
                {running ? (
                    <div className="space-y-3">
                        <Progress done={progress.done} total={progress.total} label="Downloading from Resend and saving…" />
                        <Button variant="outline" size="sm" onClick={() => (stop.current = true)}>
                            <X />
                            Stop after this message
                        </Button>
                    </div>
                ) : (
                    <div className="flex flex-wrap items-center gap-4">
                        <Button onClick={run} disabled={importable.length === 0}>
                            <Upload />
                            {importable.length
                                ? `Import ${importable.length} message${importable.length === 1 ? "" : "s"}`
                                : "Import"}
                        </Button>
                        <Summary counts={counts} />
                    </div>
                )}
            </Panel>
        </div>
    );
}

interface FileRow {
    file: File;
    key: string;
    status: Status;
    subject?: string;
    error?: string;
}

function EmlImport({ address }: { address: string }) {
    const [rows, setRows] = useState<FileRow[]>([]);
    const [dragging, setDragging] = useState(false);
    const [running, setRunning] = useState(false);
    const [progress, setProgress] = useState({ done: 0, total: 0 });
    const input = useRef<HTMLInputElement>(null);
    const stop = useRef(false);

    function add(files: FileList | File[]) {
        const picked = Array.from(files).filter((f) => f.name.toLowerCase().endsWith(".eml") || f.type === "message/rfc822");
        setRows((prev) => {
            const have = new Set(prev.map((r) => r.key));
            const fresh = picked
                .map((file) => ({ file, key: `${file.name}:${file.size}:${file.lastModified}`, status: "new" as Status }))
                .filter((r) => !have.has(r.key));
            return [...prev, ...fresh];
        });
    }

    async function run() {
        const queue = rows.filter((r) => r.status === "new" || r.status === "failed");
        stop.current = false;
        setRunning(true);
        setProgress({ done: 0, total: queue.length });
        const update = (key: string, patch: Partial<FileRow>) =>
            setRows((prev) => prev.map((r) => (r.key === key ? { ...r, ...patch } : r)));

        for (const [i, row] of queue.entries()) {
            if (stop.current) break;
            update(row.key, { status: "working", error: undefined });
            try {
                const res = await ImportAPI.uploadEml(address, row.file);
                update(row.key, { status: outcome(res), subject: res.subject });
            } catch (err) {
                update(row.key, { status: "failed", error: errorMessage(err) });
            }
            setProgress({ done: i + 1, total: queue.length });
        }
        setRunning(false);
        notifyMailChanged();
    }

    const pending = rows.filter((r) => r.status === "new" || r.status === "failed");
    const counts = tally(rows);

    return (
        <div className="space-y-4">
            <Panel n={1} title="Add .eml files" description="Most mail apps and providers can export messages as .eml files. Drop as many as you like.">
                <button
                    type="button"
                    onClick={() => input.current?.click()}
                    onDragOver={(e) => {
                        e.preventDefault();
                        setDragging(true);
                    }}
                    onDragLeave={() => setDragging(false)}
                    onDrop={(e) => {
                        e.preventDefault();
                        setDragging(false);
                        add(e.dataTransfer.files);
                    }}
                    disabled={running}
                    className={cn(
                        "flex w-full flex-col items-center justify-center gap-2 rounded-lg border border-dashed px-6 py-10 text-center transition-colors",
                        dragging ? "border-brand bg-brand/5" : "hover:border-foreground/30 hover:bg-accent/40"
                    )}
                >
                    <span className="flex h-10 w-10 items-center justify-center rounded-full bg-secondary">
                        <FileUp className="h-4 w-4" />
                    </span>
                    <span className="text-[13px] font-medium">Drop .eml files here, or click to choose</span>
                    <span className="text-xs text-muted-foreground">Each file is one message</span>
                </button>
                <input
                    ref={input}
                    type="file"
                    accept=".eml,message/rfc822"
                    multiple
                    className="hidden"
                    onChange={(e) => {
                        if (e.target.files) add(e.target.files);
                        e.target.value = "";
                    }}
                />

                {rows.length > 0 && (
                    <ul className="max-h-[360px] divide-y overflow-y-auto rounded-lg border">
                        {rows.map((row) => (
                            <li key={row.key} className="flex items-center gap-3 px-3 py-2 text-[13px]">
                                {row.status === "working" ? (
                                    <Loader2 className="h-4 w-4 shrink-0 animate-spin text-muted-foreground" />
                                ) : row.status === "imported" ? (
                                    <Check className="h-4 w-4 shrink-0 text-success" />
                                ) : row.status === "failed" ? (
                                    <AlertCircle className="h-4 w-4 shrink-0 text-destructive" />
                                ) : (
                                    <CircleDashed className="h-4 w-4 shrink-0 text-muted-foreground" />
                                )}
                                <span className="min-w-0 flex-1">
                                    <span className="block truncate">{row.subject || row.file.name}</span>
                                    <span className="block truncate text-xs text-muted-foreground">
                                        {row.error ? <span className="text-destructive">{row.error}</span> : `${row.file.name} · ${formatBytes(row.file.size)}`}
                                    </span>
                                </span>
                                <Badge variant={statusBadge[row.status].variant}>{statusBadge[row.status].label}</Badge>
                                {row.status === "new" && !running && (
                                    <button
                                        type="button"
                                        aria-label={`Remove ${row.file.name}`}
                                        className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
                                        onClick={() => setRows((prev) => prev.filter((r) => r.key !== row.key))}
                                    >
                                        <X className="h-3.5 w-3.5" />
                                    </button>
                                )}
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>

            <Panel n={2} title="Import" muted={rows.length === 0}>
                {running ? (
                    <div className="space-y-3">
                        <Progress done={progress.done} total={progress.total} label="Uploading and saving…" />
                        <Button variant="outline" size="sm" onClick={() => (stop.current = true)}>
                            <X />
                            Stop after this file
                        </Button>
                    </div>
                ) : (
                    <div className="flex flex-wrap items-center gap-4">
                        <Button onClick={run} disabled={pending.length === 0}>
                            <Upload />
                            {pending.length ? `Import ${pending.length} file${pending.length === 1 ? "" : "s"}` : "Import"}
                        </Button>
                        {rows.length > 0 && pending.length === 0 && (
                            <Button variant="ghost" size="sm" onClick={() => setRows([])}>Clear list</Button>
                        )}
                        <Summary counts={counts} />
                    </div>
                )}
            </Panel>
        </div>
    );
}
