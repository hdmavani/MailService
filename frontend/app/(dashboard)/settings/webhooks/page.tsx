"use client";

import { useEffect, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronRight, Loader2, Plus, Send, Trash2, Webhook as WebhookIcon, XCircle } from "lucide-react";
import { MailServiceAPI, WebhooksAPI, type Inbox, type Webhook, type WebhookDelivery } from "@/lib/api";
import { useAuth } from "@/lib/context/AuthContext";
import { errorMessage, formatDateTime, formatRelative } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { CodeBlock } from "@/components/ui/CodeBlock";
import { Dialog } from "@/components/ui/Dialog";
import { Field, FormMessage, Select } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { EmptyState } from "@/components/ui/EmptyState";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";

// The last attempt's result, in a few words
function lastResult(h: Webhook): { ok: boolean | null; text: string } {
    if (!h.last_attempt_at) return { ok: null, text: "Nothing sent yet" };
    const when = formatRelative(h.last_attempt_at);
    if (!h.last_error) return { ok: true, text: `Delivered ${when}` };
    return { ok: false, text: `${h.last_error} · ${when}` };
}

// Webhooks: HTTPS endpoints of this account told when mail arrives
export default function WebhooksPage() {
    const { me, isAdmin } = useAuth();
    const [hooks, setHooks] = useState<Webhook[] | null>(null);
    const [inboxes, setInboxes] = useState<Inbox[]>([]);
    const [error, setError] = useState("");
    const [creating, setCreating] = useState(false);
    const [secret, setSecret] = useState<{ hook: Webhook; secret: string } | null>(null);
    const [open, setOpen] = useState<string | null>(null);
    const [testing, setTesting] = useState<string | null>(null);
    const toast = useToast();
    const confirm = useConfirm();

    useEffect(() => {
        WebhooksAPI.list()
            .then(setHooks)
            .catch((err) => {
                setHooks([]);
                setError(errorMessage(err));
            });
        // A webhook covers your own inboxes, and for admins also those no one holds
        MailServiceAPI.listInboxes()
            .then((list) => setInboxes(list.filter((i) => i.user_id === me.user.id || (isAdmin && i.user_id === ""))))
            .catch(() => setInboxes([]));
    }, [me.user.id, isAdmin]);

    const replace = (h: Webhook) => setHooks((prev) => prev?.map((x) => (x.id === h.id ? h : x)) ?? null);

    const toggle = async (h: Webhook) => {
        try {
            replace(await WebhooksAPI.update(h.id, { url: h.url, address: h.address, enabled: !h.enabled }));
        } catch (err) {
            toast({ title: "Couldn't change the webhook", description: errorMessage(err), tone: "error" });
        }
    };

    const test = async (h: Webhook) => {
        setTesting(h.id);
        try {
            const d = await WebhooksAPI.test(h.id);
            if (d.status === "delivered") toast({ title: "Test delivered", description: `The endpoint answered ${d.response_status}.` });
            else toast({ title: "Test failed", description: d.last_error || "No answer", tone: "error" });
            setHooks(await WebhooksAPI.list());
        } catch (err) {
            toast({ title: "Couldn't send a test", description: errorMessage(err), tone: "error" });
        } finally {
            setTesting(null);
        }
    };

    const remove = async (h: Webhook) => {
        const ok = await confirm({
            title: "Delete this webhook?",
            description: `${h.url} stops hearing about new mail. Events still waiting are dropped.`,
            confirmLabel: "Delete webhook",
            destructive: true,
        });
        if (!ok) return;
        try {
            await WebhooksAPI.remove(h.id);
            setHooks((prev) => prev?.filter((x) => x.id !== h.id) ?? null);
            toast({ title: "Webhook deleted" });
        } catch (err) {
            toast({ title: "Couldn't delete the webhook", description: errorMessage(err), tone: "error" });
        }
    };

    return (
        <div className="space-y-6">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="max-w-xl text-[13px] leading-5 text-muted-foreground">
                    When mail arrives, maild sends a signed <code className="font-mono text-xs">POST</code> to each webhook
                    with who it&apos;s from, to whom, the subject and where it was filed, never the message itself. The
                    payload and how to check the signature are in <span className="font-mono text-xs">docs/WEBHOOKS.md</span>.
                </p>
                <Button onClick={() => setCreating(true)} disabled={(hooks?.length ?? 0) >= 10}>
                    <Plus />
                    New webhook
                </Button>
            </div>
            {error && <FormMessage>{error}</FormMessage>}

            {hooks === null ? (
                <div className="flex justify-center py-12 text-muted-foreground">
                    <Loader2 className="h-5 w-5 animate-spin" />
                </div>
            ) : hooks.length === 0 ? (
                <div className="rounded-xl border">
                    <EmptyState icon={WebhookIcon} title="No webhooks" description="Add an https:// URL to be told about every new message." />
                </div>
            ) : (
                <ul className="divide-y overflow-hidden rounded-xl border bg-card">
                    {hooks.map((h) => {
                        const r = lastResult(h);
                        const expanded = open === h.id;
                        return (
                            <li key={h.id} className="text-[13px]">
                                <div className="flex items-center gap-3 px-4 py-3">
                                    <button type="button" onClick={() => setOpen(expanded ? null : h.id)} aria-label={expanded ? "Hide recent events" : "Show recent events"}
                                        className="rounded p-0.5 text-muted-foreground hover:text-foreground">
                                        {expanded ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
                                    </button>
                                    <input type="checkbox" checked={h.enabled} onChange={() => toggle(h)} aria-label={`Webhook ${h.url} on`} className="h-4 w-4 shrink-0 accent-primary" />
                                    <span className={`min-w-0 flex-1 ${h.enabled ? "" : "opacity-50"}`}>
                                        <span className="block truncate font-mono text-[12.5px]" title={h.url}>{h.url}</span>
                                        <span className="flex items-center gap-1.5 truncate text-xs text-muted-foreground">
                                            {r.ok === true && <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-500" aria-hidden />}
                                            {r.ok === false && <XCircle className="h-3.5 w-3.5 shrink-0 text-destructive" aria-hidden />}
                                            <span className="truncate">{h.address || "All your inboxes"} · {r.text}</span>
                                        </span>
                                    </span>
                                    <Button variant="ghost" size="sm" onClick={() => test(h)} disabled={testing !== null} className="text-muted-foreground">
                                        {testing === h.id ? <Loader2 className="animate-spin" /> : <Send />}
                                        Send test
                                    </Button>
                                    <Button variant="ghost" size="icon-sm" onClick={() => remove(h)} aria-label={`Delete webhook ${h.url}`} className="text-muted-foreground">
                                        <Trash2 />
                                    </Button>
                                </div>
                                {expanded && <Deliveries hook={h} />}
                            </li>
                        );
                    })}
                </ul>
            )}

            {creating && (
                <CreateDialog
                    inboxes={inboxes}
                    onClose={() => setCreating(false)}
                    onCreated={(res) => {
                        setHooks((prev) => [...(prev ?? []), res.webhook]);
                        setCreating(false);
                        setSecret({ hook: res.webhook, secret: res.secret });
                    }}
                />
            )}
            {secret && (
                <Dialog open onClose={() => setSecret(null)} title="Webhook created" className="max-w-lg"
                    description="Copy the signing secret into your endpoint's configuration now. It isn't shown again."
                    footer={<Button onClick={() => setSecret(null)}>Done</Button>}>
                    <CodeBlock title="Signing secret" code={secret.secret} />
                    <p className="mt-3 text-[13px] leading-5 text-muted-foreground">
                        Each request has <span className="font-mono text-xs">X-MailService-Signature: sha256=…</span>, the
                        HMAC-SHA256 of <span className="font-mono text-xs">X-MailService-Timestamp</span>, a dot, and the raw body.
                        Press <span className="font-medium">Send test</span> to try it.
                    </p>
                </Dialog>
            )}
        </div>
    );
}

function Deliveries({ hook }: { hook: Webhook }) {
    const [list, setList] = useState<WebhookDelivery[] | null>(null);
    useEffect(() => {
        WebhooksAPI.deliveries(hook.id).then(setList).catch(() => setList([]));
    }, [hook]);
    if (list === null) return <p className="px-12 pb-3 text-xs text-muted-foreground">Loading…</p>;
    if (list.length === 0) return <p className="px-12 pb-3 text-xs text-muted-foreground">No events in the last 7 days.</p>;
    return (
        <ul className="mx-4 mb-3 divide-y rounded-lg border bg-background text-xs">
            {list.map((d) => (
                <li key={d.id} className="flex items-center gap-3 px-3 py-2">
                    <span className={d.status === "delivered" ? "text-emerald-500" : d.status === "failed" ? "text-destructive" : "text-muted-foreground"}>
                        {d.status === "delivered" ? "Delivered" : d.status === "failed" ? "Failed" : "Retrying"}
                    </span>
                    <span className="min-w-0 flex-1 truncate">
                        {d.event === "ping" ? "Test" : d.subject || "(no subject)"}
                        {d.last_error && <span className="text-muted-foreground"> · {d.last_error}</span>}
                        {d.status === "pending" && d.next_attempt_at && <span className="text-muted-foreground"> · next try {formatRelative(d.next_attempt_at)}</span>}
                    </span>
                    <span className="shrink-0 text-muted-foreground" title={`${d.attempts} attempt${d.attempts === 1 ? "" : "s"}`}>{formatDateTime(d.created_at)}</span>
                </li>
            ))}
        </ul>
    );
}

function CreateDialog({ inboxes, onClose, onCreated }: {
    inboxes: Inbox[];
    onClose: () => void;
    onCreated: (res: { webhook: Webhook; secret: string }) => void;
}) {
    const [url, setUrl] = useState("https://");
    const [address, setAddress] = useState("");
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");

    const save = async (e: React.FormEvent) => {
        e.preventDefault();
        setSaving(true);
        setError("");
        try {
            onCreated(await WebhooksAPI.create({ url, address }));
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Dialog open onClose={onClose} title="New webhook" className="max-w-lg"
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" form="webhook-form" disabled={saving}>
                        {saving && <Loader2 className="animate-spin" />}
                        Create webhook
                    </Button>
                </>
            }>
            <form id="webhook-form" onSubmit={save} className="space-y-4">
                <Field label="URL" htmlFor="webhook-url" hint="https:// on a public host. Redirects aren't followed.">
                    <Input id="webhook-url" value={url} onChange={(e) => setUrl(e.target.value)} autoCapitalize="none" spellCheck={false} className="font-mono text-[12.5px]" />
                </Field>
                <Field label="Mail to" htmlFor="webhook-address">
                    <Select id="webhook-address" value={address} onChange={(e) => setAddress(e.target.value)}>
                        <option value="">All your inboxes</option>
                        {inboxes.map((i) => <option key={i.address} value={i.address}>{i.address}</option>)}
                    </Select>
                </Field>
                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    );
}
