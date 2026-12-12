"use client"

import { Download } from "lucide-react"
import { Button } from "@/components/ui/Button"
import { CopyButton } from "@/components/ui/CopyButton"

// A titled code listing with copy, and download when it's a file
export function CodeBlock({ code, title, filename }: { code: string; title?: string; filename?: string }) {
    const download = () => {
        if (!filename) return
        const url = URL.createObjectURL(new Blob([code], { type: "text/plain" }))
        const link = document.createElement("a")
        link.href = url
        link.download = filename
        link.click()
        setTimeout(() => URL.revokeObjectURL(url), 1000)
    }

    return (
        <div className="overflow-hidden rounded-lg border bg-muted/40">
            <div className="flex items-center justify-between gap-2 border-b py-1 pl-3 pr-1">
                <span className="truncate font-mono text-xs text-muted-foreground">{title ?? filename}</span>
                <div className="flex shrink-0 items-center">
                    {filename && (
                        <Button variant="ghost" size="sm" onClick={download} className="text-muted-foreground">
                            <Download />
                            Download
                        </Button>
                    )}
                    <CopyButton value={code} label="Copy" />
                </div>
            </div>
            <pre className="max-h-80 overflow-auto p-3 font-mono text-xs leading-relaxed">
                <code>{code}</code>
            </pre>
        </div>
    )
}
