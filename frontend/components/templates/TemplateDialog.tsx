"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Loader2 } from "lucide-react";
import { MailServiceAPI, type Template, type TemplateInput } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { editorHtml, sanitizeEmailFragment } from "@/lib/sanitize";
import { Button } from "@/components/ui/Button";
import { Dialog } from "@/components/ui/Dialog";
import { Field, FormMessage, Label } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { FormatButtons } from "@/components/email/FormatButtons";

// What the dialog edits: a saved template (with an id) or the start of a new one
export type TemplateDraft = Partial<TemplateInput> & { id?: string };

interface TemplateDialogProps {
    // null keeps the dialog closed. Pass state, not a fresh object each
    // render: a new value refills the form and would wipe what was typed.
    template: TemplateDraft | null;
    onClose: () => void;
    onSaved: (template: Template) => void;
}

export function TemplateDialog({ template, onClose, onSaved }: TemplateDialogProps) {
    const editorRef = useRef<HTMLDivElement>(null);
    const [name, setName] = useState("");
    const [subject, setSubject] = useState("");
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    // Fill the form each time the dialog opens. The body is uncontrolled,
    // like compose's, so its HTML is set once here.
    useEffect(() => {
        if (!template) return;
        setName(template.name ?? "");
        setSubject(template.subject ?? "");
        setError(null);
        if (editorRef.current) {
            editorRef.current.innerHTML = sanitizeEmailFragment(template.body ?? "", { remoteImages: true }) || "<div><br></div>";
        }
    }, [template]);

    const close = () => {
        if (!saving) onClose();
    };

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        // The dialog also opens from inside compose's form, and React bubbles
        // submit through portals: it must not reach compose and send the message
        e.stopPropagation();
        if (!template) return;

        const editor = editorRef.current;
        const empty = !editor || (!editor.textContent?.trim() && !editor.querySelector("img"));
        const input: TemplateInput = {
            name: name.trim(),
            subject: subject.trim(),
            body: empty ? "" : editorHtml(editor),
        };

        setSaving(true);
        setError(null);
        try {
            onSaved(template.id
                ? await MailServiceAPI.updateTemplate(template.id, input)
                : await MailServiceAPI.createTemplate(input));
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    if (!template) return null;

    // Rendered into <body> so it can open over the compose window, whose
    // transform and overflow would otherwise trap and clip it
    return createPortal(
        <Dialog
            open
            onClose={close}
            title={template.id ? "Edit template" : "New template"}
            description="Insert it from the Templates menu while writing a message."
            className="max-w-2xl"
            footer={
                <>
                    <Button variant="ghost" onClick={close}>Cancel</Button>
                    <Button type="submit" form="template-form" disabled={saving || !name.trim()}>
                        {saving && <Loader2 className="animate-spin" />}
                        Save template
                    </Button>
                </>
            }
        >
            <form id="template-form" onSubmit={handleSubmit} className="space-y-4">
                <div className="grid gap-4 sm:grid-cols-2">
                    <Field label="Name" htmlFor="template-name">
                        <Input
                            id="template-name"
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                            placeholder="Welcome reply"
                            maxLength={100}
                            autoFocus
                            autoComplete="off"
                        />
                    </Field>
                    <Field label="Subject" htmlFor="template-subject">
                        <Input
                            id="template-subject"
                            value={subject}
                            onChange={(e) => setSubject(e.target.value)}
                            placeholder="Used when the message has none"
                            autoComplete="off"
                        />
                    </Field>
                </div>
                <div className="space-y-1.5">
                    <Label onClick={() => editorRef.current?.focus()}>Message</Label>
                    <div className="overflow-hidden rounded-md border border-input bg-background shadow-sm transition-colors focus-within:border-ring/40 focus-within:ring-2 focus-within:ring-ring/10">
                        <div className="border-b px-1 py-0.5">
                            <FormatButtons editor={editorRef} />
                        </div>
                        {/* contain:paint keeps anything pasted from drawing outside the box */}
                        <div
                            ref={editorRef}
                            contentEditable
                            suppressContentEditableWarning
                            role="textbox"
                            aria-multiline="true"
                            aria-label="Template message"
                            className="max-h-[45vh] min-h-[200px] overflow-y-auto px-3 py-2 text-sm leading-relaxed outline-none [contain:paint]"
                        />
                    </div>
                </div>
                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>,
        document.body
    );
}
