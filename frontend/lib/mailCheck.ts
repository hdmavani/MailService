"use client";

import { useEffect, useRef } from "react";

// How often an open, visible tab looks for new mail
export const MAIL_CHECK_INTERVAL_MS = 30_000;

// Returning to the tab fires visibilitychange and focus together; one check
// covers both
const MIN_GAP_MS = 3_000;

// The server also says at once when mail arrives, over one Server-Sent Events
// stream per tab (GET /api/events). The stream only says that something
// arrived; the listeners reload through the usual API. If it can't be opened
// (an old server, a proxy that buffers), the interval still finds new mail.
type ArrivalListener = (folder: string) => void;
const arrivalListeners = new Set<ArrivalListener>();
let source: EventSource | null = null;
let reopenTimer: ReturnType<typeof setTimeout> | null = null;

function openStream() {
    if (source || typeof window === "undefined" || typeof EventSource === "undefined") return;
    const es = new EventSource("/api/events");
    source = es;
    es.addEventListener("mail", (ev) => {
        let folder = "inbox";
        try {
            folder = JSON.parse((ev as MessageEvent).data).folder || folder;
        } catch {
            // An arrival all the same
        }
        arrivalListeners.forEach((fn) => fn(folder));
    });
    // The browser reconnects by itself after a dropped stream; one it gave
    // up on (refused, signed out) is tried again a minute later
    es.onerror = () => {
        if (es.readyState !== EventSource.CLOSED) return;
        es.close();
        if (source === es) source = null;
        if (!reopenTimer && arrivalListeners.size > 0) {
            reopenTimer = setTimeout(() => {
                reopenTimer = null;
                if (arrivalListeners.size > 0) openStream();
            }, 60_000);
        }
    };
}

// Calls fn with the folder of each message that arrives for this account
// while the dashboard is open. Returns the unsubscribe function.
export function onMailArrival(fn: ArrivalListener): () => void {
    arrivalListeners.add(fn);
    openStream();
    return () => {
        arrivalListeners.delete(fn);
        if (arrivalListeners.size === 0) {
            source?.close();
            source = null;
            if (reopenTimer) clearTimeout(reopenTimer);
            reopenTimer = null;
        }
    };
}

// Calls check whenever new mail may be waiting: on an interval while the tab
// is visible, and the moment the person comes back to it (switching tabs or
// windows, waking the computer, reconnecting, or returning with Back).
// Browsers slow or freeze timers in background tabs, so the interval alone
// would leave a returning reader looking at old mail. Mail the server reports
// arriving is fetched at once while the tab is visible.
export function useMailCheck(check: () => void) {
    const latest = useRef(check);
    latest.current = check;

    useEffect(() => {
        let last = Date.now();
        const run = () => {
            if (document.visibilityState !== "visible") return;
            const now = Date.now();
            if (now - last < MIN_GAP_MS) return;
            last = now;
            latest.current();
        };

        // Several messages arriving together cost one reload
        let pending: ReturnType<typeof setTimeout> | null = null;
        const arrived = () => {
            if (document.visibilityState !== "visible" || pending) return;
            pending = setTimeout(() => {
                pending = null;
                last = Date.now();
                latest.current();
            }, 300);
        };
        const unsubscribe = onMailArrival(arrived);

        const timer = setInterval(run, MAIL_CHECK_INTERVAL_MS);
        document.addEventListener("visibilitychange", run);
        window.addEventListener("focus", run);
        window.addEventListener("online", run);
        window.addEventListener("pageshow", run);
        return () => {
            unsubscribe();
            if (pending) clearTimeout(pending);
            clearInterval(timer);
            document.removeEventListener("visibilitychange", run);
            window.removeEventListener("focus", run);
            window.removeEventListener("online", run);
            window.removeEventListener("pageshow", run);
        };
    }, []);
}
