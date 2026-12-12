"use client"

import * as React from "react"
import { LucideIcon } from "lucide-react"
import { cn } from "@/lib/utils"

interface MenuProps {
    trigger: React.ReactElement<{ onClick?: React.MouseEventHandler; "aria-expanded"?: boolean }>
    children: React.ReactNode
    align?: "start" | "end"
    side?: "top" | "bottom"
    className?: string
}

type Position = { top?: number; bottom?: number; left?: number; right?: number }

const MenuCloseContext = React.createContext<() => void>(() => {})

// Room needed below the trigger before the menu flips to open upward
const FLIP_THRESHOLD_PX = 240

// Small dropdown: opens from its trigger, closes on outside click, Escape,
// scroll or selection. Fixed positioning lets it escape scrolling tables.
export function Menu({ trigger, children, align = "end", side = "bottom", className }: MenuProps) {
    const [position, setPosition] = React.useState<Position | null>(null)
    const wrapperRef = React.useRef<HTMLDivElement>(null)
    const open = position !== null
    const close = React.useCallback(() => setPosition(null), [])

    const toggle = () => {
        if (open) return close()
        const anchor = wrapperRef.current?.firstElementChild?.getBoundingClientRect()
        if (!anchor) return

        const below = side === "bottom" && window.innerHeight - anchor.bottom > FLIP_THRESHOLD_PX
        const pos: Position = below
            ? { top: anchor.bottom + 4 }
            : { bottom: window.innerHeight - anchor.top + 4 }
        if (align === "end") pos.right = window.innerWidth - anchor.right
        else pos.left = anchor.left
        setPosition(pos)
    }

    React.useEffect(() => {
        if (!open) return
        const onPointerDown = (e: PointerEvent) => {
            if (!wrapperRef.current?.contains(e.target as Node)) close()
        }
        const onKeyDown = (e: KeyboardEvent) => {
            if (e.key === "Escape") close()
        }
        // Scrolling a long list inside the menu keeps it open
        const onScroll = (e: Event) => {
            if (!wrapperRef.current?.contains(e.target as Node)) close()
        }
        document.addEventListener("pointerdown", onPointerDown)
        document.addEventListener("keydown", onKeyDown)
        window.addEventListener("scroll", onScroll, true)
        window.addEventListener("resize", close)
        return () => {
            document.removeEventListener("pointerdown", onPointerDown)
            document.removeEventListener("keydown", onKeyDown)
            window.removeEventListener("scroll", onScroll, true)
            window.removeEventListener("resize", close)
        }
    }, [open, close])

    return (
        <div ref={wrapperRef}>
            {React.cloneElement(trigger, {
                onClick: toggle,
                "aria-expanded": open,
            })}
            {position && (
                <div
                    role="menu"
                    style={position}
                    className={cn(
                        "fixed z-50 min-w-[11rem] rounded-lg border bg-popover p-1 text-left text-popover-foreground shadow-xl shadow-black/20 animate-scale-in",
                        className
                    )}
                >
                    <MenuCloseContext.Provider value={close}>{children}</MenuCloseContext.Provider>
                </div>
            )}
        </div>
    )
}

interface MenuItemProps {
    onSelect: () => void
    icon?: LucideIcon
    destructive?: boolean
    disabled?: boolean
    children: React.ReactNode
}

export function MenuItem({ onSelect, icon: Icon, destructive, disabled, children }: MenuItemProps) {
    const close = React.useContext(MenuCloseContext)
    return (
        <button
            type="button"
            role="menuitem"
            disabled={disabled}
            onClick={() => {
                close()
                onSelect()
            }}
            className={cn(
                "flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] transition-colors hover:bg-accent disabled:pointer-events-none disabled:opacity-50",
                destructive && "text-destructive hover:bg-destructive/10"
            )}
        >
            {Icon && <Icon className={cn("h-4 w-4", destructive ? "text-destructive" : "text-muted-foreground")} />}
            {children}
        </button>
    )
}

export function MenuSeparator() {
    return <div className="-mx-1 my-1 h-px bg-border" />
}
