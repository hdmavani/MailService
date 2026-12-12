"use client";

import { useEffect, useState } from "react";
import { ArrowUpRight, Check, KeyRound, Loader2, X, Zap } from "lucide-react";
import {
    MailServiceAPI,
    type CloudflareConnectInput,
    type CloudflareConnectResult,
    type Domain,
    type SavedCloudflareToken,
} from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { APP_NAME } from "@/lib/brand";
import { Button } from "@/components/ui/Button";
import { Field, FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";

const TOKEN_PAGE = "https://dash.cloudflare.com/profile/api-tokens";

// What the token needs: as Cloudflare's token summary names each permission
// ("Workers: Edit"), which policy it belongs in, and the short key a template
// link uses to tick it
const PERMISSIONS = [
    { scope: "zone", name: "Zone", level: "Read", key: "zone", type: "read" },
    { scope: "zone", name: "Zone Settings", level: "Edit", key: "zone_settings", type: "edit" },
    { scope: "zone", name: "Email Routing Rules", level: "Edit", key: "email_routing_rules", type: "edit" },
    // Cloudflare renamed "Workers Scripts" to "Workers"; the template key is unchanged
    { scope: "account", name: "Workers", level: "Edit", key: "workers_scripts", type: "edit" },
] as const;

// tokenTemplateURL opens Cloudflare's Create Token form with the name and
// permissions filled in, so the admin only reviews it, narrows the zones and
// creates it. Cloudflare drops a key it doesn't recognise without saying so,
// which is why the panel still lists the permissions to check. One token can
// serve every domain, so it's simply named after the product.
export function tokenTemplateURL(): string {
    const keys = PERMISSIONS.map(({ key, type }) => ({ key, type }));
    // encodeURIComponent rather than URLSearchParams, which writes spaces as "+"
    const query = [
        ["permissionGroupKeys", JSON.stringify(keys)],
        ["accountId", "*"],
        ["zoneId", "all"],
        ["name", APP_NAME],
    ]
        .map(([k, v]) => `${k}=${encodeURIComponent(v)}`)
        .join("&");
    return `${TOKEN_PAGE}?${query}`;
}

// One permission policy the token needs, as Cloudflare's token summary shows it
function PolicyCard({
    title,
    resource,
    permissions,
}: {
    title: string;
    resource: string;
    permissions: readonly { name: string; level: string }[];
}) {
    return (
        <div className="rounded-md border px-3 py-2">
            <div className="text-xs">
                <span className="font-medium text-foreground">{title}</span> · {resource}
            </div>
            <ul className="mt-1 space-y-0.5 font-mono text-xs text-foreground">
                {permissions.map((p) => (
                    <li key={p.name}>
                        {p.name}: {p.level}
                    </li>
                ))}
            </ul>
        </div>
    );
}

// Sets up a domain's whole inbound path in Cloudflare. With a saved token
// whose account holds the domain it's one click; otherwise the admin pastes a
// token, used once or saved (encrypted) for the next domain.
export function CloudflareConnect({ domain, inboundUrl, embedded = false }: {
    domain: Domain;
    inboundUrl: string;
    // Inside the setup wizard, which gives the step its own heading and frame
    embedded?: boolean;
}) {
    const [token, setToken] = useState("");
    const [save, setSave] = useState(true);
    const [label, setLabel] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [result, setResult] = useState<CloudflareConnectResult | null>(null);

    // Saved tokens: can they be saved at all, how many, and which one fits
    const [savingEnabled, setSavingEnabled] = useState(false);
    const [savedCount, setSavedCount] = useState(0);
    const [match, setMatch] = useState<SavedCloudflareToken | null>(null);
    const [looking, setLooking] = useState(true);
    const [pasteInstead, setPasteInstead] = useState(false);

    const httpsOrigin = inboundUrl.startsWith("https://");

    useEffect(() => {
        let live = true;
        setLooking(true);
        setMatch(null);
        setResult(null);
        setPasteInstead(false);
        (async () => {
            try {
                const list = await MailServiceAPI.listCloudflareTokens();
                if (!live) return;
                setSavingEnabled(list.enabled);
                setSavedCount(list.tokens.length);
                if (list.tokens.length > 0) {
                    const found = await MailServiceAPI.matchCloudflareToken(domain.id);
                    if (live) setMatch(found.token);
                }
            } catch {
                // Saved tokens are a convenience; pasting one still works
            } finally {
                if (live) setLooking(false);
            }
        })();
        return () => {
            live = false;
        };
    }, [domain.id]);

    const useSaved = match !== null && !pasteInstead;

    const run = async (input: CloudflareConnectInput) => {
        setBusy(true);
        setError("");
        setResult(null);
        try {
            const res = await MailServiceAPI.connectCloudflare(domain.id, input);
            setResult(res);
            if (res.saved) {
                setSavedCount((n) => n + 1);
                setMatch(res.saved);
                setPasteInstead(false);
            }
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            // A pasted token is for this run (or saved by maild); don't keep it in the page
            setToken("");
            setBusy(false);
        }
    };

    const connectPasted = (e: React.FormEvent) => {
        e.preventDefault();
        const canSave = savingEnabled && save;
        run({
            api_token: token.trim(),
            inbound_url: inboundUrl,
            ...(canSave ? { save: true, label: label.trim() || `Cloudflare (${domain.name})` } : {}),
        });
    };

    return (
        <section className={embedded ? "space-y-4" : "space-y-4 rounded-lg border p-5"}>
            {!embedded && (
                <div className="space-y-1.5">
                    <h3 className="flex items-center gap-2 text-sm font-medium">
                        <Zap className="h-4 w-4" />
                        Connect automatically
                    </h3>
                    <p className="text-[13px] leading-relaxed text-muted-foreground">
                        MailService sets up Cloudflare for <code className="font-mono text-foreground">{domain.name}</code> with an
                        API token: it deploys the Email Worker with this domain&apos;s secret, turns on Email Routing, and points
                        the catch-all and every existing address rule at the Worker. Run it again any time, for example after
                        rotating the domain&apos;s secret.
                    </p>
                </div>
            )}

            {!httpsOrigin ? (
                <FormMessage>
                    Cloudflare&apos;s Worker can only reach this server over HTTPS. Open this page at your mail host&apos;s
                    public https:// address to connect automatically, or set it up by hand instead.
                </FormMessage>
            ) : looking ? (
                <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
                    <Loader2 className="h-4 w-4 animate-spin" />
                    Looking for a saved Cloudflare token that can see {domain.name}…
                </p>
            ) : useSaved && match ? (
                <div className="space-y-3">
                    <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
                        <KeyRound className="h-4 w-4" />
                        <span>
                            Your saved token <span className="font-medium text-foreground">{match.label}</span>{" "}
                            <code className="font-mono">{match.hint}</code> can see {domain.name}.
                        </span>
                    </p>
                    {error && <FormMessage>{error}</FormMessage>}
                    <div className="flex flex-wrap items-center gap-2">
                        <Button
                            type="button"
                            disabled={busy}
                            onClick={() => run({ token_id: match.id, inbound_url: inboundUrl })}
                        >
                            {busy ? <Loader2 className="animate-spin" /> : <Zap />}
                            {busy ? "Connecting…" : "Connect with saved token"}
                        </Button>
                        <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => setPasteInstead(true)}>
                            Use a different token
                        </Button>
                    </div>
                    <p className="text-[13px] text-muted-foreground">
                        The Worker will post mail to <code className="font-mono text-foreground">{inboundUrl}</code>.
                    </p>
                </div>
            ) : (
                <>
                    {savedCount > 0 && !match && (
                        <p className="text-[13px] text-muted-foreground">
                            None of your {savedCount} saved {savedCount === 1 ? "token" : "tokens"} can see{" "}
                            <code className="font-mono text-foreground">{domain.name}</code>: it&apos;s in another Cloudflare
                            account, or outside those tokens&apos; zones. Create a token for it below.
                        </p>
                    )}
                    {match && (
                        <Button type="button" variant="ghost" size="sm" onClick={() => setPasteInstead(false)}>
                            Use saved token {match.label} instead
                        </Button>
                    )}
                    <TokenSteps domain={domain} />
                    <form onSubmit={connectPasted} className="space-y-3">
                        <Field label="Cloudflare API token" htmlFor="cf-token">
                            <Input
                                id="cf-token"
                                type="password"
                                autoComplete="off"
                                spellCheck={false}
                                value={token}
                                onChange={(e) => setToken(e.target.value)}
                                disabled={busy}
                            />
                        </Field>
                        {savingEnabled ? (
                            <div className="space-y-2">
                                <label className="flex items-start gap-2 text-[13px]">
                                    <input
                                        type="checkbox"
                                        className="mt-0.5"
                                        checked={save}
                                        onChange={(e) => setSave(e.target.checked)}
                                        disabled={busy}
                                    />
                                    <span>
                                        Save this token, encrypted, for other domains in the same Cloudflare account
                                        <span className="block text-muted-foreground">
                                            Anyone who takes over this server could use it until you delete it, here and in
                                            Cloudflare. Keep its zones and permissions narrow and give it an expiry.
                                        </span>
                                    </span>
                                </label>
                                {save && (
                                    <Field label="Name" htmlFor="cf-label">
                                        <Input
                                            id="cf-label"
                                            placeholder={`Cloudflare (${domain.name})`}
                                            value={label}
                                            onChange={(e) => setLabel(e.target.value)}
                                            disabled={busy}
                                            maxLength={80}
                                        />
                                    </Field>
                                )}
                            </div>
                        ) : (
                            <p className="text-[13px] text-muted-foreground">
                                The token is used for this run and not saved. To save tokens for other domains, set{" "}
                                <code className="font-mono text-foreground">cloudflare.token_key</code> in maild.yaml.
                            </p>
                        )}
                        <p className="text-[13px] text-muted-foreground">
                            The Worker will post mail to <code className="font-mono text-foreground">{inboundUrl}</code>. Open
                            this page at your mail host&apos;s public address so this is right.
                        </p>
                        {error && <FormMessage>{error}</FormMessage>}
                        <Button type="submit" disabled={busy || token.trim() === ""}>
                            {busy ? <Loader2 className="animate-spin" /> : <Zap />}
                            {busy ? "Connecting…" : "Connect to Cloudflare"}
                        </Button>
                    </form>
                </>
            )}

            {result && (
                <div className="space-y-2">
                    <ul className="space-y-2">
                        {result.steps.map((s) => (
                            <li key={s.id} className="flex gap-2.5 text-[13px]">
                                {s.ok ? (
                                    <Check className="mt-0.5 h-4 w-4 shrink-0 text-success" aria-label="Done" />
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
                            ? `Done. Next, send a test email to test@${domain.name}.`
                            : "Stopped at the failed step. Fix it and connect again; finished steps are skipped or safely repeated."}
                    </FormMessage>
                    {result.saved && (
                        <FormMessage tone="success">
                            Saved as {result.saved.label} ({result.saved.hint}). Manage saved tokens under Settings › Domains.
                        </FormMessage>
                    )}
                    {result.save_error && <FormMessage>Not saved: {result.save_error}</FormMessage>}
                </div>
            )}
        </section>
    );
}

// How to create a token, with the pre-filled link and the policies to check
function TokenSteps({ domain }: { domain: Domain }) {
    return (
        <div className="space-y-2 text-[13px] text-muted-foreground">
            <ol className="list-decimal space-y-1.5 pl-5 leading-relaxed">
                <li>
                    <a
                        href={tokenTemplateURL()}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-0.5 font-medium text-foreground underline underline-offset-4"
                    >
                        Create the token in Cloudflare
                        <ArrowUpRight className="h-3 w-3" />
                    </a>
                    . The form opens with its name and permissions already filled in.
                </li>
                <li>
                    Check the form has these two permission policies, and add anything missing:
                    <div className="mt-1.5 grid gap-2 sm:grid-cols-2">
                        <PolicyCard
                            title="Account policy"
                            resource="your account"
                            permissions={PERMISSIONS.filter((p) => p.scope === "account")}
                        />
                        <PolicyCard
                            title="Zone policy"
                            resource={domain.name}
                            permissions={PERMISSIONS.filter((p) => p.scope === "zone")}
                        />
                    </div>
                    <p className="mt-1.5">
                        The zone permissions only work in a policy whose resources include{" "}
                        <code className="font-mono text-foreground">{domain.name}</code>. Account permissions with similar
                        names, such as Email Routing Addresses or Email Routing Account Rules, don&apos;t cover them. To reuse
                        the token for other domains, include those zones too; otherwise pick only{" "}
                        <code className="font-mono text-foreground">{domain.name}</code>. Set an expiry.
                    </p>
                </li>
                <li>
                    Choose <span className="font-medium text-foreground">Continue to summary</span>, then{" "}
                    <span className="font-medium text-foreground">Create Token</span>, copy it and paste it below.
                </li>
            </ol>
        </div>
    );
}
