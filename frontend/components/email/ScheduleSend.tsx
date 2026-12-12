"use client";

import { useState } from "react";
import { CalendarClock, ChevronDown, Clock, Sunrise, Sun } from "lucide-react";

import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/Button";
import { Dialog } from "@/components/ui/Dialog";
import { Input } from "@/components/ui/Input";
import { FormMessage } from "@/components/ui/Field";
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu";

// maild takes send times up to a year ahead
const MAX_AHEAD_MS = 365 * 24 * 60 * 60 * 1000;

// The next day at hour:00 local time
function tomorrowAt(hour: number): Date {
    const d = new Date();
    d.setDate(d.getDate() + 1);
    d.setHours(hour, 0, 0, 0);
    return d;
}

// The coming Monday (a week on if today is Monday) at 8:00
function nextMonday(): Date {
    const d = new Date();
    d.setDate(d.getDate() + (((8 - d.getDay()) % 7) || 7));
    d.setHours(8, 0, 0, 0);
    return d;
}

// A value for <input type="datetime-local">, in local time
function localInput(d: Date): string {
    const pad = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// The arrow beside Send: a few usual times, or one picked
export function ScheduleMenu({ onPick, disabled, className }: { onPick: (at: Date) => void; disabled?: boolean; className?: string }) {
    const [picking, setPicking] = useState(false);
    const [value, setValue] = useState("");
    const [error, setError] = useState<string | null>(null);

    const presets = [
        { label: "Tomorrow morning", at: tomorrowAt(8), icon: Sunrise },
        { label: "Tomorrow afternoon", at: tomorrowAt(13), icon: Sun },
        { label: "Monday morning", at: nextMonday(), icon: CalendarClock },
    ];

    const openPicker = () => {
        setValue(localInput(tomorrowAt(8)));
        setError(null);
        setPicking(true);
    };

    const confirm = () => {
        const at = new Date(value);
        if (Number.isNaN(at.getTime())) return setError("Pick a date and time.");
        if (at.getTime() <= Date.now()) return setError("Pick a time in the future.");
        if (at.getTime() - Date.now() > MAX_AHEAD_MS) return setError("Messages can be scheduled up to a year ahead.");
        setPicking(false);
        onPick(at);
    };

    return (
        <>
            <Menu
                side="top"
                align="start"
                trigger={
                    <Button
                        type="button"
                        disabled={disabled}
                        aria-label="Schedule send"
                        title="Schedule send"
                        className={cn("bg-brand px-1.5 text-white hover:bg-brand/90", className)}
                    >
                        <ChevronDown />
                    </Button>
                }
            >
                <p className="px-2 pb-1 pt-0.5 text-[11px] font-medium uppercase tracking-wide text-muted-foreground/80">Schedule send</p>
                {presets.map((p) => (
                    <MenuItem key={p.label} icon={p.icon} onSelect={() => onPick(p.at)}>
                        <span className="flex-1">{p.label}</span>
                        <span className="pl-3 text-xs text-muted-foreground">{formatDateTime(p.at.toISOString())}</span>
                    </MenuItem>
                ))}
                <MenuSeparator />
                <MenuItem icon={Clock} onSelect={openPicker}>
                    Pick date and time…
                </MenuItem>
            </Menu>
            <Dialog
                open={picking}
                onClose={() => setPicking(false)}
                title="Schedule send"
                description="The server sends it then, even if this browser is closed. Until then it waits under Scheduled, where you can cancel it."
                footer={
                    <>
                        <Button variant="ghost" onClick={() => setPicking(false)}>
                            Cancel
                        </Button>
                        <Button onClick={confirm}>Schedule</Button>
                    </>
                }
            >
                <Input
                    type="datetime-local"
                    value={value}
                    min={localInput(new Date())}
                    onChange={(e) => setValue(e.target.value)}
                    aria-label="Send at"
                />
                {error && <FormMessage>{error}</FormMessage>}
            </Dialog>
        </>
    );
}
