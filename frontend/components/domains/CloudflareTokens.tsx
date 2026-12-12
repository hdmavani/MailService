"use client";

import { useEffect, useState } from "react";
import { KeyRound, Loader2, Plus, Trash2 } from "lucide-react";
import { MailServiceAPI, type SavedCloudflareToken } from "@/lib/api";
import { errorMessage, formatDate } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { Field, FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";

// Cloudflare API tokens saved for setting up domains. maild keeps them
// encrypted and never sends them back; this lists, adds and deletes them.
export function CloudflareTokens() {
    const confirm = useConfirm();
    const toast = useToast();
    const [enabled, setEnabled] = useState<boolean | null>(null);
    const [tokens, setTokens] = useState<SavedCloudflareToken[]>([]);
    const [adding, setAdding] = useState(false);
    const [label, setLabel] = useState("");
    const [token, setToken] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    const load = async () => {
        try {
            const list = await MailServiceAPI.listCloudflareTokens();
            setEnabled(list.enabled);
            setTokens(list.tokens);
        } catch (err) {
            setError(errorMessage(err));
        }
    };

    useEffect(() => {
        load();
    }, []);

    const add = async (e: React.FormEvent) => {
        e.preventDefault();
        setBusy(true);
        setError("");
        try {
            const saved = await MailServiceAPI.saveCloudflareToken({ label: label.trim(), api_token: token.trim() });
            setAdding(false);
            setLabel("");
            toast({ title: `Saved ${saved.label}` });
            await load();
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setToken("");
            setBusy(false);
        }
    };

    const remove = async (t: SavedCloudflareToken) => {
        const ok = await confirm({
            title: `Delete ${t.label}?`,
            description:
                "MailService forgets this token. It still works in Cloudflare until you delete it there too (My Profile › API Tokens, or Manage Account › API Tokens).",
            confirmLabel: "Delete",
            destructive: true,
        });
        if (!ok) return;
        try {
            await MailServiceAPI.deleteCloudflareToken(t.id);
            toast({ title: `${t.label} deleted` });
            await load();
        } catch (err) {
            toast({ title: "Couldn't delete the token", description: errorMessage(err), tone: "error" });
        }
    };

    if (enabled === null && !error) return null;

    return (
        <section className="space-y-3 pt-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="space-y-0.5">
                    <h3 className="flex items-center gap-2 text-sm font-medium">
                        <KeyRound className="h-4 w-4" />
                        Saved Cloudflare tokens
                    </h3>
                    <p className="text-[13px] text-muted-foreground">
                        Used to connect new domains in one click. Stored encrypted; the token itself is never shown again.
                    </p>
                </div>
                {enabled && !adding && (
                    <Button variant="outline" size="sm" onClick={() => setAdding(true)}>
                        <Plus />
                        Add token
                    </Button>
                )}
            </div>

            {enabled === false && (
                <FormMessage>
                    Saving tokens is off. Set <code className="font-mono">cloudflare.token_key</code> in maild.yaml (
                    <code className="font-mono">openssl rand -hex 32</code>) and restart maild. Until then, Connect
                    automatically uses a pasted token once.
                </FormMessage>
            )}

            {adding && (
                <form onSubmit={add} className="space-y-3 rounded-lg border p-4">
                    <Field label="Name" htmlFor="cft-label">
                        <Input id="cft-label" value={label} onChange={(e) => setLabel(e.target.value)} placeholder="Main Cloudflare account" maxLength={80} disabled={busy} />
                    </Field>
                    <Field label="Cloudflare API token" htmlFor="cft-token">
                        <Input id="cft-token" type="password" autoComplete="off" spellCheck={false} value={token} onChange={(e) => setToken(e.target.value)} disabled={busy} />
                    </Field>
                    <p className="text-[13px] text-muted-foreground">
                        It needs Workers: Edit on the account, and Zone: Read, Zone Settings: Edit and Email Routing Rules: Edit
                        on the zones it should set up. MailService checks it with Cloudflare before saving.
                    </p>
                    {error && <FormMessage>{error}</FormMessage>}
                    <div className="flex gap-2">
                        <Button type="submit" size="sm" disabled={busy || token.trim() === ""}>
                            {busy && <Loader2 className="animate-spin" />}
                            Save token
                        </Button>
                        <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => { setAdding(false); setToken(""); setError(""); }}>
                            Cancel
                        </Button>
                    </div>
                </form>
            )}

            {tokens.length > 0 && (
                <div className="divide-y rounded-lg border">
                    {tokens.map((t) => (
                        <div key={t.id} className="flex items-center gap-3 px-4 py-3">
                            <div className="min-w-0 flex-1">
                                <div className="truncate text-[13px] font-medium">
                                    {t.label} <code className="font-mono text-xs text-muted-foreground">{t.hint}</code>
                                </div>
                                <p className="text-xs text-muted-foreground">
                                    Saved {formatDate(t.created_at)}
                                    {t.last_used_at ? ` · last used ${formatDate(t.last_used_at)}` : " · not used yet"}
                                </p>
                            </div>
                            <Button variant="ghost" size="icon-sm" aria-label={`Delete ${t.label}`} onClick={() => remove(t)}>
                                <Trash2 />
                            </Button>
                        </div>
                    ))}
                </div>
            )}
            {!adding && error && <FormMessage>{error}</FormMessage>}
        </section>
    );
}
