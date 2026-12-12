"use client"

import { useMemo, useState } from "react"
import { Check, Copy, Download } from "lucide-react"
import { formatBytes } from "@/lib/format"
import { Dialog } from "@/components/ui/Dialog"
import { Button } from "@/components/ui/Button"
import { segmentItem, segmentTrack } from "@/components/ui/Segmented"

// Past this, the page shows the start and points to the download: a browser
// struggles to lay out tens of megabytes of text
const SHOW_LIMIT = 1 << 20

// The message as stored, exactly as it arrived: every header, every MIME
// part. Shown as plain text, never rendered, so nothing in it runs or loads.
export function OriginalDialog({ open, onClose, raw, subject, onDownload }: {
    open: boolean
    onClose: () => void
    raw: ArrayBuffer
    subject: string
    onDownload: () => void
}) {
    const [part, setPart] = useState<"headers" | "all">("headers")
    const [copied, setCopied] = useState(false)

    const { text, headers, truncated } = useMemo(() => {
        if (!open) return { text: "", headers: "", truncated: false }
        // Mail is mostly 7-bit; anything else shows as it decodes, never fails
        const full = new TextDecoder("utf-8").decode(raw)
        const end = full.search(/\r?\n\r?\n/)
        return {
            text: full.length > SHOW_LIMIT ? full.slice(0, SHOW_LIMIT) : full,
            headers: end >= 0 ? full.slice(0, end) : full,
            truncated: full.length > SHOW_LIMIT,
        }
    }, [open, raw])

    const shown = part === "headers" ? headers : text

    const copy = async () => {
        try {
            await navigator.clipboard.writeText(shown)
            setCopied(true)
            setTimeout(() => setCopied(false), 1500)
        } catch {
            // Clipboard refused (insecure origin, permissions); select-and-copy still works
        }
    }

    return (
        <Dialog
            open={open}
            onClose={onClose}
            title="Original message"
            description={<>{subject} · {formatBytes(raw.byteLength)}</>}
            className="max-w-4xl"
            footer={
                <>
                    <Button variant="ghost" onClick={copy}>
                        {copied ? <Check /> : <Copy />}
                        {copied ? "Copied" : part === "headers" ? "Copy headers" : "Copy"}
                    </Button>
                    <Button onClick={onDownload}>
                        <Download />
                        Download .eml
                    </Button>
                </>
            }
        >
            <div className="space-y-3">
                <div className={segmentTrack} role="tablist" aria-label="What to show">
                    {([["headers", "Headers"], ["all", "Full source"]] as const).map(([key, label]) => (
                        <button
                            key={key}
                            type="button"
                            role="tab"
                            aria-selected={part === key}
                            onClick={() => setPart(key)}
                            className={segmentItem(part === key, "h-7 px-3")}
                        >
                            {label}
                        </button>
                    ))}
                </div>
                <pre className="max-h-[60vh] overflow-auto whitespace-pre-wrap break-all rounded-lg border bg-muted/30 p-3 font-mono text-xs leading-5 text-foreground/90">
                    {shown}
                </pre>
                {part === "all" && truncated && (
                    <p className="text-xs text-muted-foreground">
                        Showing the first {formatBytes(SHOW_LIMIT)}. Download the .eml for the whole message.
                    </p>
                )}
            </div>
        </Dialog>
    )
}
