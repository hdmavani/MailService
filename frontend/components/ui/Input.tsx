import * as React from "react"
import { cn } from "@/lib/utils"
import { LucideIcon } from "lucide-react"

export interface InputProps
    extends React.InputHTMLAttributes<HTMLInputElement> {
    startIcon?: LucideIcon
}

export const fieldStyles =
    "w-full rounded-md border border-input bg-transparent text-[13px] transition-colors placeholder:text-muted-foreground/70 hover:border-foreground/25 focus-visible:border-foreground/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/10 disabled:cursor-not-allowed disabled:opacity-50 disabled:hover:border-input"

const Input = React.forwardRef<HTMLInputElement, InputProps>(
    ({ className, type, startIcon: StartIcon, ...props }, ref) => {
        const input = (
            <input
                type={type}
                className={cn(fieldStyles, "flex h-8 px-2.5 py-1", StartIcon && "pl-8", className)}
                ref={ref}
                {...props}
            />
        )

        if (!StartIcon) return input

        return (
            <div className="relative w-full">
                <StartIcon className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                {input}
            </div>
        )
    }
)
Input.displayName = "Input"

export { Input }
