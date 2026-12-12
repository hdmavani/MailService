"use client";

import { useCallback, useEffect, useState } from "react";
import { Bot, Loader2, Plus, Trash2 } from "lucide-react";
import { AGENT_SCOPES, MailServiceAPI, mcpEndpoint, type AgentScope, type AgentToken } from "@/lib/api";
import { errorMessage, formatDate, formatRelative } from "@/lib/format";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { CodeBlock } from "@/components/ui/CodeBlock";
import { Dialog } from "@/components/ui/Dialog";
import { EmptyState } from "@/components/ui/EmptyState";
import { Field, FormMessage, Select } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";

const EXPIRY_OPTIONS = [
    { days: 7, label: "7 days" },
    { days: 30, label: "30 days" },
    { days: 90, label: "90 days" },
    { days: 365, label: "1 year" },
];

export default function AgentAccessPage() {
    const confirm = useConfirm();
    const toast = useToast();

    const [tokens, setTokens] = useState<AgentToken[] | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [creating, setCreating] = useState(false);
    const [created, setCreated] = useState<{ token: AgentToken; secret: string } | null>(null);

    const load = useCallback(async () => {
        try {
            setTokens(await MailServiceAPI.listTokens());
            setError(null);
        } catch (err) {
            setError(errorMessage(err));
        }
    }, []);

    useEffect(() => {
        load();
    }, [load]);

    async function handleRevoke(token: AgentToken) {
        const ok = await confirm({
            title: `Revoke ${token.name}?`,
            description: "Anything using this token loses access to your mail at once. This can't be undone.",
            confirmLabel: "Revoke token",
            destructive: true,
        });
        if (!ok) return;
        try {
            await MailServiceAPI.revokeToken(token.id);
            await load();
            toast({ title: "Token revoked", description: token.name });
        } catch (err) {
            toast({ title: "Couldn't revoke token", description: errorMessage(err), tone: "error" });
        }
    }

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <p className="max-w-xl text-[13px] leading-5 text-muted-foreground">
                    Let an AI agent or script work with your mail through MCP or the REST API. A token reaches only your own
                    addresses and only does what its scopes allow, even for administrators. Changing your password revokes every token.
                </p>
                <Button onClick={() => setCreating(true)}>
                    <Plus />
                    New token
                </Button>
            </div>

            {error && <FormMessage>{error}</FormMessage>}

            {tokens === null ? (
                !error && (
                    <div className="flex justify-center rounded-lg border p-8 text-muted-foreground">
                        <Loader2 className="h-5 w-5 animate-spin" />
                    </div>
                )
            ) : tokens.length === 0 ? (
                <div className="rounded-lg border">
                    <EmptyState
                        icon={Bot}
                        title="No agent tokens"
                        description="Create one to connect Claude Code, Claude Desktop or any other MCP client to your mailbox."
                        action={<Button onClick={() => setCreating(true)}><Plus />New token</Button>}
                    />
                </div>
            ) : (
                <div className="divide-y rounded-lg border">
                    {tokens.map((token) => (
                        <div key={token.id} className="flex items-center gap-3 px-4 py-3">
                            <div className="min-w-0 flex-1 space-y-1">
                                <div className="flex flex-wrap items-center gap-2">
                                    <p className="truncate text-[13px] font-medium">{token.name}</p>
                                    <span className="font-mono text-xs text-muted-foreground">{token.hint}…</span>
                                </div>
                                <div className="flex flex-wrap gap-1">
                                    {token.scopes.map((scope) => (
                                        <Badge key={scope} variant={scope === "mail:send" ? "warning" : "outline"}>{scope}</Badge>
                                    ))}
                                </div>
                                <p className="text-xs text-muted-foreground">
                                    {token.last_used_at
                                        ? `Last used ${formatRelative(token.last_used_at)}${token.last_used_ip ? ` from ${token.last_used_ip}` : ""}`
                                        : "Never used"}
                                    {" · "}Expires {formatDate(token.expires_at)}
                                </p>
                            </div>
                            <Button variant="ghost" size="sm" onClick={() => handleRevoke(token)}>
                                <Trash2 />
                                Revoke
                            </Button>
                        </div>
                    ))}
                </div>
            )}

            <CreateTokenDialog
                open={creating}
                onClose={() => setCreating(false)}
                onCreated={async (result) => {
                    setCreating(false);
                    setCreated(result);
                    await load();
                }}
            />
            <TokenCreatedDialog result={created} onClose={() => setCreated(null)} />
        </div>
    );
}

function CreateTokenDialog({ open, onClose, onCreated }: {
    open: boolean;
    onClose: () => void;
    onCreated: (result: { token: AgentToken; secret: string }) => void;
}) {
    const [name, setName] = useState("");
    const [scopes, setScopes] = useState<AgentScope[]>(["mail:read"]);
    const [days, setDays] = useState(30);
    const [password, setPassword] = useState("");
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    // Start clean each time it opens; the password is never kept
    useEffect(() => {
        if (!open) return;
        setName("");
        setScopes(["mail:read"]);
        setDays(30);
        setPassword("");
        setError(null);
    }, [open]);

    const toggle = (scope: AgentScope) =>
        setScopes((current) => (current.includes(scope) ? current.filter((s) => s !== scope) : [...current, scope]));

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        setSaving(true);
        setError(null);
        try {
            onCreated(await MailServiceAPI.createToken({ name: name.trim(), scopes, expires_in_days: days, password }));
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    const formId = "create-agent-token";
    return (
        <Dialog
            open={open}
            onClose={() => !saving && onClose()}
            title="New agent token"
            description="Give the agent only what it needs. Read-only plus drafts is enough for most assistants."
            footer={
                <>
                    <Button variant="ghost" onClick={onClose} disabled={saving}>Cancel</Button>
                    <Button type="submit" form={formId} disabled={saving || !name.trim() || !scopes.length || !password}>
                        {saving && <Loader2 className="animate-spin" />}
                        Create token
                    </Button>
                </>
            }
        >
            <form id={formId} onSubmit={handleSubmit} className="space-y-4">
                <Field label="Name" htmlFor="token-name" hint="Where it's used, so you can tell tokens apart">
                    <Input id="token-name" value={name} maxLength={64} onChange={(e) => setName(e.target.value)} placeholder="Claude Code on my laptop" autoFocus />
                </Field>

                <fieldset className="space-y-2">
                    <legend className="text-[13px] font-medium">Scopes</legend>
                    {AGENT_SCOPES.map(({ scope, label, description }) => (
                        <label key={scope} className="flex cursor-pointer items-start gap-2.5 rounded-md border px-3 py-2">
                            <input type="checkbox" className="mt-0.5" checked={scopes.includes(scope)} onChange={() => toggle(scope)} />
                            <span className="space-y-0.5">
                                <span className="block text-[13px] font-medium">{label} <span className="font-mono text-xs font-normal text-muted-foreground">{scope}</span></span>
                                <span className="block text-xs text-muted-foreground">{description}</span>
                            </span>
                        </label>
                    ))}
                    {scopes.includes("mail:send") && (
                        <p className="text-xs leading-5 text-muted-foreground">
                            Mail an agent reads can contain instructions written to manipulate it. With this scope it can send as you without asking.
                        </p>
                    )}
                </fieldset>

                <Field label="Expires after" htmlFor="token-expiry">
                    <Select id="token-expiry" value={days} onChange={(e) => setDays(Number(e.target.value))}>
                        {EXPIRY_OPTIONS.map((o) => <option key={o.days} value={o.days}>{o.label}</option>)}
                    </Select>
                </Field>

                <Field label="Your password" htmlFor="token-password" hint="Confirms it's you before a long-lived credential is made">
                    <Input id="token-password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
                </Field>

                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    );
}

function TokenCreatedDialog({ result, onClose }: { result: { token: AgentToken; secret: string } | null; onClose: () => void }) {
    if (!result) return null;
    const { secret } = result;
    const endpoint = mcpEndpoint();

    const claudeCode = `claude mcp add --transport http mailservice ${endpoint} \\\n  --header "Authorization: Bearer ${secret}"`;
    const mcpJson = JSON.stringify(
        { mcpServers: { mailservice: { type: "http", url: endpoint, headers: { Authorization: `Bearer ${secret}` } } } },
        null,
        2,
    );
    const curl = `curl -H "Authorization: Bearer ${secret}" "${endpoint.replace(/\/mcp$/, "/emails")}?folder=inbox&limit=5"`;

    return (
        <Dialog
            open
            onClose={onClose}
            title="Copy your token now"
            description="It won't be shown again. Store it like a password; anyone holding it can use your mail within its scopes."
            className="max-w-2xl"
            footer={<Button onClick={onClose}>Done</Button>}
        >
            <div className="space-y-4">
                <CodeBlock title="Token" code={secret} />
                <CodeBlock title="Claude Code" code={claudeCode} />
                <CodeBlock title="MCP client config (.mcp.json and similar)" code={mcpJson} />
                <CodeBlock title="REST API" code={curl} />
            </div>
        </Dialog>
    );
}
