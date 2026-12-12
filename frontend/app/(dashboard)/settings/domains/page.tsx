"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { Globe, Loader2, ShieldOff, MoreHorizontal, Plus, RefreshCw, Rocket, Settings2, Trash2 } from "lucide-react";
import { MailServiceAPI, canSend, type Domain, type OutboundConfig } from "@/lib/api";
import { errorMessage, formatDate } from "@/lib/format";
import { useAuth } from "@/lib/context/AuthContext";
import { useDomain } from "@/lib/context/DomainContext";
import { Button, buttonStyles } from "@/components/ui/Button";
import { Badge } from "@/components/ui/Badge";
import { Input } from "@/components/ui/Input";
import { Field, FormMessage, Select } from "@/components/ui/Field";
import { Dialog } from "@/components/ui/Dialog";
import { EmptyState } from "@/components/ui/EmptyState";
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";
import { CloudflareTokens } from "@/components/domains/CloudflareTokens";
import { AddDomainDialog } from "@/components/domains/AddDomainDialog";

// Outbound mail goes through an SMTP relay (e.g. smtp.resend.com, Brevo, SES)
const providers = [
    { value: "", label: "None (internal mail only)" },
    { value: "smtp", label: "SMTP relay" },
];

const providerLabel = (p: string) => providers.find((x) => x.value === p)?.label ?? p;

const generateSecret = () =>
    Array.from(crypto.getRandomValues(new Uint8Array(32)))
        .map((b) => b.toString(16).padStart(2, "0"))
        .join("");

export default function DomainsSettingsPage() {
    const { isAdmin } = useAuth();
    const { domains, isLoading, refreshDomains } = useDomain();
    const router = useRouter();
    const confirm = useConfirm();
    const toast = useToast();

    const [adding, setAdding] = useState(false);
    const [configuring, setConfiguring] = useState<Domain | null>(null);

    const guideFor = (domain: Domain, section = "") => `/settings/domains/setup?domain=${domain.id}${section}`;

    // ?sending=<domain id> (linked from the setup guide) opens that domain's
    // Sending dialog. Read from the URL directly so the page stays static.
    useEffect(() => {
        const id = new URLSearchParams(window.location.search).get("sending");
        const target = id ? domains.find((d) => d.id === id) : undefined;
        if (!target) return;
        setConfiguring(target);
        router.replace("/settings/domains");
    }, [domains, router]);


    async function handleDelete(domain: Domain) {
        const ok = await confirm({
            title: `Remove ${domain.name}?`,
            description: "New mail for this domain will be rejected and its addresses are unassigned. Messages already received are kept.",
            confirmLabel: "Remove domain",
            destructive: true,
        });
        if (!ok) return;

        try {
            await MailServiceAPI.deleteDomain(domain.id);
            await refreshDomains();
            toast({ title: `${domain.name} removed` });
        } catch (err) {
            toast({ title: "Couldn't remove domain", description: errorMessage(err), tone: "error" });
        }
    }

    async function handleRotate(domain: Domain) {
        const ok = await confirm({
            title: `Rotate the secret for ${domain.name}?`,
            description: "The current secret stops working immediately. Update HMAC_KEY in your Cloudflare worker right after.",
            confirmLabel: "Rotate secret",
            destructive: true,
        });
        if (!ok) return;

        try {
            await MailServiceAPI.updateDomain(domain.id, { hmac_secret: generateSecret() });
            await refreshDomains();
            toast({ title: "Secret rotated", description: "Update HMAC_KEY in the worker now." });
            router.push(guideFor(domain, "&method=manual&step=secrets"));
        } catch (err) {
            toast({ title: "Couldn't rotate secret", description: errorMessage(err), tone: "error" });
        }
    }

    if (!isAdmin) {
        return (
            <EmptyState
                icon={ShieldOff}
                title="Administrators only"
                description="Domains are set up by an administrator. Ask one to add an address for you."
            />
        );
    }

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="text-[13px] text-muted-foreground">
                    {`${domains.length} ${domains.length === 1 ? "domain" : "domains"}. Give people addresses on them in Admin.`}
                </p>
                <Button onClick={() => setAdding(true)}>
                    <Plus />
                    Add domain
                </Button>
            </div>

            {!isLoading && domains.length === 0 ? (
                <div className="rounded-xl border">
                    <EmptyState
                        icon={Globe}
                        title="No domains yet"
                        description="Add a domain you own, then route its mail through Cloudflare to start receiving."
                        action={<Button onClick={() => setAdding(true)}><Plus />Add domain</Button>}
                    />
                </div>
            ) : (
                <div className="divide-y rounded-xl border bg-card">
                    {domains.map((domain) => (
                        <div key={domain.id} className="flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-center">
                            <span className="hidden h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-brand/10 text-brand sm:flex">
                                <Globe className="h-4 w-4" />
                            </span>
                            <div className="min-w-0 flex-1 space-y-1.5">
                                <div className="flex flex-wrap items-center gap-2">
                                    <span className="truncate text-sm font-medium">{domain.name}</span>
                                    <Badge variant="success">Receiving</Badge>
                                    {canSend(domain)
                                        ? <Badge variant="outline">Sends via {providerLabel(domain.outbound_provider)}</Badge>
                                        : <Badge variant="outline">Internal mail only</Badge>}
                                </div>
                                <p className="text-xs text-muted-foreground">Added {formatDate(domain.created_at)}</p>
                            </div>
                            <div className="flex items-center gap-2">
                                <Link href={guideFor(domain)} className={buttonStyles({ variant: "outline", size: "sm" })}>
                                    <Rocket />
                                    Setup guide
                                </Link>
                                <Button variant="outline" size="sm" onClick={() => setConfiguring(domain)}>
                                    <Settings2 />
                                    Sending
                                </Button>
                                <Menu
                                    trigger={
                                        <Button variant="ghost" size="icon-sm" aria-label={`More actions for ${domain.name}`}>
                                            <MoreHorizontal />
                                        </Button>
                                    }
                                >
                                    <MenuItem icon={RefreshCw} onSelect={() => handleRotate(domain)}>Rotate secret</MenuItem>
                                    <MenuSeparator />
                                    <MenuItem icon={Trash2} destructive onSelect={() => handleDelete(domain)}>Remove domain</MenuItem>
                                </Menu>
                            </div>
                        </div>
                    ))}
                    {isLoading && domains.length === 0 && (
                        <div className="flex justify-center p-8 text-muted-foreground">
                            <Loader2 className="h-5 w-5 animate-spin" />
                        </div>
                    )}
                </div>
            )}

            <CloudflareTokens />

            <AddDomainDialog
                open={adding}
                onClose={() => setAdding(false)}
                onAdded={async (domain) => {
                    setAdding(false);
                    await refreshDomains();
                    router.push(guideFor(domain));
                }}
            />
            <SendingDialog
                domain={configuring}
                onClose={() => setConfiguring(null)}
                onSaved={async () => {
                    setConfiguring(null);
                    await refreshDomains();
                    toast({ title: "Sending settings saved" });
                }}
            />
        </div>
    );
}

function SendingDialog({ domain, onClose, onSaved }: {
    domain: Domain | null;
    onClose: () => void;
    onSaved: () => void;
}) {
    const [form, setForm] = useState<OutboundConfig & { provider: string }>({ provider: "" });
    const [loadedFor, setLoadedFor] = useState<string | null>(null);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    // Reset the form whenever a different domain is opened
    if (domain && loadedFor !== domain.id) {
        setLoadedFor(domain.id);
        const cfg = domain.outbound_config || {};
        // 587 (STARTTLS) unless another port was saved, shown in the field rather than as a hint
        setForm({ ...cfg, smtp_port: cfg.smtp_port || 587, provider: domain.outbound_provider || "" });
        setError(null);
    }
    if (!domain && loadedFor) setLoadedFor(null);

    const set = (patch: Partial<typeof form>) => setForm((f) => ({ ...f, ...patch }));

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        if (!domain) return;
        setSaving(true);
        setError(null);
        try {
            await MailServiceAPI.updateDomain(domain.id, { outbound_provider: form.provider, outbound_config: form });
            onSaved();
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <Dialog
            open={!!domain}
            onClose={onClose}
            title="Sending"
            description={<>Choose how mail from <span className="text-foreground">{domain?.name}</span> is delivered.</>}
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" form="sending-config" disabled={saving}>
                        {saving && <Loader2 className="animate-spin" />}
                        Save
                    </Button>
                </>
            }
        >
            <form id="sending-config" onSubmit={handleSubmit} className="space-y-4">
                <Field label="Provider" htmlFor="sending-provider">
                    <Select id="sending-provider" value={form.provider} onChange={(e) => set({ provider: e.target.value })}>
                        {providers.map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
                    </Select>
                </Field>

                {form.provider === "smtp" && (
                    <div className="space-y-4 rounded-lg border bg-muted/30 p-4">
                        <div className="grid grid-cols-3 gap-3">
                            <Field label="Host" htmlFor="smtp-host" className="col-span-2" hint="Your provider's relay, e.g. smtp.resend.com">
                                <Input id="smtp-host" value={form.smtp_host || ""} onChange={(e) => set({ smtp_host: e.target.value })} placeholder="smtp.provider.com" />
                            </Field>
                            <Field label="Port" htmlFor="smtp-port">
                                <Input id="smtp-port" type="number" value={form.smtp_port || ""} onChange={(e) => set({ smtp_port: parseInt(e.target.value) || undefined })} placeholder="587" />
                            </Field>
                        </div>
                        <Field label="Username" htmlFor="smtp-user">
                            <Input id="smtp-user" value={form.smtp_user || ""} onChange={(e) => set({ smtp_user: e.target.value })} autoComplete="off" />
                        </Field>
                        <Field
                            label="Password"
                            htmlFor="smtp-pass"
                            hint={form.smtp_pass_set ? "A password is saved. Leave this empty to keep it; enter it again if you change the host, port or username." : undefined}
                        >
                            <Input
                                id="smtp-pass"
                                type="password"
                                value={form.smtp_pass || ""}
                                onChange={(e) => set({ smtp_pass: e.target.value })}
                                placeholder={form.smtp_pass_set ? "••••••••  (saved)" : ""}
                                autoComplete="new-password"
                            />
                        </Field>
                    </div>
                )}

                {!form.provider && (
                    <p className="text-[13px] text-muted-foreground">
                        Without a relay, people on this domain can still mail anyone on this server; it never leaves the
                        server. Add an SMTP relay only to reach outside addresses.
                    </p>
                )}

                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    );
}
