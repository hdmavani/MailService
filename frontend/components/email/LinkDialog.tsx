"use client"

import { ExternalLink, ShieldAlert, ShieldCheck } from "lucide-react"
import type { LinkCheck } from "@/lib/tracking"
import { Dialog } from "@/components/ui/Dialog"
import { Button } from "@/components/ui/Button"

function open(url: string) {
    window.open(url, "_blank", "noopener,noreferrer")
}

// Asked before any link in a message opens, so the reader sees where it
// really goes and can skip the sender's click tracking
export function LinkDialog({ link, onClose }: { link: LinkCheck | null; onClose: () => void }) {
    const tracked = !!link && link.reasons.length > 0
    const cleaner = !!link && link.clean !== link.original

    return (
        <Dialog
            open={!!link}
            onClose={onClose}
            title="Open this link?"
            description={
                tracked
                    ? "Opening it as written tells the sender that you clicked, when, and from which IP address."
                    : "It opens in a new tab. The site will see your IP address, but not that you came from this mailbox."
            }
            className="max-w-lg"
            footer={
                link && (
                    <>
                        <Button variant="ghost" onClick={onClose}>Cancel</Button>
                        <Button
                            variant={cleaner ? "outline" : "default"}
                            onClick={() => {
                                open(link.original)
                                onClose()
                            }}
                            autoFocus={!cleaner}
                        >
                            {cleaner ? "Open as sent" : "Open link"}
                        </Button>
                        {cleaner && (
                            <Button
                                onClick={() => {
                                    open(link.clean)
                                    onClose()
                                }}
                                autoFocus
                            >
                                <ShieldCheck />
                                Open without tracking
                            </Button>
                        )}
                    </>
                )
            }
        >
            {link && (
                <div className="space-y-3">
                    <div className="rounded-lg border bg-muted/30 px-3 py-2.5">
                        <p className="flex items-center gap-1.5 text-[13px] font-medium">
                            <ExternalLink className="h-3.5 w-3.5 text-muted-foreground" />
                            {link.cleanHost}
                        </p>
                        <p className="mt-1 break-all font-mono text-xs leading-5 text-muted-foreground">{link.clean}</p>
                    </div>
                    {tracked && (
                        <div className="flex gap-2 rounded-lg border border-warning/25 bg-warning/10 px-3 py-2.5 text-[13px] leading-5">
                            <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-warning" />
                            <div className="space-y-1">
                                <p className="font-medium text-warning">This link is tracked</p>
                                {link.reasons.map((r) => (
                                    <p key={r} className="text-muted-foreground">{r}</p>
                                ))}
                                {cleaner && link.host !== link.cleanHost && (
                                    <p className="break-all font-mono text-xs text-muted-foreground">As sent: {link.original}</p>
                                )}
                            </div>
                        </div>
                    )}
                </div>
            )}
        </Dialog>
    )
}
