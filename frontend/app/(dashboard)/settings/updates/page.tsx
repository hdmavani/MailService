"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowUpCircle, CheckCircle2, ExternalLink, Loader2, RefreshCw } from "lucide-react";
import { UpdatesAPI, type UpdateStatus } from "@/lib/api";
import { errorMessage, formatDateTime, formatRelative } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { Badge } from "@/components/ui/Badge";
import { FormMessage } from "@/components/ui/Field";
import { Section } from "@/components/settings/Section";
import { useToast } from "@/components/ui/Toast";
import { useConfirm } from "@/components/ui/Confirm";

// How often the page asks how an update is going; maild restarts during it,
// so failed requests in between are expected
const POLL_MS = 3000;

// Updates, for admins: the installed version, the latest release on GitHub,
// installing it, and automatic updates. maild never replaces itself; the root
// updater install.sh set up on the server does, with a backup first and a
// rollback if the new version doesn't start.
export default function UpdatesPage() {
    const toast = useToast();
    const confirm = useConfirm();
    const [status, setStatus] = useState<UpdateStatus | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [checking, setChecking] = useState(false);
    const [starting, setStarting] = useState(false);
    const [savingAuto, setSavingAuto] = useState(false);
    // The server stopped answering while it restarts into the new version
    const [restarting, setRestarting] = useState(false);
    // The version this page was loaded with: once the server runs another,
    // the dashboard itself is new too and should be reloaded
    const loadedWith = useRef<string | null>(null);

    const check = useCallback(async (quiet = false) => {
        setChecking(true);
        try {
            setStatus(await UpdatesAPI.check());
        } catch (err) {
            if (!quiet) toast({ title: "Couldn't check for updates", description: errorMessage(err), tone: "error" });
        } finally {
            setChecking(false);
        }
    }, [toast]);

    useEffect(() => {
        UpdatesAPI.status()
            .then((s) => {
                setStatus(s);
                loadedWith.current = s.current;
                // Look on GitHub when nothing has been checked since maild started
                if (!s.checked_at && s.can_check) {
                    check(true);
                }
            })
            .catch((err) => setError(errorMessage(err)));
    }, [check]);

    const job = status?.job;
    const active = job?.state === "requested" || job?.state === "running";

    // While an update runs, ask how it is going until it ends
    useEffect(() => {
        if (!active) return;
        const timer = window.setInterval(async () => {
            try {
                const s = await UpdatesAPI.status();
                setRestarting(false);
                setStatus(s);
                if (s.job?.state === "succeeded") {
                    toast({ title: `Updated to ${s.current}` });
                } else if (s.job?.state === "failed") {
                    toast({ title: "The update didn't go through", description: s.job.message, tone: "error" });
                }
            } catch {
                setRestarting(true);
            }
        }, POLL_MS);
        return () => window.clearInterval(timer);
    }, [active, toast]);

    async function install() {
        const latest = status?.latest;
        if (!latest) return;
        const ok = await confirm({
            title: `Update to ${latest.version}?`,
            description:
                "The server backs up the database and config, installs the new version and restarts. Mail can't be read or received for about a minute; Cloudflare retries anything that arrives meanwhile. If the new version doesn't start, the previous one is put back.",
            confirmLabel: "Update now",
        });
        if (!ok) return;
        setStarting(true);
        try {
            setStatus(await UpdatesAPI.install(latest.version));
        } catch (err) {
            toast({ title: "Couldn't start the update", description: errorMessage(err), tone: "error" });
        } finally {
            setStarting(false);
        }
    }

    async function setAuto(on: boolean) {
        setSavingAuto(true);
        try {
            setStatus(await UpdatesAPI.setAuto(on));
            toast({ title: on ? "Automatic updates on" : "Automatic updates off" });
        } catch (err) {
            toast({ title: "Couldn't save", description: errorMessage(err), tone: "error" });
        } finally {
            setSavingAuto(false);
        }
    }

    if (error) return <FormMessage>{error}</FormMessage>;
    if (!status) {
        return (
            <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" aria-hidden /> Loading…
            </p>
        );
    }

    const latest = status.latest;
    const newDashboard = loadedWith.current !== null && status.current !== loadedWith.current;

    return (
        <div>
            <Section title="Installed version" description="The version of MailService this server runs.">
                <div className="flex flex-wrap items-center gap-3">
                    <span className="font-mono text-lg font-semibold">{status.current}</span>
                    {latest && !status.update_available && (
                        <Badge variant="success"><CheckCircle2 className="h-3 w-3" aria-hidden /> Up to date</Badge>
                    )}
                    {status.update_available && <Badge variant="brand">Update available</Badge>}
                </div>
                {newDashboard && (
                    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-success/30 bg-success/5 px-3 py-2.5 text-[13px]">
                        <span className="flex-1">The server now runs {status.current}. Reload to use its dashboard.</span>
                        <Button size="sm" onClick={() => window.location.reload()}>Reload</Button>
                    </div>
                )}
                {status.reason && (
                    <p className="rounded-lg border border-dashed px-3 py-2.5 text-[13px] leading-5 text-muted-foreground">{status.reason}</p>
                )}
            </Section>

            <Section
                title="Latest release"
                description="New versions are published on GitHub. Only full releases are offered, never drafts or pre-releases."
            >
                <div className={status.can_check ? "flex flex-wrap items-center gap-x-4 gap-y-2" : "hidden"}>
                    <Button variant="outline" onClick={() => check()} disabled={checking || active}>
                        {checking ? <Loader2 className="animate-spin" aria-hidden /> : <RefreshCw aria-hidden />}
                        Check for updates
                    </Button>
                    {status.checked_at && (
                        <span className="text-[13px] text-muted-foreground">Checked {formatRelative(status.checked_at)}</span>
                    )}
                </div>
                {status.check_error && <FormMessage>{status.check_error}</FormMessage>}

                {latest && (
                    <div className="space-y-3 rounded-xl border p-4">
                        <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                            <span className="font-mono text-[15px] font-semibold">{latest.version}</span>
                            {latest.name && latest.name !== latest.version && <span className="text-[13px]">{latest.name}</span>}
                            {latest.published_at && (
                                <span className="text-[13px] text-muted-foreground">published {formatDateTime(latest.published_at)}</span>
                            )}
                            {latest.url && (
                                <a href={latest.url} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 text-[13px] text-brand hover:underline">
                                    Release page <ExternalLink className="h-3 w-3" aria-hidden />
                                </a>
                            )}
                        </div>
                        {latest.notes && (
                            <details className="text-[13px]" open={status.update_available}>
                                <summary className="cursor-pointer text-muted-foreground">What&apos;s new</summary>
                                <div className="mt-2 max-h-72 overflow-y-auto whitespace-pre-wrap break-words rounded-md bg-muted/40 p-3 leading-5">
                                    {latest.notes}
                                </div>
                            </details>
                        )}
                        {status.update_available && latest.problem && <FormMessage>{latest.problem}</FormMessage>}
                        {status.update_available && status.supported && latest.installable && !active && (
                            <Button onClick={install} disabled={starting}>
                                {starting ? <Loader2 className="animate-spin" aria-hidden /> : <ArrowUpCircle aria-hidden />}
                                Update to {latest.version}
                            </Button>
                        )}
                    </div>
                )}

                {job && <JobReport job={job} restarting={restarting} />}
            </Section>

            <Section
                title="Automatic updates"
                description="The server looks for a new release every 6 hours and installs it once it has been out for a day, with the same backup and rollback as updating by hand."
            >
                <label className="flex cursor-pointer items-start gap-2.5 rounded-md border px-3 py-2.5">
                    <input
                        type="checkbox"
                        className="mt-0.5"
                        checked={status.auto}
                        disabled={savingAuto || (!status.supported && !status.auto)}
                        onChange={(e) => setAuto(e.target.checked)}
                    />
                    <span className="space-y-0.5">
                        <span className="block text-[13px] font-medium">Install new releases automatically</span>
                        <span className="block text-xs leading-5 text-muted-foreground">
                            The server restarts for about a minute when it updates. A release that fails to install is put back and isn&apos;t tried again on its own.
                        </span>
                    </span>
                </label>
                {!status.supported && status.reason && (
                    <p className="text-xs leading-5 text-muted-foreground">
                        Can&apos;t be turned on here yet: {status.reason}
                    </p>
                )}
            </Section>
        </div>
    );
}

// What the updater on the server last did
function JobReport({ job, restarting }: { job: NonNullable<UpdateStatus["job"]>; restarting: boolean }) {
    if (job.state === "requested" || job.state === "running") {
        return (
            <div className="flex items-start gap-2.5 rounded-lg border border-brand/30 bg-brand/5 px-3 py-2.5 text-[13px] leading-5">
                <Loader2 className="mt-0.5 h-4 w-4 shrink-0 animate-spin text-brand" aria-hidden />
                <span>
                    {job.state === "requested" ? "Starting the update" : "Installing"}
                    {job.to && <>{job.state === "requested" ? " to " : " "}{job.to}</>}…{" "}
                    {restarting
                        ? "The server is restarting; this page reconnects by itself."
                        : "This takes about a minute, and the server restarts during it. You can leave this page."}
                </span>
            </div>
        );
    }
    const when = job.finished_at ?? job.started_at;
    if (job.state === "succeeded") {
        return (
            <p className="text-[13px] text-muted-foreground">
                Last update: {job.from ? `${job.from} → ` : ""}{job.to}{when && <>, {formatDateTime(when)}</>}.
            </p>
        );
    }
    return (
        <div className="space-y-2">
            <FormMessage>
                The update{job.to && <> to {job.to}</>} didn&apos;t go through{when && <> ({formatDateTime(when)})</>}: {job.message}
            </FormMessage>
            {job.log && (
                <details className="text-[13px]">
                    <summary className="cursor-pointer text-muted-foreground">Updater output</summary>
                    <pre className="mt-2 max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-md bg-muted/40 p-3 font-mono text-xs leading-5">{job.log}</pre>
                </details>
            )}
        </div>
    );
}
