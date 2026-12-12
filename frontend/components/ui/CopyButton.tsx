"use client"

import { useState } from "react"
import { Check, Copy } from "lucide-react"
import { Button } from "@/components/ui/Button"

export function CopyButton({ value, label = "Copy" }: { value: string; label?: string }) {
    const [copied, setCopied] = useState(false)

    const copy = async () => {
        try {
            await navigator.clipboard.writeText(value)
            setCopied(true)
            setTimeout(() => setCopied(false), 1500)
        } catch {
            // Clipboard can be unavailable on plain-http origins; the value stays selectable
        }
    }

    return (
        <Button variant="ghost" size="icon-sm" onClick={copy} title={label} aria-label={label}>
            {copied ? <Check className="text-foreground" /> : <Copy />}
        </Button>
    )
}

// A read-only technical value (secret, URL) with a copy button
export function CopyField({ value, masked = false }: { value: string; masked?: boolean }) {
    const shown = masked ? `${"•".repeat(12)}${value.slice(-4)}` : value
    return (
        <div className="flex items-center gap-1 rounded-md border bg-muted/40 py-0.5 pl-2.5 pr-0.5">
            <code className="min-w-0 flex-1 truncate font-mono text-xs" title={masked ? undefined : value}>{shown}</code>
            <CopyButton value={value} />
        </div>
    )
}
