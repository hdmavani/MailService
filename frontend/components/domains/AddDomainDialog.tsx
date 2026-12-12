"use client";

import { useEffect, useMemo, useState } from "react";
import { ArrowLeft, ArrowUpRight, Check, Cloud, Loader2, RefreshCw, Search, X } from "lucide-react";
import {
    MailServiceAPI,
    type CloudflareConnectResult,
    type CloudflareEmailSetup,
    type CloudflareZone,
    type Domain,
    type SavedCloudflareToken,
} from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { cn } from "@/lib/utils";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Dialog } from "@/components/ui/Dialog";
import { Field, FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { tokenTemplateURL } from "@/components/domains/CloudflareConnect";

const generateSecret = () =>
    Array.from(crypto.getRandomValues(new Uint8Array(32)))
        .map((b) => b.toString(16).padStart(2, "0"))
        .join("");

type Step = "account" | "domain" | "review" | "done" | "manual";

// Adds a domain. The main path starts from a Cloudflare account: pick a saved
// token (or add one), pick one of its domains, see how its mail is set up
// today, choose the Email Worker (reuse one, or a new one), then add and
// connect in one go. Adding by hand is still there for domains set up
// another way.
export function AddDomainDialog({
    open,
    onClose,
    onAdded,
}: {
    open: boolean;
    onClose: () => void;
    onAdded: (domain: Domain) => void;
}) {
    const [step, setStep] = useState<Step>("account");
    const [error, setError] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);

    // Account
    const [savingEnabled, setSavingEnabled] = useState(true);
    const [tokens, setTokens] = useState<SavedCloudflareToken[] | null>(null);
    const [tokenId, setTokenId] = useState("");
    const [newLabel, setNewLabel] = useState("");
    const [newToken, setNewToken] = useState("");
    const [addingToken, setAddingToken] = useState(false);

    // Domain
    const [zones, setZones] = useState<CloudflareZone[] | null>(null);
    const [filter, setFilter] = useState("");
    const [zone, setZone] = useState<CloudflareZone | null>(null);

    // Review
    const [setup, setSetup] = useState<CloudflareEmailSetup | null>(null);
    const [worker, setWorker] = useState("");

    // Done
    const [added, setAdded] = useState<{ domain: Domain; connect: CloudflareConnectResult } | null>(null);

    const inboundUrl = typeof window !== "undefined" ? `${window.location.origin}/api/inbound/email` : "";
    const httpsOrigin = inboundUrl.startsWith("https://");

    const reset = () => {
        setStep("account");
        setError(null);
        setBusy(false);
        setTokens(null);
        setTokenId("");
        setNewLabel("");
        setNewToken("");
        setAddingToken(false);
        setZones(null);
        setFilter("");
        setZone(null);
        setSetup(null);
        setWorker("");
        setAdded(null);
    };

    const close = () => {
        if (added) onAdded(added.domain);
        else onClose();
        reset();
    };

    // Saved Cloudflare tokens, when the dialog opens
    useEffect(() => {
        if (!open) return;
        let live = true;
        MailServiceAPI.listCloudflareTokens()
            .then((list) => {
                if (!live) return;
                setSavingEnabled(list.enabled);
                setTokens(list.tokens);
                if (list.tokens.length > 0) setTokenId(list.tokens[0].id);
                else setAddingToken(list.enabled);
                if (!list.enabled) setStep("manual");
            })
            .catch(() => live && setStep("manual"));
        return () => {
            live = false;
        };
    }, [open]);

    const loadZones = async (id: string) => {
        setBusy(true);
        setError(null);
        try {
            setZones(await MailServiceAPI.listCloudflareZones(id));
            setStep("domain");
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setBusy(false);
        }
    };

    const saveTokenAndContinue = async (e: React.FormEvent) => {
        e.preventDefault();
        setBusy(true);
        setError(null);
        try {
            const saved = await MailServiceAPI.saveCloudflareToken({ label: newLabel.trim(), api_token: newToken.trim() });
            setTokens((t) => [saved, ...(t ?? [])]);
            setTokenId(saved.id);
            setAddingToken(false);
            setNewToken("");
            setBusy(false);
            await loadZones(saved.id);
        } catch (err) {
            setError(errorMessage(err));
            setBusy(false);
        } finally {
            setNewToken("");
        }
    };

    const pickZone = async (z: CloudflareZone) => {
        setZone(z);
        setBusy(true);
        setError(null);
        try {
            const s = await MailServiceAPI.inspectCloudflareZone(tokenId, z.name);
            setSetup(s);
            setWorker(s.suggested);
            setStep("review");
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setBusy(false);
        }
    };

    const addAndConnect = async () => {
        if (!zone) return;
        setBusy(true);
        setError(null);
        try {
            setAdded(await MailServiceAPI.addCloudflareDomain({ token_id: tokenId, name: zone.name, worker, inbound_url: inboundUrl }));
            setStep("done");
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setBusy(false);
        }
    };

    const shownZones = useMemo(() => {
        const q = filter.trim().toLowerCase();
        return (zones ?? []).filter((z) => !q || z.name.toLowerCase().includes(q));
    }, [zones, filter]);

    const titles: Record<Step, string> = {
        account: "Add a domain from Cloudflare",
        domain: "Pick a domain",
        review: zone ? `Connect ${zone.name}` : "Connect",
        done: zone ? `${zone.name} added` : "Domain added",
        manual: "Add a domain by hand",
    };
    const descriptions: Record<Step, string> = {
        account: "Choose the Cloudflare account the domain is in. MailService lists its domains and sets up mail for the one you pick.",
        domain: "Domains in this Cloudflare account. Pick one to see how its mail is set up today.",
        review: "Nothing changes in Cloudflare until you add it. Check the Email Worker that will receive its mail.",
        done: "",
        manual: "For a domain you'll connect yourself. You get a signing secret for its Email Worker.",
    };

    let footer: React.ReactNode = null;
    if (step === "account" && !addingToken) {
        footer = (
            <>
                <Button variant="ghost" onClick={close}>Cancel</Button>
                <Button onClick={() => loadZones(tokenId)} disabled={busy || !tokenId}>
                    {busy && <Loader2 className="animate-spin" />}
                    Continue
                </Button>
            </>
        );
    } else if (step === "review") {
        footer = (
            <>
                <Button variant="ghost" onClick={() => setStep("domain")} disabled={busy}>
                    <ArrowLeft />
                    Back
                </Button>
                <Button onClick={addAndConnect} disabled={busy || !worker || !httpsOrigin}>
                    {busy && <Loader2 className="animate-spin" />}
                    {busy ? "Adding and connecting…" : "Add and connect"}
                </Button>
            </>
        );
    } else if (step === "done") {
        footer = <Button onClick={close}>{added?.connect.ok ? "Done" : "Open its Setup guide"}</Button>;
    }

    return (
        <Dialog open={open} onClose={close} title={titles[step]} description={descriptions[step] || undefined} footer={footer} className="max-w-xl">
            <div className="space-y-4">
                {step === "account" && (
                    <AccountStep
                        tokens={tokens}
                        tokenId={tokenId}
                        onPick={setTokenId}
                        adding={addingToken}
                        onAdd={() => setAddingToken(true)}
                        onCancelAdd={() => setAddingToken(false)}
                        label={newLabel}
                        setLabel={setNewLabel}
                        token={newToken}
                        setToken={setNewToken}
                        onSubmit={saveTokenAndContinue}
                        busy={busy}
                        savingEnabled={savingEnabled}
                    />
                )}

                {step === "domain" && (
                    <div className="space-y-3">
                        <Input startIcon={Search} placeholder="Find a domain" value={filter} onChange={(e) => setFilter(e.target.value)} autoFocus />
                        <div className="max-h-72 divide-y overflow-y-auto rounded-lg border">
                            {shownZones.length === 0 && (
                                <p className="px-3 py-6 text-center text-[13px] text-muted-foreground">
                                    {zones?.length ? "No domain matches." : "This token can't see any domains. Check its zone resources in Cloudflare."}
                                </p>
                            )}
                            {shownZones.map((z) => (
                                <button
                                    key={z.id}
                                    type="button"
                                    disabled={z.added || busy}
                                    onClick={() => pickZone(z)}
                                    className="flex w-full items-center gap-3 px-3 py-2.5 text-left text-[13px] transition-colors hover:bg-accent/60 disabled:cursor-not-allowed disabled:opacity-60 disabled:hover:bg-transparent"
                                >
                                    <span className="min-w-0 flex-1">
                                        <span className="block truncate font-medium">{z.name}</span>
                                        {z.account_name && <span className="block truncate text-xs text-muted-foreground">{z.account_name}</span>}
                                    </span>
                                    {z.added ? (
                                        <Badge variant="outline">Already added</Badge>
                                    ) : z.status !== "active" ? (
                                        <Badge variant="warning">{z.status}</Badge>
                                    ) : busy && zone?.id === z.id ? (
                                        <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
                                    ) : null}
                                </button>
                            ))}
                        </div>
                        <div className="flex items-center justify-between">
                            <button type="button" onClick={() => setStep("account")} className="inline-flex items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
                                <ArrowLeft className="h-3.5 w-3.5" />
                                Another Cloudflare account
                            </button>
                            <button type="button" onClick={() => loadZones(tokenId)} disabled={busy} className="inline-flex items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
                                <RefreshCw className="h-3.5 w-3.5" />
                                Refresh
                            </button>
                        </div>
                    </div>
                )}

                {step === "review" && setup && (
                    <ReviewStep setup={setup} worker={worker} onWorker={setWorker} inboundUrl={inboundUrl} httpsOrigin={httpsOrigin} />
                )}

                {step === "done" && added && <DoneStep result={added.connect} />}

                {step === "manual" && (
                    <ManualForm
                        onAdded={(d) => {
                            reset();
                            onAdded(d);
                        }}
                        onCancel={close}
                        canUseCloudflare={savingEnabled}
                        onCloudflare={() => setStep("account")}
                    />
                )}

                {error && <FormMessage>{error}</FormMessage>}

                {step !== "manual" && step !== "done" && (
                    <button
                        type="button"
                        onClick={() => {
                            setError(null);
                            setStep("manual");
                        }}
                        className="text-[13px] text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
                    >
                        Add a domain by hand instead
                    </button>
                )}
            </div>
        </Dialog>
    );
}

function AccountStep(props: {
    tokens: SavedCloudflareToken[] | null;
    tokenId: string;
    onPick: (id: string) => void;
    adding: boolean;
    onAdd: () => void;
    onCancelAdd: () => void;
    label: string;
    setLabel: (v: string) => void;
    token: string;
    setToken: (v: string) => void;
    onSubmit: (e: React.FormEvent) => void;
    busy: boolean;
    savingEnabled: boolean;
}) {
    const { tokens } = props;
    if (tokens === null) {
        return (
            <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" />
                Loading your Cloudflare accounts…
            </p>
        );
    }

    if (props.adding) {
        return (
            <form id="cf-account" onSubmit={props.onSubmit} className="space-y-3">
                <p className="text-[13px] text-muted-foreground">
                    <a
                        href={tokenTemplateURL()}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-0.5 font-medium text-foreground underline underline-offset-4"
                    >
                        Create a token in Cloudflare
                        <ArrowUpRight className="h-3 w-3" />
                    </a>{" "}
                    with an account policy (Workers: Edit) and a zone policy (Zone: Read, Zone Settings: Edit, Email Routing
                    Rules: Edit) covering the domains you&apos;ll add. MailService saves it encrypted and never shows it again.
                </p>
                <Field label="Name" htmlFor="cf-account-label">
                    <Input id="cf-account-label" placeholder="Main Cloudflare account" value={props.label} onChange={(e) => props.setLabel(e.target.value)} maxLength={80} disabled={props.busy} />
                </Field>
                <Field label="Cloudflare API token" htmlFor="cf-account-token">
                    <Input id="cf-account-token" type="password" autoComplete="off" spellCheck={false} value={props.token} onChange={(e) => props.setToken(e.target.value)} disabled={props.busy} autoFocus />
                </Field>
                <div className="flex gap-2">
                    <Button type="submit" disabled={props.busy || !props.token.trim()}>
                        {props.busy && <Loader2 className="animate-spin" />}
                        Save and continue
                    </Button>
                    {tokens.length > 0 && (
                        <Button type="button" variant="ghost" onClick={props.onCancelAdd} disabled={props.busy}>
                            Use a saved account
                        </Button>
                    )}
                </div>
            </form>
        );
    }

    return (
        <div className="space-y-2">
            <div className="divide-y rounded-lg border" role="radiogroup" aria-label="Cloudflare account">
                {tokens.map((t) => (
                    <label key={t.id} className="flex cursor-pointer items-center gap-3 px-3 py-2.5 text-[13px] hover:bg-accent/60">
                        <input type="radio" name="cf-token" checked={props.tokenId === t.id} onChange={() => props.onPick(t.id)} />
                        <Cloud className="h-4 w-4 text-muted-foreground" />
                        <span className="min-w-0 flex-1 truncate font-medium">{t.label}</span>
                        <code className="font-mono text-xs text-muted-foreground">{t.hint}</code>
                    </label>
                ))}
            </div>
            {props.savingEnabled && (
                <button type="button" onClick={props.onAdd} className="text-[13px] font-medium text-foreground underline-offset-4 hover:underline">
                    + Connect another Cloudflare account
                </button>
            )}
        </div>
    );
}

function ReviewStep({
    setup,
    worker,
    onWorker,
    inboundUrl,
    httpsOrigin,
}: {
    setup: CloudflareEmailSetup;
    worker: string;
    onWorker: (name: string) => void;
    inboundUrl: string;
    httpsOrigin: boolean;
}) {
    return (
        <div className="space-y-4">
            <dl className="grid grid-cols-[9rem_1fr] gap-x-3 gap-y-1.5 rounded-lg border px-3 py-2.5 text-[13px]">
                <dt className="text-muted-foreground">Email Routing</dt>
                <dd>{setup.routing_enabled ? "On" : "Off: MailService turns it on (adds MX and SPF records)"}</dd>
                <dt className="text-muted-foreground">Catch-all today</dt>
                <dd>{setup.catch_all || "Off"}</dd>
                <dt className="text-muted-foreground">Address rules</dt>
                <dd>
                    {setup.rules === 0
                        ? "None"
                        : `${setup.rules} enabled, ${setup.rules_worker} sending to a Worker. All of them will send to the Worker below.`}
                </dd>
                {setup.zone_status !== "active" && (
                    <>
                        <dt className="text-muted-foreground">Domain status</dt>
                        <dd className="text-destructive">{setup.zone_status}: mail arrives once its nameservers point at Cloudflare</dd>
                    </>
                )}
            </dl>

            <div className="space-y-2">
                <p className="text-[13px] font-medium">Email Worker</p>
                <div className="divide-y rounded-lg border" role="radiogroup" aria-label="Email Worker">
                    {setup.workers.map((w) => (
                        <label key={w.name} className={cn("flex cursor-pointer gap-3 px-3 py-2.5 text-[13px] hover:bg-accent/60", worker === w.name && "bg-accent/40")}>
                            <input type="radio" name="cf-worker" className="mt-0.5" checked={worker === w.name} onChange={() => onWorker(w.name)} />
                            <span className="min-w-0 flex-1 space-y-0.5">
                                <span className="flex flex-wrap items-center gap-2">
                                    <code className="font-mono text-xs">{w.name}</code>
                                    {!w.exists ? (
                                        <Badge variant="outline">New</Badge>
                                    ) : w.mailservice ? (
                                        <Badge variant="success">MailService Worker</Badge>
                                    ) : (
                                        <Badge variant="warning">Other Worker</Badge>
                                    )}
                                </span>
                                <span className="block text-xs text-muted-foreground">
                                    {!w.exists
                                        ? "One Worker for all your domains, created now with this domain's signing secret."
                                        : w.mailservice
                                            ? "Reused: this domain's signing secret is added and its code updated. Other domains' secrets stay."
                                            : "Reused: its code is replaced with MailService's, so whatever it does today stops."}
                                    {w.routes.length > 0 && ` Receives mail for: ${w.routes.join(", ")}.`}
                                </span>
                            </span>
                        </label>
                    ))}
                </div>
            </div>

            {httpsOrigin ? (
                <p className="text-[13px] text-muted-foreground">
                    The Worker will post mail to <code className="font-mono text-foreground">{inboundUrl}</code>.
                </p>
            ) : (
                <FormMessage>
                    Cloudflare&apos;s Worker can only reach this server over HTTPS. Open this page at your mail host&apos;s public
                    https:// address to connect, or add the domain by hand.
                </FormMessage>
            )}
        </div>
    );
}

function DoneStep({ result }: { result: CloudflareConnectResult }) {
    return (
        <div className="space-y-2">
            <ul className="space-y-2">
                {result.steps.map((s) => (
                    <li key={s.id} className="flex gap-2.5 text-[13px]">
                        {s.ok ? (
                            <Check className="mt-0.5 h-4 w-4 shrink-0 text-foreground" aria-label="Done" />
                        ) : (
                            <X className="mt-0.5 h-4 w-4 shrink-0 text-destructive" aria-label="Failed" />
                        )}
                        <div>
                            <div className="font-medium text-foreground">{s.title}</div>
                            <div className={s.ok ? "text-muted-foreground" : "text-destructive"}>{s.detail}</div>
                        </div>
                    </li>
                ))}
            </ul>
            <FormMessage tone={result.ok ? "success" : "error"}>
                {result.ok
                    ? "Connected. Send a test email to any address on the domain."
                    : "The domain is added, but Cloudflare setup stopped at the failed step. Fix it, then use Connect automatically in its Setup guide."}
            </FormMessage>
        </div>
    );
}

// The by-hand form: a name, and optionally the secret of a Worker already
// deployed for it
function ManualForm({
    onAdded,
    onCancel,
    canUseCloudflare,
    onCloudflare,
}: {
    onAdded: (domain: Domain) => void;
    onCancel: () => void;
    canUseCloudflare: boolean;
    onCloudflare: () => void;
}) {
    const [name, setName] = useState("");
    const [secret, setSecret] = useState("");
    const [showSecret, setShowSecret] = useState(false);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        setSaving(true);
        setError(null);
        try {
            const domain = await MailServiceAPI.createDomain({ name: name.trim(), hmac_secret: secret || undefined });
            setName("");
            setSecret("");
            onAdded(domain);
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <form onSubmit={handleSubmit} className="space-y-4">
            <Field label="Domain" htmlFor="domain-name">
                <Input id="domain-name" placeholder="example.com" value={name} onChange={(e) => setName(e.target.value)} autoFocus autoComplete="off" />
            </Field>
            {showSecret ? (
                <Field
                    label="Signing secret"
                    htmlFor="domain-secret"
                    hint="Only if a Worker is already deployed with a secret you have a copy of. Cloudflare never shows a Worker's secrets, so if you don't have it, leave this empty and set the new secret in the Worker instead."
                >
                    <div className="flex gap-2">
                        <Input id="domain-secret" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="Leave empty to generate one" className="font-mono text-xs" />
                        <Button type="button" variant="outline" size="icon" onClick={() => setSecret(generateSecret())} title="Generate" aria-label="Generate secret">
                            <RefreshCw />
                        </Button>
                    </div>
                </Field>
            ) : (
                <button type="button" onClick={() => setShowSecret(true)} className="text-[13px] text-muted-foreground underline-offset-4 hover:text-foreground hover:underline">
                    Use an existing signing secret
                </button>
            )}
            {error && <FormMessage>{error}</FormMessage>}
            <div className="flex flex-wrap items-center justify-between gap-2">
                {canUseCloudflare ? (
                    <button type="button" onClick={onCloudflare} className="inline-flex items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
                        <ArrowLeft className="h-3.5 w-3.5" />
                        Add from Cloudflare instead
                    </button>
                ) : (
                    <span className="text-[13px] text-muted-foreground">
                        To pick domains from Cloudflare, set <code className="font-mono">cloudflare.token_key</code> in maild.yaml.
                    </span>
                )}
                <div className="flex gap-2">
                    <Button type="button" variant="ghost" onClick={onCancel}>Cancel</Button>
                    <Button type="submit" disabled={saving || !name.trim()}>
                        {saving && <Loader2 className="animate-spin" />}
                        Add domain
                    </Button>
                </div>
            </div>
        </form>
    );
}
