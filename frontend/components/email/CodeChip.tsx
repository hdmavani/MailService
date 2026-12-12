"use client"

import { useState } from "react"
import { Check, Copy } from "lucide-react"
import { cn } from "@/lib/utils"

// A sign-in or verification code the server found in a message, copied with
// one click. It sits beside the row's own button, never inside it.
export function CodeChip({ code, className, large = false }: { code: string; className?: string; large?: boolean }) {
    const [copied, setCopied] = useState(false)

    const copy = async (e: React.MouseEvent) => {
        e.stopPropagation()
        try {
            await navigator.clipboard.writeText(code)
            setCopied(true)
            setTimeout(() => setCopied(false), 1500)
        } catch {
            // Clipboard can be unavailable on plain-http origins; the code stays readable
        }
    }

    return (
        <button
            type="button"
            onClick={copy}
            title={copied ? "Copied" : "Copy code"}
            aria-label={copied ? `Copied ${code}` : `Copy code ${code}`}
            className={cn(
                "inline-flex shrink-0 items-center gap-1 rounded-md border border-brand/25 bg-brand/10 font-mono font-semibold tabular-nums text-brand transition-colors hover:bg-brand/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                large ? "h-8 px-2.5 text-sm" : "h-[22px] px-1.5 text-[12px]",
                className
            )}
        >
            {code}
            {copied ? <Check className={large ? "h-4 w-4" : "h-3 w-3"} /> : <Copy className={large ? "h-4 w-4" : "h-3 w-3"} />}
        </button>
    )
}
