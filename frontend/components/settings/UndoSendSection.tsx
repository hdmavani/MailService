"use client";

import { useEffect, useState } from "react";
import { UNDO_SEND_CHOICES, setUndoSendSeconds, undoSendSeconds } from "@/lib/undoSend";
import { Section } from "@/components/settings/Section";
import { segmentItem, segmentTrack } from "@/components/ui/Segmented";

// How long a sent message waits so Undo can stop it, on this browser
export function UndoSendSection() {
    const [seconds, setSeconds] = useState<number | null>(null);
    useEffect(() => setSeconds(undoSendSeconds()), []);

    const pick = (n: number) => {
        setUndoSendSeconds(n);
        setSeconds(n);
    };

    return (
        <Section
            title="Undo send"
            description="After you press Send, the message waits this long so you can still stop it. The server sends it once the time is up, even if you close this tab."
        >
            {seconds !== null && (
                <div className="flex flex-wrap items-center gap-3">
                    <div className={segmentTrack} role="group" aria-label="Undo send">
                        {UNDO_SEND_CHOICES.map((n) => (
                            <button key={n} type="button" onClick={() => pick(n)} aria-pressed={seconds === n} className={segmentItem(seconds === n, "px-2.5")}>
                                {n === 0 ? "Off" : `${n} s`}
                            </button>
                        ))}
                    </div>
                    <span className="text-[13px] text-muted-foreground">Only on this browser.</span>
                </div>
            )}
        </Section>
    );
}
