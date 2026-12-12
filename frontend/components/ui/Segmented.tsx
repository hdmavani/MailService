import { cn } from "@/lib/utils"

// A small set of mutually exclusive choices: a recessed track with the
// current choice raised on it. Callers render their own buttons or links.
export const segmentTrack = "inline-flex gap-0.5 rounded-md bg-muted p-0.5"

export function segmentItem(active: boolean, className?: string) {
    return cn(
        "inline-flex h-6 items-center justify-center rounded-[5px] px-2 text-xs transition-colors",
        active
            ? "bg-background font-medium text-foreground shadow-sm dark:bg-foreground/[0.12] dark:shadow-none"
            : "text-muted-foreground hover:text-foreground",
        className
    )
}
