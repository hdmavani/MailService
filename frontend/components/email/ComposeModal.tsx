"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { Check, ChevronDown, ChevronUp, Loader2, Maximize2, Minus, Paperclip, Send, Trash2, X } from "lucide-react";

import { useAuth } from "@/lib/context/AuthContext";
import { useDomain } from "@/lib/context/DomainContext";
import { MailServiceAPI, canSend, notifyMailChanged, type Signature, type Template } from "@/lib/api";
import { errorMessage, formatBytes, formatDateTime } from "@/lib/format";
import { undoSendSeconds } from "@/lib/undoSend";
import { editorHtml, sanitizeEmailFragment } from "@/lib/sanitize";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/Button";
import { useToast } from "@/components/ui/Toast";
import { FormatButtons } from "@/components/email/FormatButtons";
import { TemplatesMenu } from "@/components/templates/TemplatesMenu";
import { RecipientInput } from "@/components/contacts/RecipientInput";
import { ScheduleMenu } from "@/components/email/ScheduleSend";

export interface ReplyContext {
    messageId: string;
    references: string[];
    sender: string;      // becomes To
    myIdentity: string;  // the address the original was sent to; becomes From
    subject: string;
    body: string;
    originalHtml?: string;
    date: string;
}

export interface DraftContext {
    id: string;          // the saved draft, moved to Trash once sent
    to: string;
    cc?: string;
    bcc?: string;
    subject: string;
    body: string;        // HTML body of the draft
    fromAddress: string; // e.g. "support@example.com"
    inReplyTo?: string;  // set when the draft answers a message
    references?: string[];
    attachments?: File[]; // a message brought back by Undo keeps its files
}

interface ComposeModalProps {
    isOpen: boolean;
    onClose: () => void;
    replyContext?: ReplyContext;
    draftContext?: DraftContext;
    // A new message to this recipient (a contact picked in Settings)
    startTo?: string;
    // Opens a message brought back by Undo send as a draft
    onReopenDraft?: (draft: DraftContext) => void;
}

const escapeHtml = (s: string) =>
    s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

// Gmail-style quote block so replies thread visually in most clients
function quoteFor(ctx: ReplyContext): string {
    const dateStr = new Date(ctx.date).toLocaleString();
    const original = ctx.originalHtml
        ? sanitizeEmailFragment(ctx.originalHtml)
        : escapeHtml(ctx.body).replace(/\n/g, "<br>");
    return `<div><br></div><br><div class="gmail_quote"><div dir="ltr" class="gmail_attr">On ${escapeHtml(dateStr)}, ${escapeHtml(ctx.sender)} wrote:<br></div>` +
        `<blockquote class="gmail_quote" style="margin:0px 0px 0px 0.8ex;border-left:1px solid rgb(204,204,204);padding-left:1ex">${original}</blockquote></div>`;
}

// Turn a server error into something worth showing: gateway error pages become
// a timeout notice, and the generic prefix is dropped so the SMTP reason shows
function readableError(err: unknown): string {
    const message = errorMessage(err);
    if (/<!DOCTYPE|<html/i.test(message)) {
        return "The server didn't respond in time. Check the domain's SMTP settings and try again.";
    }
    return message.replace(/^Failed to send email:\s*/i, "");
}

// The block a signature goes in, so changing From can swap it
const SIGNATURE_CLASS = "mv-signature";

function signatureBlock(sig: Signature): HTMLElement {
    const block = document.createElement("div");
    block.className = SIGNATURE_CLASS;
    // A blank line, then "-- " on its own line: the usual signature separator
    block.innerHTML = `<br>-- <br>${sanitizeEmailFragment(sig.html)}`;
    return block;
}

// Puts the signature for the From address in the body: in place of the one
// there, else above a reply's quote, else at the end. null removes it.
function applySignature(editor: HTMLElement, sig: Signature | null) {
    const current = editor.querySelector(`.${SIGNATURE_CLASS}`);
    if (!sig) {
        current?.remove();
        return;
    }
    const block = signatureBlock(sig);
    if (current) {
        current.replaceWith(block);
        return;
    }
    const quote = editor.querySelector(":scope > .gmail_quote");
    if (quote) {
        // Above the blank line the quote starts with, so one stays between them
        const gap = quote.previousElementSibling;
        (gap?.tagName === "BR" ? gap : quote).before(block);
    } else {
        editor.appendChild(block);
    }
}

const recipientCount = (field: string) => field.split(",").filter((part) => part.trim()).length;

const fieldClass = "w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground/70";
// The From control: a bordered field so it reads as something to pick
const fromBox =
    "relative flex min-w-0 max-w-full items-center rounded-md border bg-foreground/[0.03] text-sm transition-colors focus-within:border-brand/60 hover:bg-foreground/[0.05]";
const chipButton = "rounded px-1.5 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-foreground/[0.06] hover:text-foreground";

export function ComposeModal({ isOpen, onClose, replyContext, draftContext, startTo, onReopenDraft }: ComposeModalProps) {
    const { me, isAdmin } = useAuth();
    const { currentDomain, domains, refreshDomains } = useDomain();
    const toast = useToast();
    const editorRef = useRef<HTMLDivElement>(null);
    const caretRef = useRef<Range | null>(null); // last caret position in the body

    const [to, setTo] = useState("");
    const [cc, setCc] = useState("");
    const [bcc, setBcc] = useState("");
    const [showCc, setShowCc] = useState(false);
    const [showBcc, setShowBcc] = useState(false);
    // Admins pick From freely; existing inboxes are offered as suggestions
    const [knownInboxes, setKnownInboxes] = useState<string[]>([]);
    const [subject, setSubject] = useState("");
    const [attachments, setAttachments] = useState<File[]>([]);
    const [fromMailbox, setFromMailbox] = useState("");
    const [fromDomainId, setFromDomainId] = useState("");
    const [inReplyTo, setInReplyTo] = useState("");
    const [showAdvanced, setShowAdvanced] = useState(false);
    const [minimized, setMinimized] = useState(false);
    const [expanded, setExpanded] = useState(false);
    const [isSending, setIsSending] = useState(false);
    const [isSavingDraft, setIsSavingDraft] = useState(false);
    const [draftSaved, setDraftSaved] = useState(false);
    const [error, setError] = useState<string | null>(null);
    // Your signatures by address; null until loaded
    const [signatures, setSignatures] = useState<Map<string, Signature> | null>(null);
    const signedAs = useRef<string | null>(null); // the address whose signature is in the body

    // Every hosted domain can mail colleagues on this server; only domains
    // with an SMTP relay can also reach outside addresses. Sending ones first.
    const sendingDomains = [...domains.filter(canSend), ...domains.filter((d) => !canSend(d))];

    // Users send only as their own addresses; admins type any name on any domain
    const myAddresses = me.mailboxes.map((m) => m.address);
    const typedAddress = `${fromMailbox.trim()}@${domains.find((d) => d.id === fromDomainId)?.name ?? ""}`.toLowerCase();
    const myAddress = myAddresses.includes(typedAddress) ? typedAddress : myAddresses[0] ?? "";
    const canCompose = isAdmin ? sendingDomains.length > 0 : myAddresses.length > 0;

    // The domain the message will go out from, to tell people when it can only
    // reach colleagues
    const fromDomain = isAdmin
        ? domains.find((d) => d.id === fromDomainId) ?? sendingDomains[0]
        : domains.find((d) => d.name.toLowerCase() === myAddress.split("@")[1]);
    const internalOnly = !!fromDomain && !canSend(fromDomain);

    const pickMyAddress = (address: string) => {
        const [local, domainName] = address.split("@");
        setFromMailbox(local ?? "");
        setFromDomainId(domains.find((d) => d.name.toLowerCase() === domainName)?.id ?? "");
    };

    // Initialize fields each time the window opens
    useEffect(() => {
        if (!isOpen) return;

        refreshDomains(); // pick up sending settings changed since the page loaded
        setError(null);
        setMinimized(false);
        setAttachments(draftContext?.attachments ?? []);
        setShowAdvanced(false);
        setDraftSaved(false);
        // A saved draft already has its signature, as its writer left it
        setSignatures(null);
        signedAs.current = null;
        if (!draftContext) {
            MailServiceAPI.listSignatures()
                .then((list) => setSignatures(new Map(list.map((sig) => [sig.address.toLowerCase(), sig]))))
                .catch(() => {}); // Without them the message is simply unsigned
        }
        if (isAdmin) {
            MailServiceAPI.listInboxes()
                .then((list) => setKnownInboxes(list.map((b) => b.address.toLowerCase())))
                .catch(() => {}); // Suggestions only; typing any name still works
        }

        const domainFor = (address: string) => {
            const name = address.split("@")[1]?.toLowerCase();
            return domains.find((d) => d.name.toLowerCase() === name);
        };

        let html = "<div><br></div>";
        if (draftContext) {
            setFromMailbox(draftContext.fromAddress.split("@")[0] ?? "");
            setFromDomainId(domainFor(draftContext.fromAddress)?.id ?? sendingDomains[0]?.id ?? "");
            setTo(draftContext.to);
            setCc(draftContext.cc ?? "");
            setBcc(draftContext.bcc ?? "");
            setShowCc(!!draftContext.cc);
            setShowBcc(!!draftContext.bcc);
            setSubject(draftContext.subject);
            setInReplyTo(draftContext.inReplyTo ?? "");
            html = sanitizeEmailFragment(draftContext.body) || html;
        } else if (replyContext) {
            setFromMailbox(replyContext.myIdentity.split("@")[0] ?? "");
            setFromDomainId(domainFor(replyContext.myIdentity)?.id ?? sendingDomains[0]?.id ?? "");
            setTo(replyContext.sender);
            setCc("");
            setBcc("");
            setShowCc(false);
            setShowBcc(false);
            setSubject(/^re:/i.test(replyContext.subject) ? replyContext.subject : `Re: ${replyContext.subject}`);
            setInReplyTo(replyContext.messageId);
            html = quoteFor(replyContext);
        } else {
            // Prefer the domain currently being viewed, if it can send
            const preferred = currentDomain ?? sendingDomains[0];
            setFromMailbox("");
            setFromDomainId(preferred?.id ?? "");
            setTo(startTo ?? "");
            setCc("");
            setBcc("");
            setShowCc(false);
            setShowBcc(false);
            setSubject("");
            setInReplyTo("");
        }

        // contentEditable is uncontrolled: set its HTML once per opening.
        // Domains are read but not tracked, so a refresh can't wipe a draft.
        if (editorRef.current) editorRef.current.innerHTML = html;
        caretRef.current = null;
    }, [isOpen, replyContext, draftContext, startTo]);

    // The signature follows the From address: added once signatures load,
    // swapped (or removed) when From changes to another address
    const signatureAddress = isAdmin
        ? fromMailbox.trim()
            ? typedAddress
            : ""
        : myAddress.toLowerCase();
    useEffect(() => {
        if (!isOpen || !signatures || !editorRef.current) return;
        if (signedAs.current === signatureAddress) return;
        signedAs.current = signatureAddress;
        applySignature(editorRef.current, signatures.get(signatureAddress) ?? null);
    }, [isOpen, signatures, signatureAddress]);

    // Remember where the caret was in the body. Opening a toolbar menu moves
    // focus away, and an inserted template should land where it was.
    useEffect(() => {
        if (!isOpen) return;
        const onSelectionChange = () => {
            const selection = window.getSelection();
            if (selection?.rangeCount && editorRef.current?.contains(selection.anchorNode)) {
                caretRef.current = selection.getRangeAt(0).cloneRange();
            }
        };
        document.addEventListener("selectionchange", onSelectionChange);
        return () => document.removeEventListener("selectionchange", onSelectionChange);
    }, [isOpen]);

    // Put the caret at the top (above any quote) when replying
    useEffect(() => {
        if (isOpen && replyContext && editorRef.current) {
            editorRef.current.focus();
            const range = document.createRange();
            range.setStart(editorRef.current, 0);
            range.collapse(true);
            const selection = window.getSelection();
            selection?.removeAllRanges();
            selection?.addRange(range);
        }
    }, [isOpen, replyContext]);

    const messageHtml = () => (editorRef.current ? editorHtml(editorRef.current) : "");

    // Put a template's body at the caret (the top if there wasn't one, the
    // whole body if it's empty) and use its subject if there's none yet
    const insertTemplate = (template: Template) => {
        const editor = editorRef.current;
        if (!editor) return;
        editor.focus();

        let range = caretRef.current;
        if (!range || !editor.contains(range.startContainer)) {
            range = document.createRange();
            range.setStart(editor, 0);
            range.collapse(true);
        }
        if (!editor.textContent?.trim() && !editor.querySelector("img")) range.selectNodeContents(editor);
        const selection = window.getSelection();
        selection?.removeAllRanges();
        selection?.addRange(range);

        // insertHTML keeps the browser's undo history, unlike setting innerHTML
        document.execCommand("insertHTML", false, sanitizeEmailFragment(template.body, { remoteImages: true }));
        if (!subject.trim() && template.subject) setSubject(template.subject);
    };

    const handleAttachmentChange = (e: React.ChangeEvent<HTMLInputElement>) => {
        const files = e.target.files;
        if (files?.length) setAttachments((prev) => [...prev, ...Array.from(files)]);
        e.target.value = "";
    };

    // The From address, or null with an error shown when it can't be built.
    // An unset domain means the select is showing its first option.
    const senderAddress = (): string | null => {
        if (!isAdmin) {
            if (!myAddress) {
                setError("You have no address that can send yet.");
                return null;
            }
            return myAddress;
        }
        const domain = domains.find((d) => d.id === fromDomainId) ?? sendingDomains[0];
        if (!domain) {
            setError("Choose a sending domain.");
            return null;
        }
        if (!fromMailbox.trim()) {
            setError("Enter the name to send from, the part before @.");
            return null;
        }
        return `${fromMailbox.trim()}@${domain.name}`;
    };

    // The envelope fields shared by sending and saving a draft. Each recipient
    // field holds one or more addresses separated by commas.
    const envelope = (from: string) => {
        const formData = new FormData();
        formData.append("from", from);
        formData.append("to", to.trim());
        if (cc.trim()) formData.append("cc", cc.trim());
        if (bcc.trim()) formData.append("bcc", bcc.trim());
        return formData;
    };

    // The thread a reply continues: the original's references and its own
    // Message-ID, or those a saved reply draft already carries
    const threadReferences = (): string[] => {
        if (replyContext) return [...replyContext.references, replyContext.messageId].filter(Boolean);
        return draftContext?.references ?? [];
    };

    // Sends now (after the undo window, if this browser keeps one), or at
    // sendAt. Either way maild holds it until then and Undo can stop it.
    const send = async (sendAt?: Date) => {
        setError(null);
        const from = senderAddress();
        if (!from) return;

        const body = messageHtml();
        const formData = envelope(from);
        formData.append("subject", subject);
        formData.append("body", body);
        if (inReplyTo) formData.append("in_reply_to", inReplyTo);
        const refs = threadReferences();
        if (refs.length) formData.append("references", JSON.stringify(refs));
        attachments.forEach((file) => formData.append("attachments", file));
        const delay = sendAt ? 0 : undoSendSeconds();
        if (sendAt) formData.append("send_at", sendAt.toISOString());
        else if (delay > 0) formData.append("delay", String(delay));

        // What Undo puts back in compose
        const reopen: Omit<DraftContext, "id"> = {
            to, cc, bcc, subject, body, fromAddress: from,
            inReplyTo: inReplyTo || undefined,
            references: refs,
            attachments: [...attachments],
        };

        setIsSending(true);
        try {
            const result = await MailServiceAPI.sendEmail(formData);
            // A sent draft is done with; keep it recoverable in Trash
            if (draftContext) await MailServiceAPI.deleteEmail(draftContext.id).catch(() => undefined);
            const others = recipientCount(cc) + recipientCount(bcc) + recipientCount(to) - 1;
            const who = `To ${to.split(",")[0].trim()}${others > 0 ? ` and ${others} more` : ""}`;

            const undo = async () => {
                try {
                    const draft = await MailServiceAPI.cancelSend(result.id);
                    notifyMailChanged();
                    onReopenDraft?.({ ...reopen, id: draft.id });
                } catch (err) {
                    toast({ title: "Couldn't undo", description: errorMessage(err), tone: "error" });
                }
            };

            if (result.status === "scheduled" && sendAt) {
                toast({
                    title: "Message scheduled",
                    description: `${who}, ${formatDateTime(result.send_at ?? sendAt.toISOString())}`,
                    action: { label: "Undo", onClick: undo },
                    duration: 8000,
                });
            } else if (result.status === "scheduled") {
                toast({ title: "Sending…", description: who, action: { label: "Undo", onClick: undo }, duration: delay * 1000 });
            } else {
                toast({ title: "Message sent", description: who });
            }
            notifyMailChanged();
            onClose();
        } catch (err) {
            setError(readableError(err));
        } finally {
            setIsSending(false);
        }
    };

    const handleSaveDraft = async () => {
        setError(null);
        const from = senderAddress();
        if (!from) return;

        const formData = envelope(from);
        formData.append("subject", subject);
        formData.append("body", messageHtml());
        if (inReplyTo) formData.append("in_reply_to", inReplyTo);
        const refs = threadReferences();
        if (refs.length) formData.append("references", JSON.stringify(refs));

        setIsSavingDraft(true);
        try {
            await MailServiceAPI.saveDraft(formData);
            setDraftSaved(true);
            setTimeout(() => setDraftSaved(false), 3000);
            notifyMailChanged();
        } catch (err) {
            setError(readableError(err));
        } finally {
            setIsSavingDraft(false);
        }
    };

    if (!isOpen) return null;

    return (
        <div
            className={cn(
                "fixed z-50 flex flex-col overflow-hidden border bg-popover text-popover-foreground shadow-2xl shadow-black/40 animate-slide-up",
                minimized
                    ? "bottom-4 right-4 h-10 w-72 rounded-lg"
                    : expanded
                        ? "inset-4 rounded-xl md:inset-x-[10vw] md:inset-y-8"
                        : "inset-0 md:inset-auto md:bottom-4 md:right-4 md:h-[min(620px,calc(100vh-2rem))] md:w-[560px] md:rounded-xl"
            )}
        >
            {/* Title bar */}
            <div className={cn("flex h-10 shrink-0 items-center justify-between pl-4 pr-1.5", !minimized && "border-b")}>
                <button type="button" onClick={() => setMinimized((m) => !m)} className="min-w-0 truncate text-[13px] font-medium">
                    {/* Minimized, the subject says which message this is */}
                    {minimized && subject ? subject : draftContext ? "Edit draft" : replyContext ? "Reply" : "New message"}
                </button>
                <div className="flex items-center">
                    <Button variant="ghost" size="icon-sm" onClick={() => setMinimized((m) => !m)} aria-label={minimized ? "Restore" : "Minimize"}>
                        <Minus />
                    </Button>
                    {!minimized && (
                        <Button variant="ghost" size="icon-sm" className="hidden md:inline-flex" onClick={() => setExpanded((x) => !x)} aria-label="Expand">
                            <Maximize2 />
                        </Button>
                    )}
                    <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label="Close">
                        <X />
                    </Button>
                </div>
            </div>

            {/* Hidden rather than unmounted while minimized, so the draft survives */}
            <form onSubmit={(e) => { e.preventDefault(); send(); }} className={cn("flex min-h-0 flex-1 flex-col", minimized && "hidden")}>
                {/* Envelope */}
                <div className="divide-y border-b px-4">
                    <div className="flex items-center gap-3 py-2">
                        <span className="w-14 shrink-0 text-[13px] text-muted-foreground">From</span>
                        {!isAdmin && myAddresses.length > 0 ? (
                            <div className={fromBox}>
                                <select
                                    className="min-w-0 flex-1 cursor-pointer appearance-none bg-transparent py-1 pl-2.5 pr-7 outline-none"
                                    value={myAddress}
                                    onChange={(e) => pickMyAddress(e.target.value)}
                                    aria-label="Send from"
                                    disabled={myAddresses.length === 1}
                                >
                                    {myAddresses.map((a) => (
                                        <option key={a} value={a}>{a}</option>
                                    ))}
                                </select>
                                {myAddresses.length > 1 && <ChevronDown className="pointer-events-none absolute right-2 h-3.5 w-3.5 text-muted-foreground" />}
                            </div>
                        ) : !isAdmin ? (
                            <p className="text-[13px] text-muted-foreground">
                                You don&apos;t have an address yet. Ask an administrator to add one.
                            </p>
                        ) : sendingDomains.length > 0 ? (
                            // One field that reads as an address: the name grows with what's typed
                            <div className={fromBox}>
                                <input
                                    className="bg-transparent py-1 pl-2.5 pr-1 outline-none placeholder:text-muted-foreground/60 [&::-webkit-calendar-picker-indicator]:hidden"
                                    // Width includes the padding, so add it to the text's width
                                    style={{ width: `calc(${Math.max(fromMailbox.length, 4) + 0.5}ch + 0.875rem)` }}
                                    value={fromMailbox}
                                    onChange={(e) => setFromMailbox(e.target.value.replace(/\s|@/g, ""))}
                                    placeholder="name"
                                    aria-label="Sender name"
                                    list="compose-from-inboxes"
                                    autoCapitalize="none"
                                    autoCorrect="off"
                                    spellCheck={false}
                                    required
                                />
                                <datalist id="compose-from-inboxes">
                                    {knownInboxes
                                        .filter((a) => a.endsWith("@" + (fromDomain?.name ?? "").toLowerCase()))
                                        .map((a) => (
                                            <option key={a} value={a.slice(0, a.lastIndexOf("@"))} />
                                        ))}
                                </datalist>
                                <span className="text-muted-foreground">@</span>
                                <select
                                    className="min-w-0 cursor-pointer appearance-none bg-transparent py-1 pl-0.5 pr-7 outline-none"
                                    value={fromDomainId}
                                    onChange={(e) => setFromDomainId(e.target.value)}
                                    aria-label="Sending domain"
                                >
                                    {sendingDomains.map((d) => (
                                        <option key={d.id} value={d.id}>{d.name}{canSend(d) ? "" : " (internal only)"}</option>
                                    ))}
                                </select>
                                <ChevronDown className="pointer-events-none absolute right-2 h-3.5 w-3.5 text-muted-foreground" />
                            </div>
                        ) : (
                            <p className="text-[13px] text-muted-foreground">
                                No domains yet.{" "}
                                <Link href="/settings/domains" onClick={onClose} className="font-medium text-foreground underline underline-offset-4">
                                    Add one
                                </Link>
                            </p>
                        )}
                    </div>
                    {internalOnly && (
                        <p className="py-2 pl-[68px] text-xs text-muted-foreground">
                            {fromDomain.name} has no SMTP relay, so this can only go to addresses on this server.
                        </p>
                    )}
                    <div className="flex items-center gap-3 py-2">
                        <label htmlFor="compose-to" className="w-14 shrink-0 text-[13px] text-muted-foreground">To</label>
                        <RecipientInput
                            id="compose-to"
                            className={fieldClass}
                            value={to}
                            onChange={setTo}
                            // Already addressed (a reply, or a contact picked to write to): start further down
                            autoFocus={!replyContext && !startTo}
                            required
                        />
                        <div className="flex shrink-0 items-center gap-0.5">
                            {!showCc && (
                                <button type="button" onClick={() => setShowCc(true)} className={chipButton}>
                                    Cc
                                </button>
                            )}
                            {!showBcc && (
                                <button type="button" onClick={() => setShowBcc(true)} className={chipButton}>
                                    Bcc
                                </button>
                            )}
                        </div>
                    </div>
                    {showCc && (
                            <div className="flex items-center gap-3 py-2">
                                <label htmlFor="compose-cc" className="w-14 shrink-0 text-[13px] text-muted-foreground">Cc</label>
                                <RecipientInput id="compose-cc" className={fieldClass} value={cc} onChange={setCc} autoFocus />
                            </div>
                    )}
                    {showBcc && (
                            <div className="flex items-center gap-3 py-2">
                                <label htmlFor="compose-bcc" className="w-14 shrink-0 text-[13px] text-muted-foreground">Bcc</label>
                                <RecipientInput id="compose-bcc" className={fieldClass} value={bcc} onChange={setBcc} autoFocus />
                            </div>
                    )}
                    <div className="flex items-center gap-3 py-2">
                        <label htmlFor="compose-subject" className="w-14 shrink-0 text-[13px] text-muted-foreground">Subject</label>
                        <input
                            id="compose-subject"
                            className={cn(fieldClass, "font-medium")}
                            value={subject}
                            onChange={(e) => setSubject(e.target.value)}
                            autoFocus={!!startTo && !replyContext && !draftContext}
                        />
                        <button
                            type="button"
                            onClick={() => setShowAdvanced((s) => !s)}
                            className={cn(chipButton, "flex items-center gap-0.5")}
                        >
                            Advanced {showAdvanced ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
                        </button>
                    </div>
                    {showAdvanced && (
                        <div className="flex items-center gap-3 py-2">
                            <label htmlFor="compose-irt" className="w-14 shrink-0 text-xs text-muted-foreground">Reply to ID</label>
                            <input
                                id="compose-irt"
                                className={cn(fieldClass, "font-mono text-xs")}
                                placeholder="<message-id@example.com> (optional, for threading)"
                                value={inReplyTo}
                                onChange={(e) => setInReplyTo(e.target.value)}
                            />
                        </div>
                    )}
                </div>

                {/* Body. contain:paint keeps anything pasted or quoted from drawing outside it */}
                <div className="min-h-0 flex-1 cursor-text overflow-y-auto [contain:paint]" onClick={() => editorRef.current?.focus()}>
                    <div
                        ref={editorRef}
                        contentEditable
                        suppressContentEditableWarning
                        aria-label="Message body"
                        className="min-h-full px-4 py-3 text-sm leading-relaxed outline-none [&_blockquote]:text-muted-foreground"
                    />
                </div>

                {attachments.length > 0 && (
                    <div className="flex max-h-24 flex-wrap gap-1.5 overflow-y-auto border-t px-4 py-2">
                        {attachments.map((file, i) => (
                            <span key={i} className="flex items-center gap-1.5 rounded-md border bg-muted/50 py-1 pl-2 pr-1 text-xs">
                                <span className="max-w-[160px] truncate font-medium">{file.name}</span>
                                <span className="text-muted-foreground">{formatBytes(file.size)}</span>
                                <button
                                    type="button"
                                    onClick={() => setAttachments((prev) => prev.filter((_, j) => j !== i))}
                                    className="rounded p-0.5 text-muted-foreground hover:text-foreground"
                                    aria-label={`Remove ${file.name}`}
                                >
                                    <X className="h-3 w-3" />
                                </button>
                            </span>
                        ))}
                    </div>
                )}

                {error && (
                    <p role="alert" className="whitespace-pre-wrap break-words border-t bg-destructive/5 px-4 py-2 text-[13px] text-destructive">{error}</p>
                )}

                {/* Toolbar */}
                <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-t px-2.5">
                    <div className="flex items-center gap-2">
                        <div className="flex">
                            <Button type="submit" disabled={isSending || !canCompose} className="rounded-r-none bg-brand px-4 text-white hover:bg-brand/90">
                                {isSending ? <Loader2 className="animate-spin" /> : <Send />}
                                {isSending ? "Sending" : "Send"}
                            </Button>
                            <ScheduleMenu
                                onPick={(at) => send(at)}
                                disabled={isSending || !canCompose}
                                className="rounded-l-none border-l border-white/25"
                            />
                        </div>
                        <span className="h-5 w-px bg-border" aria-hidden />
                        <div className="flex items-center">
                            {/* A phone's toolbar has no room for formatting next to Save draft */}
                            <div className="hidden sm:block">
                                <FormatButtons editor={editorRef} />
                            </div>
                            <TemplatesMenu
                                onInsert={insertTemplate}
                                message={() => ({ subject, body: messageHtml() })}
                            />
                            <label
                                className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                                title="Attach files"
                            >
                                <input type="file" multiple className="hidden" onChange={handleAttachmentChange} />
                                <Paperclip className="h-4 w-4" />
                            </label>
                        </div>
                    </div>
                    <div className="flex items-center gap-1">
                        <Button
                            variant="ghost"
                            size="sm"
                            onClick={handleSaveDraft}
                            disabled={isSavingDraft || !canCompose}
                            className="text-muted-foreground"
                        >
                            {isSavingDraft ? <Loader2 className="animate-spin" /> : draftSaved && <Check />}
                            {draftSaved ? "Saved" : "Save draft"}
                        </Button>
                        <Button
                            variant="ghost"
                            size="icon-sm"
                            onClick={onClose}
                            title="Discard"
                            aria-label="Discard"
                            className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        >
                            <Trash2 />
                        </Button>
                    </div>
                </div>
            </form>
        </div>
    );
}
