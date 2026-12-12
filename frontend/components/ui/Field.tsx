import * as React from "react"
import { ChevronDown } from "lucide-react"
import { cn } from "@/lib/utils"
import { fieldStyles } from "@/components/ui/Input"

export function Label({ className, ...props }: React.LabelHTMLAttributes<HTMLLabelElement>) {
    return <label className={cn("text-[13px] font-medium text-foreground", className)} {...props} />
}

interface FieldProps {
    label: string
    htmlFor?: string
    hint?: React.ReactNode
    className?: string
    children: React.ReactNode
}

// A labelled form control with optional helper text underneath
export function Field({ label, htmlFor, hint, className, children }: FieldProps) {
    return (
        <div className={cn("space-y-1.5", className)}>
            <Label htmlFor={htmlFor}>{label}</Label>
            {children}
            {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
        </div>
    )
}

// Native select styled to match Input; className sizes the wrapper
export const Select = React.forwardRef<HTMLSelectElement, React.SelectHTMLAttributes<HTMLSelectElement>>(
    ({ className, children, ...props }, ref) => (
        <div className={cn("relative w-full", className)}>
            <select ref={ref} className={cn(fieldStyles, "h-8 appearance-none pl-2.5 pr-8")} {...props}>
                {children}
            </select>
            <ChevronDown className="pointer-events-none absolute right-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
        </div>
    )
)
Select.displayName = "Select"

// Inline error or notice inside forms and dialogs
export function FormMessage({ tone = "error", children }: { tone?: "error" | "success"; children: React.ReactNode }) {
    return (
        <p
            role={tone === "error" ? "alert" : "status"}
            className={cn(
                "rounded-md border px-3 py-2 text-[13px]",
                tone === "error"
                    ? "border-destructive/25 bg-destructive/5 text-destructive"
                    : "border-border bg-muted text-foreground"
            )}
        >
            {children}
        </p>
    )
}
