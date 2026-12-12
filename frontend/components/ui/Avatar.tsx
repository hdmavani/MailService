import * as React from "react"
import { cn } from "@/lib/utils"

interface AvatarProps extends React.HTMLAttributes<HTMLDivElement> {
    fallback: string
    // Colors the avatar by this (an address), so one sender keeps one color
    seed?: string
}

// Soft hues that read in light and dark themes; text stays the foreground
const hues = [221, 262, 330, 12, 32, 142, 173, 199]

function hueOf(seed: string): number {
    let h = 0
    for (let i = 0; i < seed.length; i++) h = (h * 31 + seed.charCodeAt(i)) | 0
    return hues[Math.abs(h) % hues.length]
}

// Initials avatar, tinted per sender when a seed is given
const Avatar = React.forwardRef<HTMLDivElement, AvatarProps>(
    ({ className, fallback, seed, style, ...props }, ref) => (
        <div
            ref={ref}
            className={cn(
                "flex h-8 w-8 shrink-0 select-none items-center justify-center rounded-full bg-secondary text-[11px] font-medium text-foreground",
                className
            )}
            style={seed ? { backgroundColor: `hsl(${hueOf(seed.toLowerCase())} 70% 55% / 0.18)`, ...style } : style}
            {...props}
        >
            {fallback.toUpperCase().slice(0, 2)}
        </div>
    )
)
Avatar.displayName = "Avatar"

export { Avatar }
