"use client";

import { useEffect, useRef } from "react";
import { usePathname } from "next/navigation";
import { MAIL_CHANGED, MailServiceAPI, UNREAD_CHANGED, type Email } from "@/lib/api";
import { brandingReady, siteName } from "@/lib/branding";
import { decodeMimeWords, displayName } from "@/lib/format";
import { onMailArrival, useMailCheck } from "@/lib/mailCheck";

// Desktop notifications are this browser's choice, not the account's: they
// are asked for here and kept in localStorage
const PREF_KEY = "mailservice.notifications";

// A background tab still looks for new mail this often (browsers may slow
// it to about once a minute anyway)
const BACKGROUND_CHECK_MS = 60_000;

export type NotifyState = "unsupported" | "denied" | "off" | "on";

// Notifications need a secure origin (HTTPS or localhost) and browser support
export function notifyState(): NotifyState {
    if (typeof window === "undefined" || !("Notification" in window) || !window.isSecureContext) return "unsupported";
    if (Notification.permission === "denied") return "denied";
    if (Notification.permission !== "granted") return "off";
    return localStorage.getItem(PREF_KEY) === "on" ? "on" : "off";
}

// Turns notifications on (asking the browser's permission first, which must
// happen from a click) or off. Returns the state it ended in.
export async function setNotify(on: boolean): Promise<NotifyState> {
    if (!on) {
        localStorage.removeItem(PREF_KEY);
        return notifyState();
    }
    if (notifyState() === "unsupported") return "unsupported";
    const permission = await Notification.requestPermission();
    if (permission === "granted") localStorage.setItem(PREF_KEY, "on");
    return notifyState();
}

// Keeps the tab title's unread count current and, when this browser turned
// notifications on, shows one for mail that arrives while the tab is in the
// background. Mounted once, in the dashboard shell.
export function useNewMailWatcher() {
    const pathname = usePathname();
    const count = useRef(0);
    // Newest arrival already known, so each message is announced once; the
    // first check only learns it, so opening the dashboard announces nothing
    const newest = useRef<number | null>(null);

    const applyTitle = () => {
        const name = siteName();
        document.title = count.current > 0 ? `(${count.current}) ${name}` : name;
    };

    const check = useRef(async () => {});
    check.current = async () => {
        try {
            count.current = await MailServiceAPI.unreadCount();
            applyTitle();
        } catch {
            return; // a missed check leaves the last count
        }
        if (notifyState() !== "on" && newest.current !== null) return;
        try {
            const res = await MailServiceAPI.listEmails({ folder: "inbox", unread: true, limit: 10 });
            const unread = res.emails ?? [];
            const known = newest.current;
            // Times may carry any offset, so they're compared as instants
            const at = (e: Email) => Date.parse(e.received_at) || 0;
            const top = unread.reduce((max, e) => Math.max(max, at(e)), 0);
            if (known === null || top > known) newest.current = top;
            if (known === null || notifyState() !== "on" || document.visibilityState === "visible") return;
            announce(unread.filter((e) => at(e) > known));
        } catch {
            // Try again next time
        }
    };

    // Now, on every change made in this tab, when the reader comes back, and
    // on an interval while the tab is in the background
    useEffect(() => {
        const run = () => void check.current();
        run();
        window.addEventListener(UNREAD_CHANGED, run);
        window.addEventListener(MAIL_CHANGED, run);
        const timer = setInterval(() => {
            if (document.visibilityState !== "visible") run();
        }, BACKGROUND_CHECK_MS);
        // In the background, the server's word that inbox mail arrived brings
        // the notification at once (a visible tab is reloaded by useMailCheck)
        let pending: ReturnType<typeof setTimeout> | null = null;
        const unsubscribe = onMailArrival((folder) => {
            if (folder !== "inbox" || document.visibilityState === "visible" || pending) return;
            pending = setTimeout(() => {
                pending = null;
                run();
            }, 300);
        });
        return () => {
            unsubscribe();
            if (pending) clearTimeout(pending);
            window.removeEventListener(UNREAD_CHANGED, run);
            window.removeEventListener(MAIL_CHANGED, run);
            clearInterval(timer);
        };
    }, []);
    useMailCheck(() => void check.current());

    // Moving between pages can reset the title; put the count back. The
    // service's own name may arrive after the first count.
    useEffect(applyTitle, [pathname]);
    useEffect(() => {
        void brandingReady().then(applyTitle);
        window.addEventListener("mailservice:branding", applyTitle);
        return () => window.removeEventListener("mailservice:branding", applyTitle);
    }, []);
}

function announce(arrived: Email[]) {
    if (!arrived.length) return;
    const show = (title: string, body: string, tag: string) => {
        const n = new Notification(title, { body, tag, icon: "/apple-touch-icon.png" });
        n.onclick = () => {
            window.focus();
            if (window.location.pathname !== "/") window.location.assign("/");
            n.close();
        };
    };
    if (arrived.length > 3) {
        show(`${arrived.length} new messages`, siteName(), "mailservice-new");
        return;
    }
    for (const e of arrived) {
        const subject = decodeMimeWords(e.subject) || "(no subject)";
        // A sign-in code is what the reader came for; it leads
        show(displayName(decodeMimeWords(e.sender)) || "New message", e.code ? `Code ${e.code} · ${subject}` : subject, e.id);
    }
}
