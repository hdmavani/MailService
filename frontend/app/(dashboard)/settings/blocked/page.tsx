"use client";

import { useEffect, useState } from "react";
import { Ban, Globe, Loader2, Mail, X } from "lucide-react";
import { BlockedAPI, notifyMailChanged, notifyUnreadChanged, type BlockedSender } from "@/lib/api";
import { errorMessage, formatListDate } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { EmptyState } from "@/components/ui/EmptyState";
import { useToast } from "@/components/ui/Toast";

// Senders this account blocked. Their mail still arrives and is kept, filed
// under Spam; nothing is deleted or bounced.
export default function BlockedSendersPage() {
    const [list, setList] = useState<BlockedSender[] | null>(null);
    const [pattern, setPattern] = useState("");
    const [adding, setAdding] = useState(false);
    const [error, setError] = useState("");
    const toast = useToast();

    useEffect(() => {
        BlockedAPI.list()
            .then(setList)
            .catch((err) => {
                setList([]);
                setError(errorMessage(err));
            });
    }, []);

    const add = async (e: React.FormEvent) => {
        e.preventDefault();
        setAdding(true);
        setError("");
        try {
            const res = await BlockedAPI.add(pattern);
            setList((prev) => [res.block, ...(prev ?? []).filter((b) => b.id !== res.block.id)]);
            setPattern("");
            toast({
                title: `Blocked ${res.block.pattern.startsWith("@") ? "everyone at " + res.block.pattern.slice(1) : res.block.pattern}`,
                description: res.moved ? `${res.moved} message${res.moved === 1 ? "" : "s"} moved to Spam.` : undefined,
            });
            if (res.moved) {
                notifyMailChanged();
                notifyUnreadChanged();
            }
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setAdding(false);
        }
    };

    const remove = async (b: BlockedSender) => {
        setList((prev) => prev?.filter((x) => x.id !== b.id) ?? null);
        try {
            await BlockedAPI.remove(b.id);
            toast({ title: `Unblocked ${b.pattern.replace(/^@/, "")}`, description: "Mail already in Spam stays there." });
        } catch (err) {
            setList((prev) => (prev ? [b, ...prev] : [b]));
            toast({ title: "Couldn't unblock", description: errorMessage(err), tone: "error" });
        }
    };

    return (
        <div className="space-y-6">
            <form onSubmit={add} className="space-y-2">
                <div className="flex gap-2">
                    <Input
                        value={pattern}
                        onChange={(e) => setPattern(e.target.value)}
                        placeholder="news@shop.com, or shop.com to block the whole domain"
                        aria-label="Address or domain to block"
                        autoCapitalize="none"
                        autoCorrect="off"
                        spellCheck={false}
                        className="flex-1"
                    />
                    <Button type="submit" variant="destructive" disabled={!pattern.trim() || adding}>
                        {adding ? <Loader2 className="animate-spin" /> : <Ban />}
                        Block
                    </Button>
                </div>
                <p className="text-xs leading-5 text-muted-foreground">
                    Their mail still arrives and is kept, but goes to Spam instead of your inbox, including what you already
                    have from them. A domain covers its subdomains too.
                </p>
                {error && <FormMessage>{error}</FormMessage>}
            </form>

            {list === null ? (
                <div className="flex justify-center py-12 text-muted-foreground">
                    <Loader2 className="h-5 w-5 animate-spin" />
                </div>
            ) : list.length === 0 ? (
                <div className="rounded-xl border">
                    <EmptyState
                        icon={Ban}
                        title="No blocked senders"
                        description="Block a sender here, or from any message with the block button."
                    />
                </div>
            ) : (
                <ul className="divide-y overflow-hidden rounded-xl border bg-card">
                    {list.map((b) => {
                        const isDomain = b.pattern.startsWith("@");
                        const Icon = isDomain ? Globe : Mail;
                        return (
                            <li key={b.id} className="flex items-center gap-3 px-4 py-3 text-[13px]">
                                <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-destructive/10 text-destructive">
                                    <Icon className="h-4 w-4" />
                                </span>
                                <span className="min-w-0 flex-1">
                                    <span className="block truncate font-medium">
                                        {isDomain ? `Everyone at ${b.pattern.slice(1)}` : b.pattern}
                                    </span>
                                    <span className="block text-xs text-muted-foreground">
                                        Blocked {formatListDate(b.created_at)}
                                    </span>
                                </span>
                                <Button variant="ghost" size="sm" onClick={() => remove(b)} className="text-muted-foreground">
                                    <X />
                                    Unblock
                                </Button>
                            </li>
                        );
                    })}
                </ul>
            )}
        </div>
    );
}
