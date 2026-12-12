"use client";

import { useCallback, useEffect, useState } from "react";
import { FileText, Loader2, MoreHorizontal, Pencil, Plus, Trash2 } from "lucide-react";
import { MailServiceAPI, type Template } from "@/lib/api";
import { errorMessage, formatRelative } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { FormMessage } from "@/components/ui/Field";
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";
import { TemplateDialog, type TemplateDraft } from "@/components/templates/TemplateDialog";

// One line of a template's text, with a space where lines and blocks break.
// DOMParser documents are inert: nothing in the HTML runs or loads.
function preview(html: string): string {
    const body = new DOMParser().parseFromString(html, "text/html").body;
    body.querySelectorAll("br, div, p, li, tr, blockquote, h1, h2, h3, h4, h5, h6").forEach((el) => el.after(" "));
    return (body.textContent ?? "").replace(/\s+/g, " ").trim();
}

export default function TemplatesSettingsPage() {
    const confirm = useConfirm();
    const toast = useToast();

    const [templates, setTemplates] = useState<Template[] | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [editing, setEditing] = useState<TemplateDraft | null>(null);

    const load = useCallback(async () => {
        try {
            setTemplates(await MailServiceAPI.listTemplates());
            setError(null);
        } catch (err) {
            setError(errorMessage(err));
        }
    }, []);

    useEffect(() => {
        load();
    }, [load]);

    async function handleDelete(template: Template) {
        const ok = await confirm({
            title: `Delete ${template.name}?`,
            description: "Messages you've already written from it aren't affected.",
            confirmLabel: "Delete template",
            destructive: true,
        });
        if (!ok) return;

        try {
            await MailServiceAPI.deleteTemplate(template.id);
            await load();
            toast({ title: "Template deleted" });
        } catch (err) {
            toast({ title: "Couldn't delete template", description: errorMessage(err), tone: "error" });
        }
    }

    const newTemplate = () => setEditing({});

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="text-[13px] text-muted-foreground">
                    Messages you write often. Insert one from the Templates menu in compose.
                </p>
                <Button onClick={newTemplate}>
                    <Plus />
                    New template
                </Button>
            </div>

            {error && <FormMessage>{error}</FormMessage>}

            {templates === null ? (
                !error && (
                    <div className="flex justify-center rounded-lg border p-8 text-muted-foreground">
                        <Loader2 className="h-5 w-5 animate-spin" />
                    </div>
                )
            ) : templates.length === 0 ? (
                <div className="rounded-lg border">
                    <EmptyState
                        icon={FileText}
                        title="No templates yet"
                        description="Save replies and announcements you send often, then insert them in two clicks."
                        action={<Button onClick={newTemplate}><Plus />New template</Button>}
                    />
                </div>
            ) : (
                <div className="divide-y rounded-lg border">
                    {templates.map((template) => (
                        <div key={template.id} className="flex items-center gap-3 px-4 py-3">
                            <button type="button" onClick={() => setEditing(template)} className="min-w-0 flex-1 space-y-0.5 text-left">
                                <p className="truncate text-[13px] font-medium">{template.name}</p>
                                {template.subject && <p className="truncate text-[13px] text-foreground/80">{template.subject}</p>}
                                <p className="truncate text-[13px] text-muted-foreground">{preview(template.body) || "No message text"}</p>
                            </button>
                            <span className="hidden shrink-0 text-xs text-muted-foreground sm:block">
                                Edited {formatRelative(template.updated_at)}
                            </span>
                            <Menu
                                trigger={
                                    <Button variant="ghost" size="icon-sm" aria-label={`More actions for ${template.name}`}>
                                        <MoreHorizontal />
                                    </Button>
                                }
                            >
                                <MenuItem icon={Pencil} onSelect={() => setEditing(template)}>Edit</MenuItem>
                                <MenuSeparator />
                                <MenuItem icon={Trash2} destructive onSelect={() => handleDelete(template)}>Delete template</MenuItem>
                            </Menu>
                        </div>
                    ))}
                </div>
            )}

            <TemplateDialog
                template={editing}
                onClose={() => setEditing(null)}
                onSaved={async (saved) => {
                    setEditing(null);
                    await load();
                    toast({ title: editing?.id ? "Template saved" : "Template created", description: saved.name });
                }}
            />
        </div>
    );
}
