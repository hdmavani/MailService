"use client";

import { useEffect, useState } from "react";
import { BrandingAPI, type Branding } from "@/lib/api";
import { APP_NAME } from "@/lib/brand";

// The name and sign-in picture an admin gave the service (Settings →
// Branding). Read once per page load and shared; the built-in name stands
// in until it arrives, and whenever none is set.
const CHANGED = "mailservice:branding";

let current: Branding | null = null;
let loading: Promise<Branding> | null = null;

function load(): Promise<Branding> {
    if (!loading) {
        loading = BrandingAPI.get()
            .then((b) => (current = b))
            .catch(() => (current = { site_name: "", background: "" }));
    }
    return loading;
}

// After an admin saves, every part of the page shows the new name
export function brandingChanged(b: Branding) {
    current = b;
    loading = Promise.resolve(b);
    window.dispatchEvent(new Event(CHANGED));
}

export function useBranding(): Branding & { name: string } {
    const [b, setB] = useState<Branding | null>(current);
    useEffect(() => {
        let live = true;
        load().then((x) => live && setB(x));
        const onChange = () => setB(current);
        window.addEventListener(CHANGED, onChange);
        return () => {
            live = false;
            window.removeEventListener(CHANGED, onChange);
        };
    }, []);
    return { site_name: b?.site_name ?? "", background: b?.background ?? "", name: b?.site_name || APP_NAME };
}

// Resolves once the name is known (it never fails)
export function brandingReady(): Promise<Branding> {
    return load();
}

// The name for places outside React (the tab title, notifications)
export function siteName(): string {
    return current?.site_name || APP_NAME;
}
