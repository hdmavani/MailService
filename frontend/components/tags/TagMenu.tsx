"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import { Check, Plus, Settings2 } from "lucide-react"
import { TAG_NAME_MAX } from "@/lib/api"
import { errorMessage } from "@/lib/format"
import { useTags } from "@/lib/context/TagsContext"
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu"
import { TagDot } from "./TagChip"

interface TagMenuProps {
    // IDs of the tags on the message
    selected: string[]
    onToggle: (tagId: string, on: boolean) => void
    trigger: React.ReactElement<{ onClick?: React.MouseEventHandler; "aria-expanded"?: boolean }>
    align?: "start" | "end"
}

// Chooses which of your tags are on a message. It stays open while you tick
// several, and typing a name that isn't a tag yet offers to create it.
export function TagMenu({ selected, onToggle, trigger, align = "start" }: TagMenuProps) {
    return (
        <Menu trigger={trigger} align={align} className="w-64 p-0">
            <TagPicker selected={selected} onToggle={onToggle} />
        </Menu>
    )
}

// The menu's contents, mounted each time it opens so the search starts empty
function TagPicker({ selected, onToggle }: Pick<TagMenuProps, "selected" | "onToggle">) {
    const { tags, create, nextColor } = useTags()
    const router = useRouter()
    const [query, setQuery] = useState("")
    const [creating, setCreating] = useState(false)
    const [error, setError] = useState<string | null>(null)

    const typed = query.trim().replace(/\s+/g, " ")
    const needle = typed.toLowerCase()
    const matches = needle ? tags.filter((t) => t.name.toLowerCase().includes(needle)) : tags
    const exact = tags.find((t) => t.name.toLowerCase() === needle)
    const canCreate = typed !== "" && !exact

    const createAndApply = async () => {
        if (creating) return
        setCreating(true)
        setError(null)
        try {
            const tag = await create({ name: typed, color: nextColor() })
            onToggle(tag.id, true)
            setQuery("")
        } catch (err) {
            setError(errorMessage(err))
        } finally {
            setCreating(false)
        }
    }

    // Enter picks the tag typed out in full, the only match, or makes a new one
    const submit = (e: React.FormEvent) => {
        e.preventDefault()
        const pick = exact ?? (matches.length === 1 ? matches[0] : undefined)
        if (pick) {
            onToggle(pick.id, !selected.includes(pick.id))
            setQuery("")
        } else if (canCreate) {
            createAndApply()
        }
    }

    return (
        <>
            <form onSubmit={submit} className="border-b p-1.5">
                <input
                    value={query}
                    onChange={(e) => {
                        setQuery(e.target.value)
                        setError(null)
                    }}
                    maxLength={TAG_NAME_MAX}
                    placeholder={tags.length ? "Find or create a tag" : "Name your first tag"}
                    aria-label="Find or create a tag"
                    autoFocus
                    autoComplete="off"
                    className="h-7 w-full rounded-md bg-transparent px-2 text-[13px] placeholder:text-muted-foreground/70 focus-visible:outline-none"
                />
            </form>

            <div className="max-h-56 overflow-y-auto p-1">
                {matches.map((t) => {
                    const on = selected.includes(t.id)
                    return (
                        <button
                            key={t.id}
                            type="button"
                            role="menuitemcheckbox"
                            aria-checked={on}
                            onClick={() => onToggle(t.id, !on)}
                            className="flex h-8 w-full items-center gap-2.5 rounded-md px-2 text-left text-[13px] transition-colors hover:bg-accent"
                        >
                            <TagDot color={t.color} />
                            <span className="min-w-0 flex-1 truncate">{t.name}</span>
                            {on && <Check className="h-3.5 w-3.5 shrink-0 text-brand" strokeWidth={2.5} />}
                        </button>
                    )
                })}
                {canCreate && (
                    <button
                        type="button"
                        role="menuitem"
                        onClick={createAndApply}
                        disabled={creating}
                        className="flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] transition-colors hover:bg-accent disabled:opacity-50"
                    >
                        <Plus className="h-4 w-4 shrink-0 text-muted-foreground" />
                        <span className="min-w-0 truncate">
                            Create <span className="font-medium">&ldquo;{typed}&rdquo;</span>
                        </span>
                    </button>
                )}
                {matches.length === 0 && !canCreate && (
                    <p className="px-2 py-3 text-center text-xs leading-5 text-muted-foreground">
                        No tags yet. Type a name and press Enter to make one.
                    </p>
                )}
                {error && <p role="alert" className="px-2 py-1.5 text-xs text-destructive">{error}</p>}
            </div>

            {tags.length > 0 && (
                <div className="p-1 pt-0">
                    <MenuSeparator />
                    <MenuItem icon={Settings2} onSelect={() => router.push("/settings/tags")}>Manage tags</MenuItem>
                </div>
            )}
        </>
    )
}
