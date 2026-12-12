import DOMPurify from "dompurify";

// Email HTML is hostile input. It is sanitized before it reaches any DOM, and
// full messages are additionally rendered in a sandboxed iframe (MessageBody).

let hooked = false;

function purifier() {
    if (!hooked) {
        // Links leave the app in a new tab without a handle back to it
        DOMPurify.addHook("afterSanitizeAttributes", (node) => {
            if (node.tagName === "A") {
                node.setAttribute("target", "_blank");
                node.setAttribute("rel", "noopener noreferrer");
            }
        });
        hooked = true;
    }
    return DOMPurify;
}

const NO_FORMS = ["form", "input", "button", "textarea", "select", "option"];

// Inline styles that would let quoted content escape its box and cover the app
const ESCAPING_STYLES = ["position", "inset", "top", "right", "bottom", "left", "z-index", "transform"];

const REMOTE_URL = /^\s*(?:https?:)?\/\//i;

// A whole message document, kept with its <style> rules for iframe rendering
export function sanitizeEmailDocument(html: string): string {
    // <link>, <meta> and <base> could load or redirect around the frame's
    // policy; ping= reports a click to another server
    return purifier().sanitize(html, {
        WHOLE_DOCUMENT: true,
        FORBID_TAGS: [...NO_FORMS, "link", "meta", "base"],
        FORBID_ATTR: ["ping"],
    }) as string;
}

// A fragment that will live inside the app's own DOM (a quoted reply, a draft
// or a template). <style> is dropped since it would restyle the whole app,
// positioning styles are dropped so content can't overlay the UI, and remote
// images are dropped so opening a draft doesn't ping a sender's tracking pixel.
// Templates are the account's own writing, so they keep theirs (a logo, say).
export function sanitizeEmailFragment(html: string, { remoteImages = false } = {}): string {
    const fragment = purifier().sanitize(html, { FORBID_TAGS: [...NO_FORMS, "style"], RETURN_DOM_FRAGMENT: true });

    fragment.querySelectorAll<HTMLElement>("[style]").forEach((el) => {
        ESCAPING_STYLES.forEach((prop) => el.style.removeProperty(prop));
        if (/url\(/i.test(el.style.background) || /url\(/i.test(el.style.backgroundImage)) {
            el.style.removeProperty("background");
            el.style.removeProperty("background-image");
        }
    });
    if (!remoteImages) {
        fragment.querySelectorAll("img").forEach((img) => {
            if (REMOTE_URL.test(img.getAttribute("src") ?? "")) img.remove();
        });
    }

    const container = document.createElement("div");
    container.appendChild(fragment);
    return container.innerHTML;
}

// Pasted content carries Tailwind's --tw-* variables; mail clients ignore them
// and some drop the whole style attribute because of them
function cleanHtmlForEmail(html: string): string {
    return html
        .replace(/--tw-[^;"]+;?\s*/g, "")
        .replace(/style="\s*"/g, "")
        .replace(/style='\s*'/g, "");
}

// Inherited styles Chrome pins onto text it moves inside an editor, when lines
// are joined or HTML is inserted. They're the app theme's, not the writer's:
// near-white text from dark mode would vanish on a recipient's white page.
const THEME_STYLES = ["color", "font-size", "font-family", "line-height"];

// A contentEditable editor's HTML, ready to send or store. Inline styles that
// only repeat what the text inherits in the editor are dropped. Computed
// styles need the live editor, so removals happen on a copy.
export function editorHtml(editor: HTMLElement): string {
    const copy = editor.cloneNode(true) as HTMLElement;
    const copies = copy.querySelectorAll<HTMLElement>("[style]");

    editor.querySelectorAll<HTMLElement>("[style]").forEach((el, i) => {
        if (!el.parentElement) return;
        const own = getComputedStyle(el);
        const inherited = getComputedStyle(el.parentElement);
        for (const prop of THEME_STYLES) {
            if (el.style.getPropertyValue(prop) && own.getPropertyValue(prop) === inherited.getPropertyValue(prop)) {
                copies[i].style.removeProperty(prop);
            }
        }
        if (!copies[i].style.length) copies[i].removeAttribute("style");
    });

    return cleanHtmlForEmail(copy.innerHTML);
}

// Whether a message would load images, fonts or styles from other servers
export function hasRemoteContent(html: string): boolean {
    return /\b(?:src|srcset|background)\s*=\s*["']?\s*(?:https?:)?\/\//i.test(html)
        || /url\(\s*["']?\s*(?:https?:)?\/\//i.test(html);
}
