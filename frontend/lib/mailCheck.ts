"use client";

import { useEffect, useRef } from "react";

// How often an open, visible tab looks for new mail
export const MAIL_CHECK_INTERVAL_MS = 30_000;

// Returning to the tab fires visibilitychange and focus together; one check
// covers both
const MIN_GAP_MS = 3_000;

// Calls check whenever new mail may be waiting: on an interval while the tab
// is visible, and the moment the person comes back to it (switching tabs or
// windows, waking the computer, reconnecting, or returning with Back).
// Browsers slow or freeze timers in background tabs, so the interval alone
// would leave a returning reader looking at old mail.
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

        const timer = setInterval(run, MAIL_CHECK_INTERVAL_MS);
        document.addEventListener("visibilitychange", run);
        window.addEventListener("focus", run);
        window.addEventListener("online", run);
        window.addEventListener("pageshow", run);
        return () => {
            clearInterval(timer);
            document.removeEventListener("visibilitychange", run);
            window.removeEventListener("focus", run);
            window.removeEventListener("online", run);
            window.removeEventListener("pageshow", run);
        };
    }, []);
}
