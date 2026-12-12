"use client";

import { useCallback, useEffect, useState } from "react";
import { DatabaseBackup, Download, Loader2 } from "lucide-react";
import { AdminAPI, type BackupStatus } from "@/lib/api";
import { errorMessage, formatBytes, formatDateTime, formatRelative } from "@/lib/format";
import { Button, buttonStyles } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Field, FormMessage } from "@/components/ui/Field";
import { Section } from "@/components/settings/Section";
import { useToast } from "@/components/ui/Toast";

// Backups and retention: maild copies the database once a day, an admin can
// download everything as one archive, and old trash and spam is deleted for good
export default function BackupsPage() {
    const toast = useToast();
    const [status, setStatus] = useState<BackupStatus | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);
    const [trash, setTrash] = useState("");
    const [spam, setSpam] = useState("");
    const [saving, setSaving] = useState(false);

    const load = useCallback(async () => {
        try {
            const s = await AdminAPI.backups();
            setStatus(s);
            setTrash(String(s.retention.trash_days));
            setSpam(String(s.retention.spam_days));
            setError(null);
        } catch (err) {
            setError(errorMessage(err));
        }
    }, []);

    useEffect(() => {
        load();
    }, [load]);

    async function backupNow() {
        setBusy(true);
        try {
            const snap = await AdminAPI.backupNow();
            toast({ title: "Backup made", description: `${snap.name} · ${formatBytes(snap.size_bytes)}` });
            await load();
        } catch (err) {
            toast({ title: "Couldn't back up", description: errorMessage(err), tone: "error" });
        } finally {
            setBusy(false);
        }
    }

    async function saveRetention(e: React.FormEvent) {
        e.preventDefault();
        const trashDays = Number(trash);
        const spamDays = Number(spam);
        if (![trashDays, spamDays].every((n) => Number.isInteger(n) && n >= 0 && n <= 3650)) {
            toast({ title: "Enter a number of days from 0 to 3650", tone: "error" });
            return;
        }
        setSaving(true);
        try {
            await AdminAPI.setRetention({ trash_days: trashDays, spam_days: spamDays });
            toast({ title: "Retention saved" });
            await load();
        } catch (err) {
            toast({ title: "Couldn't save", description: errorMessage(err), tone: "error" });
        } finally {
            setSaving(false);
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

    return (
        <div>
            <Section
                title="Daily database copies"
                description={`maild copies the database once a day and keeps the newest ${status.keep}. The copies hold every account, address, setting and message index, but not the messages themselves.`}
            >
                {!status.snapshot_dir ? (
                    <p className="rounded-lg border border-dashed px-3 py-2.5 text-[13px] leading-5 text-muted-foreground">
                        Daily copies are turned off in the server&apos;s config (<code className="font-mono text-xs">backup.disabled</code>).
                    </p>
                ) : (
                    <>
                        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                            <Button onClick={backupNow} disabled={busy}>
                                {busy ? <Loader2 className="animate-spin" aria-hidden /> : <DatabaseBackup aria-hidden />}
                                Back up now
                            </Button>
                            <span className="text-[13px] text-muted-foreground">
                                Saved on the server in <span className="font-mono">{status.snapshot_dir}</span>
                            </span>
                        </div>
                        {status.last_error && <FormMessage>The last backup failed: {status.last_error}</FormMessage>}
                        {status.snapshots.length === 0 ? (
                            <p className="text-[13px] text-muted-foreground">No copies yet. The first is made a minute after maild starts.</p>
                        ) : (
                            <ul className="divide-y rounded-lg border">
                                {status.snapshots.map((s) => (
                                    <li key={s.name} className="flex items-center gap-3 px-3 py-2 text-[13px]">
                                        <span className="min-w-0 flex-1">
                                            <span className="block truncate font-medium" title={s.name}>{formatDateTime(s.created_at)}</span>
                                            <span className="text-muted-foreground">{formatBytes(s.size_bytes)}</span>
                                        </span>
                                        <a
                                            href={`/api/admin/backups/${encodeURIComponent(s.name)}`}
                                            download
                                            className={buttonStyles({ variant: "outline", size: "sm" })}
                                        >
                                            <Download aria-hidden />
                                            Download
                                        </a>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </>
                )}
            </Section>

            <Section
                title="Full backup"
                description="Everything needed to rebuild this server on another machine: a fresh copy of the database and every stored message, as one .tar.gz file."
            >
                <div>
                    <a href="/api/admin/backups/archive" download className={buttonStyles({ variant: "outline" })}>
                        <Download aria-hidden />
                        Download full backup
                    </a>
                </div>
                <p className="text-[13px] leading-5 text-muted-foreground">
                    It doesn&apos;t include the server&apos;s config file (<span className="font-mono">maild.yaml</span>). Keep a copy
                    of it somewhere safe as well: its <code className="font-mono text-xs">cloudflare.token_key</code> is needed to
                    read the saved Cloudflare tokens, relay passwords, domain secrets and two-step sign-in keys in the database.
                </p>
            </Section>

            <Section
                title="Trash and spam"
                description="Mail in the trash or under Spam for longer than this is deleted for good, database row and stored file. 0 keeps it forever."
            >
                <form onSubmit={saveRetention} className="space-y-4">
                    <div className="grid max-w-md gap-4 sm:grid-cols-2">
                        <Field label="Empty the trash after" htmlFor="trash-days" hint="days in the trash">
                            <Input id="trash-days" type="number" min={0} max={3650} value={trash} onChange={(e) => setTrash(e.target.value)} />
                        </Field>
                        <Field label="Delete spam after" htmlFor="spam-days" hint="days since it arrived">
                            <Input id="spam-days" type="number" min={0} max={3650} value={spam} onChange={(e) => setSpam(e.target.value)} />
                        </Field>
                    </div>
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                        <Button type="submit" disabled={saving}>
                            {saving && <Loader2 className="animate-spin" aria-hidden />}
                            Save
                        </Button>
                        {status.last_purge_at && (
                            <span className="text-[13px] text-muted-foreground">
                                Last checked {formatRelative(status.last_purge_at)}
                                {status.last_purged > 0 && <> · deleted {status.last_purged}</>}
                            </span>
                        )}
                    </div>
                </form>
            </Section>
        </div>
    );
}
