"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { BookmarkPlus, FileText, Settings2 } from "lucide-react";
import { MailServiceAPI, type Template } from "@/lib/api";
import { Button } from "@/components/ui/Button";
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu";
import { useToast } from "@/components/ui/Toast";
import { TemplateDialog, type TemplateDraft } from "@/components/templates/TemplateDialog";

interface TemplatesMenuProps {
    onInsert: (template: Template) => void;
    // The message being written, offered as the start of a new template
    message: () => { subject: string; body: string };
}

// "Re: " and "Fwd: " belong to one conversation, not to a reusable subject
const REPLY_PREFIX = /^\s*(?:(?:re|fwd?):\s*)+/i;

const byName = (a: Template, b: Template) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" });

// Compose toolbar menu: insert a saved template, or save the message as one
export function TemplatesMenu({ onInsert, message }: TemplatesMenuProps) {
    const router = useRouter();
    const toast = useToast();
    const [templates, setTemplates] = useState<Template[] | null>(null);
    const [draft, setDraft] = useState<TemplateDraft | null>(null);

    useEffect(() => {
        MailServiceAPI.listTemplates().then(setTemplates).catch(() => setTemplates([]));
    }, []);

    const saveMessage = () => {
        const { subject, body } = message();
        // Keep what was written, not the quoted thread under it. DOMParser
        // documents are inert, so nothing in the HTML runs or loads here.
        const doc = new DOMParser().parseFromString(body, "text/html");
        doc.querySelectorAll(".gmail_quote").forEach((quote) => quote.remove());
        const topic = subject.replace(REPLY_PREFIX, "").trim();
        setDraft({ name: topic, subject: topic, body: doc.body.innerHTML });
    };

    return (
        <>
            <Menu
                side="top"
                align="start"
                className="w-64"
                trigger={
                    <Button variant="ghost" size="icon-sm" title="Templates" aria-label="Templates">
                        <FileText />
                    </Button>
                }
            >
                {templates && templates.length > 0 ? (
                    <div className="max-h-64 overflow-y-auto">
                        {templates.map((template) => (
                            <MenuItem key={template.id} onSelect={() => onInsert(template)}>
                                <span className="min-w-0 truncate">{template.name}</span>
                            </MenuItem>
                        ))}
                    </div>
                ) : (
                    <p className="px-2 py-1.5 text-[13px] text-muted-foreground">
                        {templates ? "No templates yet" : "Loading…"}
                    </p>
                )}
                <MenuSeparator />
                <MenuItem icon={BookmarkPlus} onSelect={saveMessage}>Save as template</MenuItem>
                <MenuItem icon={Settings2} onSelect={() => router.push("/settings/templates")}>Manage templates</MenuItem>
            </Menu>
            <TemplateDialog
                template={draft}
                onClose={() => setDraft(null)}
                onSaved={(saved) => {
                    setDraft(null);
                    setTemplates((list) => [...(list ?? []), saved].sort(byName));
                    toast({ title: "Template saved", description: saved.name });
                }}
            />
        </>
    );
}
