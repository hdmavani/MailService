// Prints one message on its own: a header (subject, from, to, date) and the
// body as the reader sees it, without the dashboard around it.
//
// The page is built in a hidden frame that can't run scripts (no
// allow-scripts) and, like the reader, loads nothing from other servers unless
// the reader already chose Show images. allow-modals is what lets the frame
// open the print dialog.

export interface PrintHeader {
    subject: string
    from: string
    to?: string
    cc?: string
    bcc?: string
    date: string
    attachments?: string[]
}

export interface PrintBody {
    // Markup for the body: the email's own <style> blocks and content, or
    // escaped plain text
    html: string
    allowRemote: boolean
}

export function escapeHtml(value: string): string {
    return value
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
}

// Our header sits above the email's own CSS, so its styles are inline and
// marked important: a newsletter's `table { … }` can't restyle it
const HEADER = "font:13px/1.5 -apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif !important;color:#0a0a0a !important"

const PRINT_CSS = `
@page{margin:16mm}
html,body{margin:0 !important;padding:0 !important;background:#fff !important;color:#0a0a0a}
body{font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;overflow-wrap:anywhere;-webkit-print-color-adjust:exact;print-color-adjust:exact}
img{max-width:100% !important;height:auto}
table{max-width:100% !important}
pre.mail-text{white-space:pre-wrap;font:inherit;margin:0}
blockquote{margin:0 0 0 .8ex;padding-left:1ex;border-left:2px solid #e5e5e5;color:#525252}
img,tr{break-inside:avoid}
`

function row(label: string, value?: string): string {
    if (!value) return ""
    return `<tr><td style="${HEADER};padding:1px 12px 1px 0 !important;color:#737373 !important;vertical-align:top;white-space:nowrap">${label}</td><td style="${HEADER};padding:1px 0 !important">${escapeHtml(value)}</td></tr>`
}

function buildDocument(header: PrintHeader, body: PrintBody): string {
    const remote = body.allowRemote ? " https: http:" : ""
    const csp = `default-src 'none'; style-src 'unsafe-inline'${remote}; img-src data: blob:${remote}; font-src data:${remote}`
    const attachments = header.attachments?.length ? header.attachments.join(", ") : undefined

    return `<!doctype html><html><head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${csp}">
<meta name="referrer" content="no-referrer">
<title>${escapeHtml(header.subject)}</title>
<style>${PRINT_CSS}</style>
</head><body>
<div style="${HEADER};border-bottom:1px solid #d4d4d4 !important;padding:0 0 12px !important;margin:0 0 18px !important">
<div style="${HEADER};font-size:18px !important;font-weight:600 !important;line-height:1.35 !important;margin:0 0 8px !important">${escapeHtml(header.subject)}</div>
<table style="border-collapse:collapse !important;border:0 !important;margin:0 !important;width:auto !important">
${row("From", header.from)}${row("To", header.to)}${row("Cc", header.cc)}${row("Bcc", header.bcc)}${row("Date", header.date)}${row("Attached", attachments)}
</table>
</div>
${body.html}
</body></html>`
}

export function printEmail(header: PrintHeader, body: PrintBody): void {
    const frame = document.createElement("iframe")
    frame.setAttribute("sandbox", "allow-same-origin allow-modals")
    frame.setAttribute("aria-hidden", "true")
    frame.tabIndex = -1
    // Off screen rather than display:none, which some browsers won't print
    frame.style.cssText = "position:fixed;right:0;bottom:0;width:0;height:0;border:0;visibility:hidden"

    let removed = false
    const remove = () => {
        if (removed) return
        removed = true
        frame.remove()
    }

    frame.addEventListener("load", () => {
        const win = frame.contentWindow
        if (!win) return remove()
        win.addEventListener("afterprint", () => setTimeout(remove, 0))
        win.focus()
        win.print()
        // Browsers that don't fire afterprint still get the frame cleaned up
        setTimeout(remove, 60_000)
    }, { once: true })

    frame.srcdoc = buildDocument(header, body)
    document.body.appendChild(frame)
}
