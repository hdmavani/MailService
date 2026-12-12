import type { Attachment } from "postal-mime"

// What an attachment can be shown as in the browser, decided from its bytes,
// never from the type or name the sender gave it: an "image/png" that is
// really HTML is not shown at all. Everything is shown from a blob: URL of
// the copy already in the browser, so nothing is fetched again.
export type Preview =
    | { kind: "image"; type: string }
    | { kind: "pdf" }
    | { kind: "text"; text: string; truncated: boolean }

// Text is shown up to this many characters
const maxTextChars = 200_000
// Bigger files aren't checked for text at all
const maxTextBytes = 2_000_000

const textTypes = /^(text\/(plain|csv|tab-separated-values|markdown|x-log|calendar|x-vcard|vcard)|application\/(json|x-ndjson|xml))$/i
const textNames = /\.(txt|text|csv|tsv|log|md|json|ndjson|xml|ics|vcf|ya?ml|ini|conf|cfg|diff|patch)$/i

function bytesOf(att: Attachment): Uint8Array {
    return typeof att.content === "string" ? new TextEncoder().encode(att.content) : new Uint8Array(att.content)
}

function startsWith(b: Uint8Array, sig: number[], at = 0) {
    return b.length >= at + sig.length && sig.every((v, i) => b[at + i] === v)
}

const ascii = (s: string) => Array.from(s, (c) => c.charCodeAt(0))

export function previewOf(att: Attachment): Preview | null {
    const b = bytesOf(att)
    if (startsWith(b, [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) return { kind: "image", type: "image/png" }
    if (startsWith(b, [0xff, 0xd8, 0xff])) return { kind: "image", type: "image/jpeg" }
    if (startsWith(b, ascii("GIF87a")) || startsWith(b, ascii("GIF89a"))) return { kind: "image", type: "image/gif" }
    if (startsWith(b, ascii("RIFF")) && startsWith(b, ascii("WEBP"), 8)) return { kind: "image", type: "image/webp" }
    if (startsWith(b, ascii("BM"))) return { kind: "image", type: "image/bmp" }
    if (startsWith(b, ascii("%PDF-"))) return { kind: "pdf" }

    const name = att.filename || ""
    const declared = (att.mimeType || "").toLowerCase()
    if (b.length > maxTextBytes) return null

    // SVG is shown only as an <img>, where it can't run scripts or load anything
    if (declared === "image/svg+xml" || /\.svg$/i.test(name)) {
        const head = new TextDecoder().decode(b.subarray(0, 1024)).replace(/^﻿/, "").trimStart()
        return head.startsWith("<") && /<svg[\s>]/i.test(new TextDecoder().decode(b)) ? { kind: "image", type: "image/svg+xml" } : null
    }

    if (textTypes.test(declared) || textNames.test(name)) {
        let text: string
        try {
            text = new TextDecoder("utf-8", { fatal: true }).decode(b)
        } catch {
            return null // not UTF-8: likely binary whatever it's called
        }
        if (text.includes("\u0000")) return null
        text = text.replace(/^﻿/, "")
        return text.length > maxTextChars
            ? { kind: "text", text: text.slice(0, maxTextChars), truncated: true }
            : { kind: "text", text, truncated: false }
    }
    return null
}

// A blob: URL of the attachment with the type its bytes showed, or null for
// text, which is shown as text. The caller revokes it.
export function previewURL(att: Attachment, preview: Preview): string | null {
    if (preview.kind === "text") return null
    const type = preview.kind === "pdf" ? "application/pdf" : preview.type
    return URL.createObjectURL(new Blob([bytesOf(att) as Uint8Array<ArrayBuffer>], { type }))
}
