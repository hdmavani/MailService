"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Loader2, PenLine, Plus } from "lucide-react";

import { MailServiceAPI, SIGNATURE_MAX_BYTES, type Signature } from "@/lib/api";
import { useAuth } from "@/lib/context/AuthContext";
import { errorMessage } from "@/lib/format";
import { editorHtml, sanitizeEmailFragment } from "@/lib/sanitize";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { useToast } from "@/components/ui/Toast";
import { FormatButtons } from "@/components/email/FormatButtons";

// One address's signature: a small editor and its own Save
function SignatureEditor({ address, signature, onSaved }: { address: string; signature?: Signature; onSaved: () => void }) {
    const editorRef = useRef<HTMLDivElement>(null);
    const toast = useToast();
    const [dirty, setDirty] = useState(false);
    const [saving, setSaving] = useState(false);

    // contentEditable is uncontrolled: fill it when the saved one changes
    useEffect(() => {
        if (editorRef.current) editorRef.current.innerHTML = sanitizeEmailFragment(signature?.html ?? "");
        setDirty(false);
    }, [signature?.html]);

    const save = async () => {
        if (!editorRef.current) return;
        const html = editorHtml(editorRef.current);
        if (new TextEncoder().encode(html).length > SIGNATURE_MAX_BYTES) {
            toast({ title: "That signature is too long", description: "Keep it to a few lines of text and links.", tone: "error" });
            return;
        }
        setSaving(true);
        try {
            const saved = await MailServiceAPI.setSignature(address, html);
            toast({ title: saved ? "Signature saved" : "Signature removed", description: address });
            setDirty(false);
            onSaved();
        } catch (err) {
            toast({ title: "Couldn't save the signature", description: errorMessage(err), tone: "error" });
        } finally {
            setSaving(false);
        }
    };

    return (
        <div className="rounded-lg border">
            <div className="flex items-center justify-between gap-3 border-b px-3 py-1.5">
                <span className="truncate text-[13px] font-medium">{address}</span>
                <FormatButtons editor={editorRef} />
            </div>
            {/* contain:paint keeps anything pasted from drawing outside the box */}
            <div
                ref={editorRef}
                contentEditable
                suppressContentEditableWarning
                role="textbox"
                aria-multiline="true"
                aria-label={`Signature for ${address}`}
                data-placeholder="No signature"
                onInput={() => setDirty(true)}
                className="min-h-[88px] px-3 py-2 text-sm leading-relaxed outline-none [contain:paint] empty:before:text-muted-foreground/70 empty:before:content-[attr(data-placeholder)]"
            />
            <div className="flex justify-end gap-2 border-t px-3 py-2">
                <Button size="sm" onClick={save} disabled={!dirty || saving}>
                    {saving && <Loader2 className="animate-spin" />}
                    Save
                </Button>
            </div>
        </div>
    );
}

export default function SignaturesSettingsPage() {
    const { me, isAdmin } = useAuth();
    const [signatures, setSignatures] = useState<Signature[] | null>(null);
    const [error, setError] = useState<string | null>(null);
    // Admins send as any address; they add the ones they want a signature for
    const [extra, setExtra] = useState<string[]>([]);
    const [newAddress, setNewAddress] = useState("");

    const load = useCallback(async () => {
        try {
            setSignatures(await MailServiceAPI.listSignatures());
            setError(null);
        } catch (err) {
            setError(errorMessage(err));
        }
    }, []);

    useEffect(() => {
        load();
    }, [load]);

    const byAddress = new Map((signatures ?? []).map((s) => [s.address, s]));
    const addresses = Array.from(
        new Set([...me.mailboxes.map((m) => m.address.toLowerCase()), ...(signatures ?? []).map((s) => s.address), ...extra])
    ).sort();

    const addAddress = (e: React.FormEvent) => {
        e.preventDefault();
        const a = newAddress.trim().toLowerCase();
        if (!/^[^\s@]+@[^\s@]+$/.test(a)) return;
        setExtra((list) => (list.includes(a) ? list : [...list, a]));
        setNewAddress("");
    };

    return (
        <div className="space-y-4">
            <p className="text-[13px] text-muted-foreground">
                Added when you write a new message or reply from that address. Only you see your signatures; you can still edit
                or delete one in each message.
            </p>

            {error && <FormMessage>{error}</FormMessage>}

            {signatures === null ? (
                !error && (
                    <div className="flex justify-center rounded-lg border p-8 text-muted-foreground">
                        <Loader2 className="h-4 w-4 animate-spin" />
                    </div>
                )
            ) : addresses.length === 0 && !isAdmin ? (
                <EmptyState icon={PenLine} title="No addresses yet" description="An administrator gives you the addresses you send from." />
            ) : (
                <div className="space-y-3">
                    {addresses.map((a) => (
                        <SignatureEditor key={a} address={a} signature={byAddress.get(a)} onSaved={load} />
                    ))}
                </div>
            )}

            {isAdmin && signatures !== null && (
                <form onSubmit={addAddress} className="flex max-w-md gap-2">
                    <Input
                        value={newAddress}
                        onChange={(e) => setNewAddress(e.target.value)}
                        placeholder="another address you send from"
                        aria-label="Address"
                    />
                    <Button type="submit" variant="outline" disabled={!newAddress.trim()}>
                        <Plus />
                        Add
                    </Button>
                </form>
            )}
        </div>
    );
}
