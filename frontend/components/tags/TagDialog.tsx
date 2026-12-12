"use client"

import { useState } from "react"
import { Check, Loader2 } from "lucide-react"
import { TAG_COLORS, TAG_NAME_MAX, type Tag, type TagColor } from "@/lib/api"
import { errorMessage } from "@/lib/format"
import { cn } from "@/lib/utils"
import { useTags } from "@/lib/context/TagsContext"
import { Button } from "@/components/ui/Button"
import { Dialog } from "@/components/ui/Dialog"
import { Field, FormMessage } from "@/components/ui/Field"
import { Input } from "@/components/ui/Input"
import { TagChip, TagDot } from "./TagChip"

// Creates a tag, or edits the one given. Renaming or recoloring a tag keeps
// it on its messages. Mount it while it should show.
export function TagDialog({
    tag,
    initialName = "",
    onClose,
    onSaved,
}: {
    tag?: Tag | null
    initialName?: string
    onClose: () => void
    onSaved?: (tag: Tag) => void
}) {
    const { create, update, nextColor } = useTags()
    const [name, setName] = useState(tag?.name ?? initialName)
    const [color, setColor] = useState<TagColor>(() => tag?.color ?? nextColor())
    const [saving, setSaving] = useState(false)
    const [error, setError] = useState<string | null>(null)

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault()
        setSaving(true)
        setError(null)
        try {
            const input = { name: name.trim(), color }
            const saved = tag ? await update(tag.id, input) : await create(input)
            onSaved?.(saved)
            onClose()
        } catch (err) {
            setError(errorMessage(err))
            setSaving(false)
        }
    }

    const preview: Tag = { id: "", name: name.trim() || "Tag name", color, created_at: "" }

    return (
        <Dialog
            open
            onClose={onClose}
            title={tag ? "Edit tag" : "New tag"}
            description={
                tag
                    ? "Messages that have this tag keep it."
                    : "Put a tag on messages to find them again from the sidebar. Only you see your tags."
            }
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" form="tag-form" disabled={saving || !name.trim()}>
                        {saving && <Loader2 className="animate-spin" />}
                        {tag ? "Save" : "Create tag"}
                    </Button>
                </>
            }
        >
            <form id="tag-form" onSubmit={handleSubmit} className="space-y-4">
                <Field label="Name" htmlFor="tag-name">
                    <Input
                        id="tag-name"
                        placeholder="Invoices"
                        value={name}
                        maxLength={TAG_NAME_MAX}
                        onChange={(e) => setName(e.target.value)}
                        autoFocus
                        autoComplete="off"
                    />
                </Field>
                <Field label="Color">
                    <div role="radiogroup" aria-label="Color" className="flex flex-wrap gap-1.5">
                        {TAG_COLORS.map((c) => (
                            <button
                                key={c}
                                type="button"
                                role="radio"
                                aria-checked={color === c}
                                aria-label={c}
                                title={c.charAt(0).toUpperCase() + c.slice(1)}
                                onClick={() => setColor(c)}
                                className={cn(
                                    "relative flex h-7 w-7 items-center justify-center rounded-full border transition-colors",
                                    color === c ? "border-foreground/60" : "border-transparent hover:border-foreground/20"
                                )}
                            >
                                <TagDot color={c} className="h-4 w-4" />
                                {color === c && <Check className="absolute h-3 w-3 text-white" strokeWidth={3} />}
                            </button>
                        ))}
                    </div>
                </Field>
                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    Looks like
                    <TagChip tag={preview} />
                </div>
                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    )
}
