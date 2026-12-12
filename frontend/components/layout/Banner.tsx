"use client"

import { useEffect, useState } from "react"
import { AlertTriangle, Info, X } from "lucide-react"
import { BrandingAPI, type Banner as BannerData } from "@/lib/api"
import { cn } from "@/lib/utils"

// The admins' announcement (Settings → Branding), above the mail. Closing it
// hides that announcement in this browser; a new one shows again.
const DISMISSED_KEY = "mailservice.banner.dismissed"
export const BANNER_CHANGED = "mailservice:banner"

export function Banner() {
    const [banner, setBanner] = useState<BannerData | null>(null)
    const [dismissed, setDismissed] = useState<string | null>(null)

    useEffect(() => {
        setDismissed(localStorage.getItem(DISMISSED_KEY))
        const load = () => BrandingAPI.banner().then(setBanner).catch(() => {})
        void load()
        window.addEventListener(BANNER_CHANGED, load)
        return () => window.removeEventListener(BANNER_CHANGED, load)
    }, [])

    if (!banner?.text || banner.id === dismissed) return null
    const warning = banner.level === "warning"
    const Icon = warning ? AlertTriangle : Info
    const close = () => {
        localStorage.setItem(DISMISSED_KEY, banner.id)
        setDismissed(banner.id)
    }

    return (
        <div
            role={warning ? "alert" : "status"}
            className={cn(
                "flex shrink-0 items-start gap-2.5 border-b px-4 py-2 text-[13px] leading-5",
                warning ? "bg-warning/10 text-foreground" : "bg-brand/10 text-foreground"
            )}
        >
            <Icon className={cn("mt-0.5 h-4 w-4 shrink-0", warning ? "text-warning" : "text-brand")} aria-hidden />
            {/* Plain text: line breaks kept, nothing rendered as HTML */}
            <p className="min-w-0 flex-1 whitespace-pre-line break-words">{banner.text}</p>
            <button
                type="button"
                onClick={close}
                aria-label="Close announcement"
                className="-mr-1 flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-background/60 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
                <X className="h-4 w-4" />
            </button>
        </div>
    )
}
