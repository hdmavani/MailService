"use client"

import { useEffect, useRef, useState } from "react"
import type { Attachment } from "postal-mime"
import { ChevronLeft, ChevronRight, Download, X } from "lucide-react"

import { formatBytes } from "@/lib/format"
import { attachmentSize, downloadAttachment } from "@/lib/parsedMail"
import { previewURL, type Preview } from "@/lib/preview"

export interface PreviewItem {
    att: Attachment
    preview: Preview
}

// Full-window viewer for the attachments that can be shown (lib/preview.ts),
// with the arrow keys moving between them and Escape closing it
export function AttachmentPreview({ items, index, onIndex, onClose }: {
    items: PreviewItem[]
    index: number
    onIndex: (index: number) => void
    onClose: () => void
}) {
    const item = items[index]
    const [url, setUrl] = useState<string | null>(null)
    const closeRef = useRef<HTMLButtonElement>(null)

    useEffect(() => {
        const u = previewURL(item.att, item.preview)
        setUrl(u)
        return () => {
            if (u) URL.revokeObjectURL(u)
        }
    }, [item])

    useEffect(() => {
        closeRef.current?.focus()
    }, [])

    useEffect(() => {
        const onKeyDown = (e: KeyboardEvent) => {
            if (e.key === "Escape") onClose()
            else if (e.key === "ArrowLeft" && index > 0) onIndex(index - 1)
            else if (e.key === "ArrowRight" && index < items.length - 1) onIndex(index + 1)
        }
        document.addEventListener("keydown", onKeyDown)
        return () => document.removeEventListener("keydown", onKeyDown)
    }, [index, items.length, onIndex, onClose])

    const name = item.att.filename || "attachment"
    const iconButton = "rounded-md p-2 text-white/70 transition-colors hover:bg-white/10 hover:text-white disabled:pointer-events-none disabled:opacity-30"

    return (
        <div role="dialog" aria-modal="true" aria-label={`Preview of ${name}`} className="fixed inset-0 z-[60] flex flex-col bg-black/95 backdrop-blur-sm animate-fade-in">
            <div className="flex items-center gap-3 px-4 py-3 text-white">
                <div className="min-w-0 flex-1">
                    <p className="truncate text-[14px] font-medium" title={name}>{name}</p>
                    <p className="text-xs text-white/60">
                        {formatBytes(attachmentSize(item.att))}
                        {items.length > 1 && <> · {index + 1} of {items.length}</>}
                    </p>
                </div>
                <button type="button" onClick={() => downloadAttachment(item.att)} className={iconButton} aria-label="Download" title="Download">
                    <Download className="h-5 w-5" />
                </button>
                <button ref={closeRef} type="button" onClick={onClose} className={iconButton} aria-label="Close preview" title="Close (Esc)">
                    <X className="h-5 w-5" />
                </button>
            </div>

            <div
                className="relative flex min-h-0 flex-1 items-center justify-center px-14 pb-6"
                onMouseDown={(e) => {
                    if (e.target === e.currentTarget) onClose()
                }}
            >
                {item.preview.kind === "image" && url && (
                    // eslint-disable-next-line @next/next/no-img-element -- a blob: URL of the attachment
                    <img src={url} alt={name} className="max-h-full max-w-full rounded object-contain shadow-2xl" />
                )}
                {item.preview.kind === "pdf" && url && (
                    // Not sandboxed: browsers refuse to show PDFs in sandboxed frames. The blob's
                    // type is application/pdf only when its bytes start like a PDF, so the
                    // browser's PDF viewer shows it and nothing else can be
                    <iframe src={url} title={name} className="h-full w-full max-w-5xl rounded bg-white" />
                )}
                {item.preview.kind === "text" && (
                    <div className="h-full w-full max-w-5xl overflow-auto rounded bg-background p-5">
                        <pre className="whitespace-pre-wrap break-words font-mono text-[12.5px] leading-5 text-foreground">{item.preview.text}</pre>
                        {item.preview.truncated && (
                            <p className="mt-4 text-[13px] text-muted-foreground">Only the beginning is shown. Download the file to see all of it.</p>
                        )}
                    </div>
                )}

                {items.length > 1 && (
                    <>
                        <button type="button" onClick={() => onIndex(index - 1)} disabled={index === 0}
                            className={`absolute left-2 top-1/2 -translate-y-1/2 ${iconButton}`} aria-label="Previous attachment">
                            <ChevronLeft className="h-6 w-6" />
                        </button>
                        <button type="button" onClick={() => onIndex(index + 1)} disabled={index === items.length - 1}
                            className={`absolute right-2 top-1/2 -translate-y-1/2 ${iconButton}`} aria-label="Next attachment">
                            <ChevronRight className="h-6 w-6" />
                        </button>
                    </>
                )}
            </div>
        </div>
    )
}
