"use client"

import { useEffect, useMemo, useState } from "react"
import type { Attachment } from "postal-mime"
import { Download, Eye, Paperclip } from "lucide-react"

import { formatBytes } from "@/lib/format"
import { attachmentSize, downloadAttachment } from "@/lib/parsedMail"
import { previewOf, previewURL } from "@/lib/preview"
import { AttachmentPreview, type PreviewItem } from "./AttachmentPreview"

// A message's attachments, from the copy already in the browser: images,
// PDFs and text files open in a preview, everything else downloads
export function AttachmentList({ attachments }: { attachments: Attachment[] }) {
    const previews = useMemo(() => attachments.map(previewOf), [attachments])
    const items = useMemo<PreviewItem[]>(
        () => attachments.flatMap((att, i) => (previews[i] ? [{ att, preview: previews[i]! }] : [])),
        [attachments, previews]
    )
    const [open, setOpen] = useState<number | null>(null)

    // Small pictures of image attachments
    const [thumbs, setThumbs] = useState<(string | null)[]>([])
    useEffect(() => {
        const urls = attachments.map((att, i) => {
            const p = previews[i]
            return p?.kind === "image" ? previewURL(att, p) : null
        })
        setThumbs(urls)
        return () => urls.forEach((u) => u && URL.revokeObjectURL(u))
    }, [attachments, previews])

    if (attachments.length === 0) return null
    return (
        <div className="mt-8 border-t pt-5">
            <p className="mb-3 flex items-center gap-1.5 text-xs text-muted-foreground">
                <Paperclip className="h-3.5 w-3.5" />
                {attachments.length} {attachments.length === 1 ? "attachment" : "attachments"}
            </p>
            <div className="flex flex-wrap gap-2">
                {attachments.map((att, i) => {
                    const name = att.filename || "attachment"
                    const previewable = previews[i] !== null
                    return (
                        <div key={i} className="group flex max-w-xs items-center rounded-lg border transition-colors hover:bg-accent/60">
                            <button
                                type="button"
                                onClick={() => (previewable ? setOpen(items.findIndex((it) => it.att === att)) : downloadAttachment(att))}
                                title={previewable ? `Preview ${name}` : `Download ${name}`}
                                className="flex min-w-0 items-center gap-3 py-2 pl-2 pr-2 text-left"
                            >
                                {thumbs[i] ? (
                                    // eslint-disable-next-line @next/next/no-img-element -- a blob: URL of the attachment
                                    <img src={thumbs[i]!} alt="" className="h-8 w-8 shrink-0 rounded-md bg-secondary object-cover" />
                                ) : (
                                    <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-secondary text-[10px] font-medium uppercase text-muted-foreground">
                                        {(att.filename?.split(".").pop() || "file").slice(0, 4)}
                                    </span>
                                )}
                                <span className="min-w-0">
                                    <span className="block truncate text-[13px] font-medium">{name}</span>
                                    <span className="block text-xs text-muted-foreground">{formatBytes(attachmentSize(att))}</span>
                                </span>
                                {previewable ? (
                                    <Eye className="h-4 w-4 shrink-0 text-muted-foreground transition-colors group-hover:text-foreground" aria-hidden />
                                ) : (
                                    <Download className="h-4 w-4 shrink-0 text-muted-foreground transition-colors group-hover:text-foreground" aria-hidden />
                                )}
                            </button>
                            {previewable && (
                                <button
                                    type="button"
                                    onClick={() => downloadAttachment(att)}
                                    aria-label={`Download ${name}`}
                                    title={`Download ${name}`}
                                    className="mr-1 rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                                >
                                    <Download className="h-4 w-4" />
                                </button>
                            )}
                        </div>
                    )
                })}
            </div>
            {open !== null && items[open] && (
                <AttachmentPreview items={items} index={open} onIndex={setOpen} onClose={() => setOpen(null)} />
            )}
        </div>
    )
}
