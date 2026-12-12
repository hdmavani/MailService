"use client";

import { useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import { StatsAPI, type ServerStats } from "@/lib/api";
import { errorMessage, formatBytes, formatNumber } from "@/lib/format";
import { FormMessage } from "@/components/ui/Field";
import { Section } from "@/components/settings/Section";
import { cn } from "@/lib/utils";

// Counts for admins: accounts, mail per day and per domain, and disk use.
// Only numbers: no addresses, senders or subjects of anyone's mail.
export default function StatsPage() {
    const [stats, setStats] = useState<ServerStats | null>(null);
    const [error, setError] = useState("");

    useEffect(() => {
        StatsAPI.get()
            .then(setStats)
            .catch((err) => setError(errorMessage(err)));
    }, []);

    if (error) return <FormMessage>{error}</FormMessage>;
    if (!stats) {
        return (
            <div className="flex justify-center py-12 text-muted-foreground">
                <Loader2 className="h-5 w-5 animate-spin" />
            </div>
        );
    }

    const { accounts, messages, disk } = stats;
    const last30 = stats.per_day.reduce((n, d) => n + d.received + d.sent, 0);
    const diskUsed = disk.total_bytes > 0 ? disk.total_bytes - disk.free_bytes : 0;

    return (
        <div>
            <Section title="Overview" description="Everything this server holds right now.">
                <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                    <Tile label="Accounts" value={formatNumber(accounts.total)}
                        note={`${formatNumber(accounts.admins)} admin${accounts.admins === 1 ? "" : "s"}${accounts.suspended ? `, ${formatNumber(accounts.suspended)} suspended` : ""}`} />
                    <Tile label="Domains" value={formatNumber(stats.domains)} note={`${formatNumber(stats.addresses)} addresses`} />
                    <Tile label="Messages" value={formatNumber(messages.total)}
                        note={`${formatNumber(messages.received)} received, ${formatNumber(messages.sent)} sent`} />
                    <Tile label="Last 30 days" value={formatNumber(last30)} note="messages in and out" />
                </div>
            </Section>

            <Section title="Mail per day" description="Received and sent over the last 30 days (UTC). Hover a day for its numbers.">
                <DailyChart days={stats.per_day} />
            </Section>

            <Section title="Domains" description="Mail stored for each domain, and its addresses.">
                {stats.per_domain.length === 0 ? (
                    <p className="text-[13px] text-muted-foreground">No domains yet.</p>
                ) : (
                    <div className="overflow-x-auto rounded-xl border">
                        <table className="w-full text-[13px]">
                            <thead className="bg-muted/40 text-left text-xs text-muted-foreground">
                                <tr>
                                    <th className="px-4 py-2 font-medium">Domain</th>
                                    <th className="px-4 py-2 text-right font-medium">Addresses</th>
                                    <th className="px-4 py-2 text-right font-medium">Messages</th>
                                    <th className="px-4 py-2 text-right font-medium">Size</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y">
                                {stats.per_domain.map((d) => (
                                    <tr key={d.domain}>
                                        <td className="px-4 py-2 font-medium">{d.domain}</td>
                                        <td className="px-4 py-2 text-right tabular-nums">{formatNumber(d.addresses)}</td>
                                        <td className="px-4 py-2 text-right tabular-nums">{formatNumber(d.messages)}</td>
                                        <td className="px-4 py-2 text-right tabular-nums">{formatBytes(d.bytes)}</td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                )}
            </Section>

            <Section title="Disk" description="Mail files and the database, and the space left where mail is stored.">
                <div className="grid grid-cols-2 gap-3 lg:grid-cols-3">
                    <Tile label="Mail" value={formatBytes(disk.mail_bytes)} />
                    <Tile label="Database" value={formatBytes(disk.database_bytes)} />
                    {disk.total_bytes > 0 && (
                        <Tile label="Free space" value={formatBytes(disk.free_bytes)} note={`of ${formatBytes(disk.total_bytes)}`} />
                    )}
                </div>
                {disk.total_bytes > 0 && (
                    <div>
                        <div
                            className="h-2 overflow-hidden rounded-full bg-muted"
                            role="meter"
                            aria-label="Disk used"
                            aria-valuemin={0}
                            aria-valuemax={100}
                            aria-valuenow={Math.round((diskUsed / disk.total_bytes) * 100)}
                        >
                            <div
                                className={cn("h-full rounded-full", diskUsed / disk.total_bytes > 0.9 ? "bg-warning" : "bg-brand")}
                                style={{ width: `${(diskUsed / disk.total_bytes) * 100}%` }}
                            />
                        </div>
                        <p className="mt-1.5 text-xs text-muted-foreground">
                            {Math.round((diskUsed / disk.total_bytes) * 100)}% of the disk is used
                            {diskUsed / disk.total_bytes > 0.9 && ": add space or shorten how long trash and spam are kept (Backups)"}.
                        </p>
                    </div>
                )}
            </Section>
        </div>
    );
}

function Tile({ label, value, note }: { label: string; value: string; note?: string }) {
    return (
        <div className="rounded-xl border bg-card px-4 py-3">
            <p className="text-xs text-muted-foreground">{label}</p>
            <p className="mt-1 text-2xl font-semibold tabular-nums tracking-tight">{value}</p>
            {note && <p className="mt-0.5 text-xs text-muted-foreground">{note}</p>}
        </div>
    );
}

// Stacked bars, one per day: received at the base, sent above it, a 2px gap
// between them. The legend names both; hovering or focusing a day shows its
// numbers, and the table below the chart has every day.
function DailyChart({ days }: { days: ServerStats["per_day"] }) {
    const [active, setActive] = useState<number | null>(null);
    const peak = Math.max(0, ...days.map((d) => d.received + d.sent));
    const max = Math.max(1, peak);
    const height = 160;
    const shown = active !== null ? days[active] : null;
    const label = (date: string) =>
        new Date(date + "T00:00:00Z").toLocaleDateString(undefined, { month: "short", day: "numeric", timeZone: "UTC" });

    return (
        <div>
            <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <span className="flex items-center gap-1.5">
                    <span className="h-2.5 w-2.5 rounded-sm bg-brand" aria-hidden /> Received
                </span>
                <span className="flex items-center gap-1.5">
                    <span className="h-2.5 w-2.5 rounded-sm bg-foreground/35" aria-hidden /> Sent
                </span>
                <span className="ml-auto tabular-nums text-foreground" aria-live="polite">
                    {shown ? `${label(shown.date)}: ${formatNumber(shown.received)} received, ${formatNumber(shown.sent)} sent` : `Busiest day: ${formatNumber(peak)}`}
                </span>
            </div>
            <div className="relative border-b" style={{ height }} onMouseLeave={() => setActive(null)}>
                {/* A recessive midline for scale */}
                <div className="pointer-events-none absolute inset-x-0 top-1/2 border-t border-dashed border-border/70" aria-hidden />
                <span className="pointer-events-none absolute right-0 top-1/2 -translate-y-full pb-0.5 text-[10px] tabular-nums text-muted-foreground">
                    {formatNumber(Math.round(max / 2))}
                </span>
                <div className="absolute inset-0 flex items-end gap-[2px]">
                    {days.map((d, i) => {
                        const rec = (d.received / max) * height;
                        const sent = (d.sent / max) * height;
                        return (
                            // The whole column is the hover target, not just the bar
                            <button
                                key={d.date}
                                type="button"
                                className={cn("flex h-full min-w-0 flex-1 flex-col justify-end rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", active === i && "bg-accent/60")}
                                onMouseEnter={() => setActive(i)}
                                onFocus={() => setActive(i)}
                                onBlur={() => setActive(null)}
                                aria-label={`${label(d.date)}: ${d.received} received, ${d.sent} sent`}
                            >
                                {sent > 0 && <span className="mx-auto block w-full max-w-4 rounded-t-[4px] bg-foreground/35" style={{ height: Math.max(sent, 2) }} />}
                                {sent > 0 && rec > 0 && <span className="block h-[2px] shrink-0" />}
                                {rec > 0 && (
                                    <span className={cn("mx-auto block w-full max-w-4 bg-brand", sent > 0 ? "" : "rounded-t-[4px]")} style={{ height: Math.max(rec, 2) }} />
                                )}
                            </button>
                        );
                    })}
                </div>
            </div>
            <div className="mt-1.5 flex justify-between text-[11px] tabular-nums text-muted-foreground">
                <span>{label(days[0].date)}</span>
                <span>{label(days[days.length - 1].date)}</span>
            </div>
            <details className="mt-3 text-[13px]">
                <summary className="cursor-pointer text-xs text-muted-foreground hover:text-foreground">Show as a table</summary>
                <table className="mt-2 w-full max-w-sm text-[13px]">
                    <thead className="text-left text-xs text-muted-foreground">
                        <tr>
                            <th className="py-1 font-medium">Day</th>
                            <th className="py-1 text-right font-medium">Received</th>
                            <th className="py-1 text-right font-medium">Sent</th>
                        </tr>
                    </thead>
                    <tbody>
                        {[...days].reverse().map((d) => (
                            <tr key={d.date}>
                                <td className="py-0.5">{label(d.date)}</td>
                                <td className="py-0.5 text-right tabular-nums">{formatNumber(d.received)}</td>
                                <td className="py-0.5 text-right tabular-nums">{formatNumber(d.sent)}</td>
                            </tr>
                        ))}
                    </tbody>
                </table>
            </details>
        </div>
    );
}
