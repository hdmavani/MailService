"use client"

import { useEffect, useState } from "react"
import { usePathname } from "next/navigation"
import { Menu as MenuIcon } from "lucide-react"

import { Button } from "@/components/ui/Button"
import { Brand, Sidebar } from "@/components/layout/Sidebar"
import { Banner } from "@/components/layout/Banner"
import { useNewMailWatcher } from "@/lib/newMail"

// Sidebar on the canvas, content on a raised panel beside it. Below md the
// panel fills the screen and the sidebar becomes a slide-in drawer.
export function AppShell({ children }: { children: React.ReactNode }) {
    const pathname = usePathname()
    const [navOpen, setNavOpen] = useState(false)
    // Unread count in the tab title, and notifications for new mail
    useNewMailWatcher()

    useEffect(() => setNavOpen(false), [pathname])

    return (
        <div className="flex h-dvh overflow-hidden bg-background md:bg-sidebar">
            <aside className="hidden w-[232px] shrink-0 md:flex md:flex-col">
                <Sidebar />
            </aside>

            {navOpen && (
                <div className="fixed inset-0 z-40 md:hidden">
                    <div className="absolute inset-0 bg-black/60 animate-fade-in" onClick={() => setNavOpen(false)} />
                    <aside className="absolute inset-y-0 left-0 flex w-64 flex-col border-r bg-sidebar animate-slide-in">
                        <Sidebar />
                    </aside>
                </div>
            )}

            <div className="flex min-w-0 flex-1 flex-col bg-background md:my-2 md:mr-2 md:overflow-hidden md:rounded-xl md:border">
                <header className="flex h-12 shrink-0 items-center gap-2 border-b px-3 md:hidden">
                    <Button variant="ghost" size="icon-sm" onClick={() => setNavOpen(true)} aria-label="Open navigation">
                        <MenuIcon />
                    </Button>
                    <Brand />
                </header>
                <Banner />
                <main className="min-h-0 flex-1 overflow-hidden">{children}</main>
            </div>
        </div>
    )
}
