// Helpers for messages parsed in the browser with postal-mime
import type { Address, Attachment, Email as ParsedEmail } from "postal-mime"

export function mailboxOf(address?: Address): { name: string; address: string } | null {
    if (!address) return null
    if (address.address) return { name: address.name, address: address.address }
    const first = address.group?.[0]
    return first ? { name: first.name, address: first.address } : null
}

function toBase64(buffer: ArrayBuffer): string {
    const bytes = new Uint8Array(buffer)
    let binary = ""
    for (let i = 0; i < bytes.length; i += 0x8000) {
        binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
    }
    return btoa(binary)
}

// Inline images (signatures, logos) are referenced as cid: URLs; swap in
// data URIs so they render, and leave them out of the attachment list
export function inlineImages(parsed: ParsedEmail): { html?: string; attachments: Attachment[] } {
    let html = parsed.html
    const attachments: Attachment[] = []

    for (const att of parsed.attachments) {
        const cid = att.contentId?.replace(/^<|>$/g, "")
        if (html && cid && typeof att.content !== "string" && html.includes(`cid:${cid}`)) {
            html = html.split(`cid:${cid}`).join(`data:${att.mimeType};base64,${toBase64(att.content)}`)
            continue
        }
        attachments.push(att)
    }

    return { html, attachments }
}

export function downloadAttachment(att: Attachment) {
    const url = URL.createObjectURL(new Blob([att.content], { type: att.mimeType }))
    const link = document.createElement("a")
    link.href = url
    link.download = att.filename || "attachment"
    link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function attachmentSize(att: Attachment) {
    return typeof att.content === "string" ? att.content.length : att.content.byteLength
}
