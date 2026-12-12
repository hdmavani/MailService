"use client";

import { useState } from "react";
import Link from "next/link";
import { MoreHorizontal, Pencil, Plus, Tags, Trash2 } from "lucide-react";
import { type Tag } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { useTags } from "@/lib/context/TagsContext";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";
import { TagDialog } from "@/components/tags/TagDialog";
import { TagDot } from "@/components/tags/TagChip";

// The account's tags: make, rename, recolor and delete them. Putting a tag
// on a message happens in the message itself.
export default function TagsSettingsPage() {
    const { tags, remove } = useTags();
    const confirm = useConfirm();
    const toast = useToast();
    // The tag being edited, or "new"
    const [editing, setEditing] = useState<Tag | "new" | null>(null);

    async function handleDelete(tag: Tag) {
        const ok = await confirm({
            title: `Delete the tag ${tag.name}?`,
            description: "It comes off every message that has it. The messages themselves stay where they are.",
            confirmLabel: "Delete tag",
            destructive: true,
        });
        if (!ok) return;

        try {
            await remove(tag.id);
            toast({ title: "Tag deleted", description: tag.name });
        } catch (err) {
            toast({ title: "Couldn't delete tag", description: errorMessage(err), tone: "error" });
        }
    }

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="max-w-xl text-[13px] text-muted-foreground">
                    Open a message and choose Tag to put one on it. Each tag is listed in the sidebar and opens every
                    message that has it, whichever folder the message is in.
                </p>
                <Button onClick={() => setEditing("new")}>
                    <Plus />
                    New tag
                </Button>
            </div>

            {tags.length === 0 ? (
                <div className="rounded-lg border">
                    <EmptyState
                        icon={Tags}
                        title="No tags yet"
                        description="Make a tag for the mail you keep coming back to: invoices, travel, a project."
                        action={<Button onClick={() => setEditing("new")}><Plus />New tag</Button>}
                    />
                </div>
            ) : (
                <div className="divide-y rounded-lg border">
                    {tags.map((tag) => (
                        <div key={tag.id} className="flex items-center gap-3 px-4 py-2.5">
                            <TagDot color={tag.color} className="h-2.5 w-2.5" />
                            <button
                                type="button"
                                onClick={() => setEditing(tag)}
                                className="min-w-0 flex-1 truncate text-left text-[13px] font-medium"
                            >
                                {tag.name}
                            </button>
                            <Link
                                href={`/tagged?tag=${tag.id}`}
                                className="shrink-0 text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
                            >
                                View messages
                            </Link>
                            <Menu
                                trigger={
                                    <Button variant="ghost" size="icon-sm" aria-label={`More actions for ${tag.name}`}>
                                        <MoreHorizontal />
                                    </Button>
                                }
                            >
                                <MenuItem icon={Pencil} onSelect={() => setEditing(tag)}>Rename or recolor</MenuItem>
                                <MenuSeparator />
                                <MenuItem icon={Trash2} destructive onSelect={() => handleDelete(tag)}>Delete tag</MenuItem>
                            </Menu>
                        </div>
                    ))}
                </div>
            )}

            {editing && (
                <TagDialog
                    tag={editing === "new" ? null : editing}
                    onClose={() => setEditing(null)}
                    onSaved={(saved) =>
                        toast({ title: editing === "new" ? "Tag created" : "Tag saved", description: saved.name })
                    }
                />
            )}
        </div>
    );
}
