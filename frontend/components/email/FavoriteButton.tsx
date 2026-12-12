import { Star } from "lucide-react"
import { cn } from "@/lib/utils"

// The star that marks a message as one of your favorites. Filled in amber
// when on, the one place the interface uses that color for something of yours.
export function FavoriteButton({
    on,
    onToggle,
    className,
}: {
    on: boolean
    onToggle: (on: boolean) => void
    className?: string
}) {
    const label = on ? "Remove from favorites" : "Add to favorites"
    return (
        <button
            type="button"
            aria-pressed={on}
            aria-label={label}
            title={label}
            onClick={(e) => {
                e.stopPropagation()
                onToggle(!on)
            }}
            className={cn(
                "flex h-7 w-7 shrink-0 items-center justify-center rounded-md transition-colors hover:bg-foreground/[0.07]",
                on ? "text-amber-500 dark:text-amber-400" : "text-muted-foreground/70 hover:text-foreground",
                className
            )}
        >
            <Star className={cn("h-4 w-4", on && "fill-current")} strokeWidth={on ? 2 : 1.75} />
        </button>
    )
}
