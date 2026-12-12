import * as React from "react"
import Link from "next/link"
import { cn } from "@/lib/utils"

export function PageHeader({ title, description, actions }: {
    title: string
    description?: React.ReactNode
    actions?: React.ReactNode
}) {
    return (
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div>
                <h1 className="text-xl font-semibold">{title}</h1>
                {description && <p className="mt-1 text-[13px] text-muted-foreground">{description}</p>}
            </div>
            {actions && <div className="flex items-center gap-2">{actions}</div>}
        </div>
    )
}

interface TabItem {
    key: string
    label: string
    href: string
    count?: number
}

// Underlined tab strip; each tab is a link so tabs are shareable URLs
export function TabNav({ items, active, className }: { items: TabItem[]; active: string; className?: string }) {
    return (
        <nav className={cn("flex gap-5 border-b", className)}>
            {items.map((item) => (
                <Link
                    key={item.key}
                    href={item.href}
                    className={cn(
                        "-mb-px flex items-center gap-1.5 border-b pb-2.5 pt-1 text-[13px] transition-colors",
                        active === item.key
                            ? "border-foreground font-medium text-foreground"
                            : "border-transparent text-muted-foreground hover:text-foreground"
                    )}
                >
                    {item.label}
                    {item.count !== undefined && (
                        <span className="rounded bg-muted px-1.5 text-[11px] tabular-nums text-muted-foreground">{item.count}</span>
                    )}
                </Link>
            ))}
        </nav>
    )
}

// Headline figures share one frame, split by hairlines, instead of a card each
export function StatGroup({ children }: { children: React.ReactNode }) {
    return (
        <div className="grid divide-y rounded-lg border sm:grid-cols-3 sm:divide-x sm:divide-y-0">{children}</div>
    )
}

export function StatTile({ label, value, hint }: { label: string; value: React.ReactNode; hint?: React.ReactNode }) {
    return (
        <div className="px-4 py-3.5">
            <p className="text-xs text-muted-foreground">{label}</p>
            <p className="mt-1.5 flex items-baseline gap-2">
                <span className="text-xl font-semibold tabular-nums leading-none">{value}</span>
                {hint && <span className="text-xs text-muted-foreground">{hint}</span>}
            </p>
        </div>
    )
}

// Plain table primitives with consistent density
export function Table({ children, className }: { children: React.ReactNode; className?: string }) {
    return (
        <div className={cn("overflow-x-auto rounded-lg border", className)}>
            <table className="w-full text-left text-[13px]">{children}</table>
        </div>
    )
}

export function Th({ children, className }: { children?: React.ReactNode; className?: string }) {
    return <th className={cn("h-9 whitespace-nowrap border-b px-4 text-xs font-normal text-muted-foreground", className)}>{children}</th>
}

export function Td({ children, className, colSpan }: { children?: React.ReactNode; className?: string; colSpan?: number }) {
    return <td colSpan={colSpan} className={cn("border-b px-4 py-2.5 align-middle group-last:border-0", className)}>{children}</td>
}
