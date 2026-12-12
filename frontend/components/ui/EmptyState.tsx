import { LucideIcon } from "lucide-react"

import { cn } from "@/lib/utils"

interface EmptyStateProps extends React.HTMLAttributes<HTMLDivElement> {
    icon: LucideIcon
    title: string
    description?: React.ReactNode
    action?: React.ReactNode
}

export function EmptyState({
    icon: Icon,
    title,
    description,
    action,
    className,
    ...props
}: EmptyStateProps) {
    return (
        <div
            className={cn("flex flex-col items-center justify-center px-6 py-16 text-center", className)}
            {...props}
        >
            <span className="flex h-9 w-9 items-center justify-center rounded-lg border text-muted-foreground">
                <Icon className="h-4 w-4" aria-hidden />
            </span>
            <h3 className="mt-4 text-[13px] font-medium">{title}</h3>
            {description && (
                <p className="mt-1 max-w-xs text-balance text-[13px] leading-5 text-muted-foreground">{description}</p>
            )}
            {action && <div className="mt-4">{action}</div>}
        </div>
    )
}
