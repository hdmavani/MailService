import * as React from "react"
import { cn } from "@/lib/utils"

interface BadgeProps extends React.HTMLAttributes<HTMLSpanElement> {
    variant?: "default" | "secondary" | "outline" | "success" | "warning" | "danger" | "brand"
}

const variants = {
    default: "bg-primary text-primary-foreground",
    secondary: "bg-secondary text-secondary-foreground",
    outline: "border-border text-muted-foreground",
    success: "border-success/20 bg-success/10 text-success",
    warning: "border-warning/25 bg-warning/10 text-warning",
    danger: "border-destructive/20 bg-destructive/10 text-destructive",
    brand: "border-brand/20 bg-brand/10 text-brand",
}

function Badge({ className, variant = "secondary", ...props }: BadgeProps) {
    return (
        <span
            className={cn(
                "inline-flex h-5 items-center gap-1 whitespace-nowrap rounded-full border border-transparent px-2 text-[11px] font-medium",
                variants[variant],
                className
            )}
            {...props}
        />
    )
}

export { Badge, type BadgeProps }
