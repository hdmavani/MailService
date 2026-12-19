"use client"

import { useEffect, useImperativeHandle, useMemo, useRef, useState } from "react"
import { ImageOff, Languages, Loader2, type LucideIcon } from "lucide-react"
import { hasRemoteContent, sanitizeEmailDocument } from "@/lib/sanitize"
import { checkLink, type LinkCheck } from "@/lib/tracking"
import { useConfirm } from "@/components/ui/Confirm"
import { LinkDialog } from "./LinkDialog"
import {
    canTranslate,
    createTranslator,
    detectLanguage,
    languageName,
    readerLanguage,
    translateDocument,
    translateText,
} from "@/lib/translate"
import { errorMessage } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/Button"
import { escapeHtml, type PrintBody } from "@/lib/print"

// Emails are designed for light backgrounds, so HTML bodies always render on paper.
// The frame grows to its content and never scrolls up or down itself; otherwise
// the wheel over a message would scroll the frame instead of the reading pane.
const FRAME_CSS = `
html,body{margin:0;background:#fff;color:#0a0a0a}
html{overflow-y:hidden}
body{padding:20px;font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;overflow-wrap:anywhere}
img{max-width:100%;height:auto}
table{max-width:100%}
pre{white-space:pre-wrap}
a{color:#0a0a0a;text-decoration:underline}
blockquote{margin:0 0 0 .8ex;padding-left:1ex;border-left:2px solid #e5e5e5;color:#525252}
`

function HtmlFrame({ html, allowRemote, frameRef, onLoad, onLink }: {
    html: string
    allowRemote: boolean
    frameRef: React.RefObject<HTMLIFrameElement | null>
    onLoad: () => void
    // A web link was clicked; the frame never opens one by itself
    onLink: (link: LinkCheck) => void
}) {
    const [height, setHeight] = useState(160)
    const onLoadRef = useRef(onLoad)
    onLoadRef.current = onLoad
    const onLinkRef = useRef(onLink)
    onLinkRef.current = onLink

    const doc = useMemo(() => {
        // Nothing loads from other servers (tracking pixels, web fonts) until
        // the reader asks; inline styles and embedded images always work
        const remote = allowRemote ? " https: http:" : ""
        const csp = `default-src 'none'; style-src 'unsafe-inline'${remote}; img-src data: blob:${remote}; font-src data:${remote}`
        // No DNS lookups for links ahead of a click (a tracker learns of those
        // too) and no Referer when a link does open
        const head = `<meta http-equiv="Content-Security-Policy" content="${csp}"><meta http-equiv="x-dns-prefetch-control" content="off"><meta name="referrer" content="no-referrer"><meta charset="utf-8"><base target="_blank"><style>${FRAME_CSS}</style>`
        const clean = sanitizeEmailDocument(html)
        return "<!doctype html>" + clean.replace(/<head[^>]*>/i, (tag) => tag + head)
    }, [html, allowRemote])

    // Grow the frame to its content, including images that load later and
    // translated text. Possible because the frame is same-origin; it still
    // can't run scripts.
    useEffect(() => {
        const frame = frameRef.current
        if (!frame) return
        let observer: ResizeObserver | undefined

        const measure = () => {
            const d = frame.contentDocument
            if (!d?.body) return
            // Round up and count a horizontal scrollbar (a wide email in a
            // narrow pane), so the frame never has height of its own to
            // scroll: the wheel over the message then always scrolls the pane
            const root = d.documentElement
            const content = Math.max(d.body.scrollHeight, root.scrollHeight, root.getBoundingClientRect().height)
            const scrollbar = Math.max(0, (frame.contentWindow?.innerHeight ?? 0) - root.clientHeight)
            setHeight(Math.ceil(content) + scrollbar)
            if (!observer) {
                observer = new ResizeObserver(measure)
                observer.observe(d.body)
            }
        }
        // Every web link goes through onLink first, so a tracked click can be
        // stopped. Other links (mailto:, #anchors) behave as usual.
        const intercept = (e: MouseEvent) => {
            if (e.type === "auxclick" && e.button !== 1) return
            const a = (e.target as Element | null)?.closest?.("a[href]")
            if (!a) return
            const link = checkLink(a.getAttribute("href") ?? "")
            if (!link) return
            e.preventDefault()
            onLinkRef.current(link)
        }
        let doc: Document | null = null
        const loaded = () => {
            measure()
            doc = frame.contentDocument
            doc?.addEventListener("click", intercept)
            doc?.addEventListener("auxclick", intercept)
            onLoadRef.current()
        }

        frame.addEventListener("load", loaded)
        return () => {
            frame.removeEventListener("load", loaded)
            doc?.removeEventListener("click", intercept)
            doc?.removeEventListener("auxclick", intercept)
            observer?.disconnect()
        }
    }, [doc, frameRef])

    return (
        <div className="overflow-hidden rounded-lg border bg-white">
            <iframe
                ref={frameRef}
                title="Message content"
                srcDoc={doc}
                sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
                className="block w-full"
                style={{ height }}
            />
        </div>
    )
}

function Notice({ icon: Icon, spin, action, children }: {
    icon: LucideIcon
    spin?: boolean
    action?: React.ReactNode
    children: React.ReactNode
}) {
    return (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/40 px-3 py-2 text-[13px] text-muted-foreground">
            <span className="flex items-center gap-2">
                <Icon className={cn("h-4 w-4 shrink-0", spin && "animate-spin")} />
                {children}
            </span>
            {action}
        </div>
    )
}

type Translation =
    | { status: "idle" }
    | { status: "working"; progress?: number }
    | { status: "translated"; from: string }
    | { status: "same"; language: string }
    | { status: "failed"; message: string }

interface MessageBodyProps {
    html?: string
    text?: string
    subject?: string
    // Receives the translated subject, or null when the original is back
    onSubjectTranslated?: (subject: string | null) => void
    // Lets the reader print the body as it's shown now
    printRef?: React.Ref<MessageBodyHandle>
}

export interface MessageBodyHandle {
    printable(): PrintBody
}

// Render with key={message id} so image and translation choices are per message
export function MessageBody({ html, text, subject, onSubjectTranslated, printRef }: MessageBodyProps) {
    const [allowRemote, setAllowRemote] = useState(false)
    const [link, setLink] = useState<LinkCheck | null>(null)
    const confirm = useConfirm()

    // Loading remote content is what reports an open, so it's always asked
    const showImages = async () => {
        const ok = await confirm({
            title: "Load remote images?",
            description:
                "Images can be tracking pixels. Loading them tells the sender that you opened this message, when, your IP address and roughly where you are.",
            confirmLabel: "Load images",
        })
        if (ok) setAllowRemote(true)
    }
    const remote = useMemo(() => !!html && hasRemoteContent(html), [html])

    const frameRef = useRef<HTMLIFrameElement>(null)
    const restoreRef = useRef<(() => void) | null>(null)
    const [translatedText, setTranslatedText] = useState<string | null>(null)
    const [language, setLanguage] = useState<string | null>(null)
    const [translation, setTranslation] = useState<Translation>({ status: "idle" })
    const supported = useMemo(canTranslate, [])
    const target = useMemo(readerLanguage, [])

    // Readable text for language detection. DOMParser builds an inert
    // document, so nothing in the message runs or loads here.
    const sample = useMemo(
        () => (html ? new DOMParser().parseFromString(html, "text/html").body.textContent ?? "" : text ?? ""),
        [html, text]
    )

    // Spot a foreign-language message up front if the detector is installed
    useEffect(() => {
        if (!supported) return
        let cancelled = false
        detectLanguage(sample, false)
            .then((lang) => {
                if (!cancelled && lang) setLanguage(lang)
            })
            .catch(() => undefined)
        return () => {
            cancelled = true
        }
    }, [sample, supported])

    const translate = async () => {
        const progress = (fraction: number) => setTranslation({ status: "working", progress: fraction })
        setTranslation({ status: "working" })
        try {
            const source = language ?? (await detectLanguage(sample, true, progress))
            if (!source) throw new Error("Couldn't tell which language this message is in.")
            setLanguage(source)
            if (source === target) {
                setTranslation({ status: "same", language: source })
                return
            }

            const translator = await createTranslator(source, target, progress)
            try {
                setTranslation({ status: "working" })
                if (html) {
                    const doc = frameRef.current?.contentDocument
                    if (!doc?.body) throw new Error("The message is still loading. Try again in a moment.")
                    restoreRef.current = await translateDocument(doc, translator)
                } else {
                    setTranslatedText(await translateText(text ?? "", translator))
                }
                if (subject) onSubjectTranslated?.(await translator.translate(subject))
            } finally {
                translator.destroy()
            }
            setTranslation({ status: "translated", from: source })
        } catch (err) {
            setTranslation({ status: "failed", message: errorMessage(err) })
        }
    }

    const showOriginal = () => {
        restoreRef.current?.()
        restoreRef.current = null
        setTranslatedText(null)
        onSubjectTranslated?.(null)
        setTranslation({ status: "idle" })
    }

    // Reloading the frame (after Show images) brings back the original text
    const onFrameLoad = () => {
        if (!restoreRef.current) return
        restoreRef.current = null
        onSubjectTranslated?.(null)
        setTranslation({ status: "idle" })
    }

    // What's printed is what's on screen: the frame's live document carries a
    // translation, and remote content only if the reader allowed it
    useImperativeHandle(printRef, () => ({
        printable(): PrintBody {
            if (html) {
                const doc = frameRef.current?.contentDocument ?? new DOMParser().parseFromString(sanitizeEmailDocument(html), "text/html")
                const styles = Array.from(doc.querySelectorAll("style"), (el) => el.outerHTML).join("")
                return { html: styles + (doc.body?.innerHTML ?? ""), allowRemote }
            }
            const body = (translatedText ?? text ?? "").trim()
            return { html: `<pre class="mail-text">${escapeHtml(body)}</pre>`, allowRemote: false }
        },
    }), [html, text, translatedText, allowRemote])

    const translateButton = (label: string) => (
        <Button variant="outline" size="sm" onClick={translate}>{label}</Button>
    )

    let translateBar: React.ReactNode = null
    if (supported) {
        switch (translation.status) {
            case "working":
                translateBar = (
                    <Notice icon={Loader2} spin>
                        {translation.progress !== undefined && translation.progress < 1
                            ? `Downloading language pack… ${Math.round(translation.progress * 100)}%`
                            : "Translating…"}
                    </Notice>
                )
                break
            case "translated":
                translateBar = (
                    <Notice icon={Languages} action={<Button variant="outline" size="sm" onClick={showOriginal}>Show original</Button>}>
                        Translated from {languageName(translation.from)}
                    </Notice>
                )
                break
            case "same":
                translateBar = <Notice icon={Languages}>This message is already in {languageName(translation.language)}.</Notice>
                break
            case "failed":
                translateBar = <Notice icon={Languages} action={translateButton("Translate")}>{translation.message}</Notice>
                break
            default:
                if (language && language !== target) {
                    translateBar = (
                        <Notice icon={Languages} action={translateButton(`Translate to ${languageName(target)}`)}>
                            This message is in {languageName(language)}
                        </Notice>
                    )
                } else if (!language) {
                    translateBar = (
                        <div className="flex justify-end">
                            <Button variant="ghost" size="sm" onClick={translate} className="text-muted-foreground">
                                <Languages />
                                Translate
                            </Button>
                        </div>
                    )
                }
        }
    }

    if (html) {
        return (
            <div className="space-y-3">
                {translateBar}
                {remote && !allowRemote && (
                    <Notice
                        icon={ImageOff}
                        action={<Button variant="outline" size="sm" onClick={showImages}>Show images</Button>}
                    >
                        Remote images are blocked, so the sender can&apos;t tell you opened this.
                    </Notice>
                )}
                <HtmlFrame html={html} allowRemote={allowRemote} frameRef={frameRef} onLoad={onFrameLoad} onLink={setLink} />
                <LinkDialog link={link} onClose={() => setLink(null)} />
            </div>
        )
    }

    const body = (translatedText ?? text)?.trim()
    return (
        <div className="space-y-3">
            {translateBar}
            <div className="max-w-[72ch] whitespace-pre-wrap break-words text-sm leading-[1.7] text-foreground/90">
                {body || <span className="text-muted-foreground">This message has no content.</span>}
            </div>
        </div>
    )
}
