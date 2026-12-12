// On-device translation with Chrome's built-in Translator and LanguageDetector
// APIs (Chrome 138+). Text never leaves the browser. Models download on first
// use, which Chrome only allows from a click, so creation happens on clicks.

type Availability = "unavailable" | "downloadable" | "downloading" | "available";

export interface Translator {
    translate(input: string): Promise<string>;
    destroy(): void;
}

interface Detector {
    detect(input: string): Promise<{ detectedLanguage: string; confidence: number }[]>;
    destroy(): void;
}

interface CreateOptions {
    monitor?: (monitor: EventTarget) => void;
}

interface BuiltInAI {
    Translator?: {
        create(options: { sourceLanguage: string; targetLanguage: string } & CreateOptions): Promise<Translator>;
    };
    LanguageDetector?: {
        availability(): Promise<Availability>;
        create(options?: CreateOptions): Promise<Detector>;
    };
}

const builtIn = () => globalThis as unknown as BuiltInAI;

// Raised when Chrome wants a fresh click before downloading a language model
export class NeedsClickError extends Error {
    constructor() {
        super("Click Translate again to download the language pack.");
    }
}

export function canTranslate(): boolean {
    return typeof window !== "undefined" && !!builtIn().Translator && !!builtIn().LanguageDetector;
}

// The reader's language as a base tag ("en" for "en-GB")
export function readerLanguage(): string {
    return (typeof navigator !== "undefined" && navigator.language ? navigator.language : "en").split("-")[0].toLowerCase();
}

export function languageName(code: string): string {
    try {
        return new Intl.DisplayNames([navigator.language], { type: "language" }).of(code) ?? code;
    } catch {
        return code;
    }
}

function within<T>(promise: Promise<T>, ms: number): Promise<T | undefined> {
    return Promise.race([promise, new Promise<undefined>((resolve) => setTimeout(resolve, ms))]);
}

function withProgress(onProgress?: (fraction: number) => void): CreateOptions {
    return {
        monitor(m) {
            m.addEventListener("downloadprogress", (e) => onProgress?.((e as ProgressEvent).loaded));
        },
    };
}

// Maps Chrome's DOMExceptions to messages worth showing; language is empty
// while detecting
function explain(err: unknown, language: string): Error {
    const name = err instanceof DOMException ? err.name : "";
    if (name === "NotAllowedError") return new NeedsClickError();
    if (name === "NotSupportedError") {
        return new Error(language
            ? `Chrome can't translate ${languageName(language)} on this device yet.`
            : "On-device translation isn't available in this browser. It needs desktop Chrome 138 or newer.");
    }
    return err instanceof Error ? err : new Error("Translation failed.");
}

// Detects the main language of text, or null when unsure. Without a click it
// only uses a detector that's already on the device, and gives up quickly.
export async function detectLanguage(
    text: string,
    fromClick: boolean,
    onProgress?: (fraction: number) => void,
): Promise<string | null> {
    const api = builtIn().LanguageDetector;
    if (!api || !text.trim()) return null;
    if (!fromClick && (await within(api.availability(), 3000)) !== "available") return null;

    let detector: Detector;
    try {
        detector = await api.create(withProgress(onProgress));
    } catch (err) {
        throw explain(err, "");
    }
    try {
        const [best] = await detector.detect(text.slice(0, 4000));
        return best && best.detectedLanguage !== "und" && best.confidence >= 0.5
            ? best.detectedLanguage.split("-")[0]
            : null;
    } finally {
        detector.destroy();
    }
}

export async function createTranslator(
    source: string,
    target: string,
    onProgress?: (fraction: number) => void,
): Promise<Translator> {
    const api = builtIn().Translator;
    if (!api) throw new Error("This browser can't translate messages.");
    try {
        return await api.create({ sourceLanguage: source, targetLanguage: target, ...withProgress(onProgress) });
    } catch (err) {
        throw explain(err, source);
    }
}

// Runs tasks with at most `limit` in flight
async function runLimited(tasks: (() => Promise<void>)[], limit: number) {
    let next = 0;
    const worker = async () => {
        while (next < tasks.length) await tasks[next++]();
    };
    await Promise.all(Array.from({ length: Math.min(limit, tasks.length) }, worker));
}

// Any letter in any script; text without one (prices, dates) needs no translating
const LETTER = new RegExp("\\p{L}", "u");

// Translates a string but keeps its leading and trailing whitespace
async function translateKeepingSpace(translator: Translator, text: string): Promise<string> {
    const [, lead, core, trail] = text.match(/^(\s*)([\s\S]*?)(\s*)$/) ?? ["", "", text, ""];
    return LETTER.test(core) ? lead + (await translator.translate(core)) + trail : text;
}

// Translates every visible text node of a document in place, so the message
// keeps its layout. Returns a function that puts the original text back.
export async function translateDocument(doc: Document, translator: Translator): Promise<() => void> {
    const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT, {
        acceptNode: (node) =>
            node.nodeValue?.trim() && !["STYLE", "SCRIPT", "NOSCRIPT"].includes(node.parentElement?.tagName ?? "")
                ? NodeFilter.FILTER_ACCEPT
                : NodeFilter.FILTER_REJECT,
    });
    const nodes: Text[] = [];
    for (let node = walker.nextNode(); node; node = walker.nextNode()) nodes.push(node as Text);

    const originals = nodes.map((node) => node.nodeValue ?? "");
    await runLimited(
        nodes.map((node, i) => async () => {
            node.nodeValue = await translateKeepingSpace(translator, originals[i]);
        }),
        4,
    );

    return () => nodes.forEach((node, i) => {
        node.nodeValue = originals[i];
    });
}

// Translates plain text line by line so paragraphs and quoting survive
export async function translateText(text: string, translator: Translator): Promise<string> {
    const lines = text.split("\n");
    const out = [...lines];
    await runLimited(
        lines.map((line, i) => async () => {
            out[i] = await translateKeepingSpace(translator, line);
        }),
        4,
    );
    return out.join("\n");
}
