import * as React from "react"
import { cn } from "@/lib/utils"

interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
    variant?: 'default' | 'secondary' | 'outline' | 'ghost' | 'destructive' | 'link'
    size?: 'default' | 'sm' | 'lg' | 'icon' | 'icon-sm'
}

const variants = {
    default: "bg-primary text-primary-foreground hover:bg-primary/85",
    secondary: "bg-secondary text-secondary-foreground hover:bg-foreground/[0.12]",
    outline: "border border-input bg-transparent hover:bg-accent hover:text-accent-foreground",
    ghost: "text-muted-foreground hover:bg-accent hover:text-foreground",
    destructive: "bg-destructive text-destructive-foreground hover:bg-destructive/90",
    link: "h-auto px-0 text-foreground underline-offset-4 hover:underline",
}

const sizes = {
    default: "h-8 px-3",
    sm: "h-7 px-2.5",
    lg: "h-9 px-4 text-sm",
    icon: "h-8 w-8",
    'icon-sm': "h-7 w-7",
}

// Button classes, also for links that should look like buttons (a <button>
// inside an <a> is invalid and reads as two controls to screen readers)
function buttonStyles({ variant = 'default', size = 'default', className }: Pick<ButtonProps, 'variant' | 'size' | 'className'> = {}) {
    return cn(
        "inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md text-[13px] font-medium transition-colors",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30 focus-visible:ring-offset-1 focus-visible:ring-offset-background",
        "disabled:pointer-events-none disabled:opacity-40 [&_svg]:size-4 [&_svg]:shrink-0",
        variants[variant],
        sizes[size],
        className
    )
}

// Buttons default to type="button"; forms opt in with type="submit"
const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
    ({ className, variant, size, type = 'button', ...props }, ref) => {
        return <button ref={ref} type={type} className={buttonStyles({ variant, size, className })} {...props} />
    }
)
Button.displayName = "Button"

export { Button, buttonStyles, type ButtonProps }
