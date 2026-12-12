"use client";

import { useEffect, useState } from "react";
import { Bell, BellOff } from "lucide-react";
import { notifyState, setNotify, type NotifyState } from "@/lib/newMail";
import { Section } from "@/components/settings/Section";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";

// Desktop notifications for new mail, on this browser
export function NotificationsSection() {
    const [state, setState] = useState<NotifyState | null>(null);
    const [busy, setBusy] = useState(false);

    useEffect(() => setState(notifyState()), []);

    const toggle = async (on: boolean) => {
        setBusy(true);
        try {
            setState(await setNotify(on));
        } finally {
            setBusy(false);
        }
    };

    return (
        <Section
            title="Notifications"
            description="Show a notification on this computer when mail arrives while the dashboard is open in a background tab. The tab's title always shows how many messages are unread."
        >
            {state === "unsupported" && (
                <p className="text-[13px] leading-5 text-muted-foreground">
                    This browser can&apos;t show notifications here. They need a secure (HTTPS) address and a browser that
                    supports them.
                </p>
            )}
            {state === "denied" && (
                <p className="text-[13px] leading-5 text-muted-foreground">
                    Notifications are blocked for this site. Allow them in your browser&apos;s site settings (usually the
                    icon beside the address), then reload this page.
                </p>
            )}
            {(state === "on" || state === "off") && (
                <div className="flex flex-wrap items-center gap-3">
                    <Badge variant={state === "on" ? "default" : "outline"}>{state === "on" ? "On" : "Off"}</Badge>
                    {state === "on" ? (
                        <Button variant="outline" onClick={() => toggle(false)} disabled={busy}>
                            <BellOff />
                            Turn off
                        </Button>
                    ) : (
                        <Button onClick={() => toggle(true)} disabled={busy}>
                            <Bell />
                            Turn on notifications
                        </Button>
                    )}
                    <span className="text-[13px] text-muted-foreground">Only on this browser.</span>
                </div>
            )}
        </Section>
    );
}
