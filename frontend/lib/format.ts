import { format, formatDistanceToNowStrict, isThisYear, isToday } from "date-fns";

function toDate(value: string): Date | null {
    const d = new Date(value);
    return isNaN(d.getTime()) || d.getFullYear() < 1970 ? null : d;
}

export function formatBytes(bytes: number): string {
    if (!bytes || bytes < 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    const value = bytes / Math.pow(1024, i);
    return `${i === 0 || value >= 10 ? Math.round(value) : value.toFixed(1)} ${units[i]}`;
}

export function formatNumber(n: number): string {
    return new Intl.NumberFormat().format(n);
}

// Compact timestamp for lists: time today, date this year, full date otherwise
export function formatListDate(value: string): string {
    const d = toDate(value);
    if (!d) return "";
    if (isToday(d)) return format(d, "h:mm a");
    if (isThisYear(d)) return format(d, "MMM d");
    return format(d, "MMM d, yyyy");
}

export function formatDateTime(value: string): string {
    const d = toDate(value);
    return d ? format(d, "EEE, MMM d, yyyy 'at' h:mm a") : "";
}

export function formatDate(value: string): string {
    const d = toDate(value);
    return d ? format(d, "MMM d, yyyy") : "";
}

export function formatRelative(value?: string | null): string {
    const d = value ? toDate(value) : null;
    if (!d) return "Never";
    return Date.now() - d.getTime() < 60_000 ? "just now" : formatDistanceToNowStrict(d, { addSuffix: true });
}

// Decodes RFC 2047 encoded-words ("=?UTF-8?B?...?=") the server left as-is,
// typically in charsets it doesn't know; the browser's TextDecoder knows most.
// Words that still can't be decoded are kept as they are.
export function decodeMimeWords(value: string): string {
    if (!value || !value.includes("=?")) return value;
    return value
        .replace(/\?=\s+=\?/g, "?==?") // whitespace between adjacent words isn't part of the text
        .replace(/=\?([^?]+)\?([bBqQ])\?([^?]*)\?=/g, (word, charset: string, encoding: string, text: string) => {
            try {
                const binary = encoding.toUpperCase() === "B"
                    ? atob(text)
                    : text.replace(/_/g, " ").replace(/=([0-9A-Fa-f]{2})/g, (_, hex: string) => String.fromCharCode(parseInt(hex, 16)));
                const bytes = Uint8Array.from(binary, (c) => c.charCodeAt(0));
                return new TextDecoder(charset.split("*")[0]).decode(bytes);
            } catch {
                return word;
            }
        });
}

// Splits `"Jane Doe" <jane@example.com>` into its parts
export function parseAddress(value: string): { name: string; address: string } {
    const match = value.match(/^\s*"?([^"<]*?)"?\s*<([^>]+)>\s*$/);
    if (match) return { name: match[1].trim(), address: match[2].trim() };
    return { name: "", address: value.trim() };
}

export function displayName(value: string): string {
    const { name, address } = parseAddress(decodeMimeWords(value));
    return name || address || "Unknown";
}

export function initials(value: string): string {
    const name = displayName(value).replace(/@.*/, "");
    const parts = name.split(/[\s._-]+/).filter(Boolean);
    return ((parts[0]?.[0] ?? "?") + (parts[1]?.[0] ?? "")).toUpperCase();
}

export function errorMessage(err: unknown): string {
    if (err instanceof Error && err.message) return err.message;
    return "Something went wrong";
}
