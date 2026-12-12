"use client";

import { useEffect, useState } from "react";
import { FileText, Loader2, Mail, ShieldBan, Type, X } from "lucide-react";
import { ServerBlocksAPI, type ServerBlock, type ServerBlockField } from "@/lib/api";
import { errorMessage, formatListDate } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { FormMessage, Select } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { EmptyState } from "@/components/ui/EmptyState";
import { useToast } from "@/components/ui/Toast";

const fields: { value: ServerBlockField; label: string; placeholder: string; icon: typeof Mail }[] = [
    { value: "from", label: "Sender", placeholder: "an address, a domain, or a name", icon: Mail },
    { value: "subject", label: "Subject", placeholder: "words in the subject", icon: Type },
    { value: "body", label: "Message text", placeholder: "words anywhere in the message", icon: FileText },
];

// The admins' block list for the whole server. Matching mail still arrives
// and is kept, filed under Spam for whoever reads it.
export default function ServerBlockListPage() {
    const [list, setList] = useState<ServerBlock[] | null>(null);
    const [field, setField] = useState<ServerBlockField>("from");
    const [value, setValue] = useState("");
    const [adding, setAdding] = useState(false);
    const [error, setError] = useState("");
    const toast = useToast();

    useEffect(() => {
        ServerBlocksAPI.list()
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
            const sb = await ServerBlocksAPI.add(field, value);
            setList((prev) => [sb, ...(prev ?? []).filter((b) => b.id !== sb.id)]);
            setValue("");
            toast({ title: "Added to the block list", description: "Matching mail that arrives from now on goes to Spam." });
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setAdding(false);
        }
    };

    const remove = async (b: ServerBlock) => {
        setList((prev) => prev?.filter((x) => x.id !== b.id) ?? null);
        try {
            await ServerBlocksAPI.remove(b.id);
            toast({ title: `Removed “${b.value}”`, description: "Mail already in Spam stays there." });
        } catch (err) {
            setList((prev) => (prev ? [b, ...prev] : [b]));
            toast({ title: "Couldn't remove it", description: errorMessage(err), tone: "error" });
        }
    };

    const current = fields.find((f) => f.value === field)!;

    return (
        <div className="space-y-6">
            <form onSubmit={add} className="space-y-2">
                <div className="flex flex-col gap-2 sm:flex-row">
                    <Select value={field} onChange={(e) => setField(e.target.value as ServerBlockField)} className="sm:w-40" aria-label="Where to look">
                        {fields.map((f) => <option key={f.value} value={f.value}>{f.label} contains</option>)}
                    </Select>
                    <Input
                        value={value}
                        onChange={(e) => setValue(e.target.value)}
                        placeholder={current.placeholder}
                        aria-label="Text to block"
                        autoCapitalize="none"
                        autoCorrect="off"
                        spellCheck={false}
                        maxLength={200}
                        className="flex-1"
                    />
                    <Button type="submit" variant="destructive" disabled={value.trim().length < 3 || adding}>
                        {adding ? <Loader2 className="animate-spin" /> : <ShieldBan />}
                        Block
                    </Button>
                </div>
                <p className="text-xs leading-5 text-muted-foreground">
                    For everyone on this server: mail that arrives from now on and contains the text (ignoring case) goes to
                    Spam, whatever the reader’s rules say. It is still kept, never bounced. Mail already received stays where
                    it is. Each person can also block senders for themselves under Blocked senders.
                </p>
                {error && <FormMessage>{error}</FormMessage>}
            </form>

            {list === null ? (
                <div className="flex justify-center py-12 text-muted-foreground">
                    <Loader2 className="h-5 w-5 animate-spin" />
                </div>
            ) : list.length === 0 ? (
                <div className="rounded-xl border">
                    <EmptyState icon={ShieldBan} title="Nothing blocked" description="Add a sender, subject or text that should always go to Spam." />
                </div>
            ) : (
                <ul className="divide-y overflow-hidden rounded-xl border bg-card">
                    {list.map((b) => {
                        const f = fields.find((x) => x.value === b.field) ?? fields[0];
                        return (
                            <li key={b.id} className="flex items-center gap-3 px-4 py-3 text-[13px]">
                                <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-destructive/10 text-destructive">
                                    <f.icon className="h-4 w-4" />
                                </span>
                                <span className="min-w-0 flex-1">
                                    <span className="block truncate font-medium">“{b.value}”</span>
                                    <span className="block text-xs text-muted-foreground">
                                        {f.label} contains · added {formatListDate(b.created_at)}
                                    </span>
                                </span>
                                <Button variant="ghost" size="sm" onClick={() => remove(b)} className="text-muted-foreground">
                                    <X />
                                    Remove
                                </Button>
                            </li>
                        );
                    })}
                </ul>
            )}
        </div>
    );
}
