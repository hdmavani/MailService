import { X } from "lucide-react"
import { cn } from "@/lib/utils"
import type { Tag, TagColor } from "@/lib/api"

// One hue per color name, mid-tone so it reads on the light and dark themes
// (the same approach as Avatar). Hue, saturation and lightness for hsl().
const hsl: Record<TagColor, string> = {
    gray: "0 0% 55%",
    red: "358 75% 55%",
    orange: "24 90% 52%",
    yellow: "43 92% 45%",
    green: "142 60% 40%",
    teal: "173 70% 36%",
    blue: "221 83% 58%",
    purple: "262 70% 60%",
    pink: "330 75% 58%",
}

// A color the server knows but this build doesn't draws as gray
const hslOf = (color: string) => hsl[color as TagColor] ?? hsl.gray

export function TagDot({ color, className }: { color: string; className?: string }) {
    return (
        <span
            className={cn("inline-block h-2 w-2 shrink-0 rounded-full", className)}
            style={{ backgroundColor: `hsl(${hslOf(color)})` }}
            aria-hidden
        />
    )
}

// A tag as it shows on a message: its dot and name on a tint of its color.
// With onRemove it carries a button that takes the tag off.
export function TagChip({ tag, onRemove, className }: { tag: Tag; onRemove?: () => void; className?: string }) {
    return (
        <span
            className={cn(
                "inline-flex h-[22px] min-w-0 max-w-full items-center gap-1.5 rounded-full pl-2 text-xs font-medium text-foreground/90",
                onRemove ? "pr-0.5" : "pr-2",
                className
            )}
            style={{ backgroundColor: `hsl(${hslOf(tag.color)} / 0.14)` }}
        >
            <TagDot color={tag.color} />
            <span className="truncate">{tag.name}</span>
            {onRemove && (
                <button
                    type="button"
                    onClick={onRemove}
                    aria-label={`Remove tag ${tag.name}`}
                    title="Remove tag"
                    className="flex h-[18px] w-[18px] shrink-0 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-foreground/10 hover:text-foreground"
                >
                    <X className="h-3 w-3" />
                </button>
            )}
        </span>
    )
}
