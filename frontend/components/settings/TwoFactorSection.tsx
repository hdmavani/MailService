"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Download, KeyRound, Loader2, ShieldCheck } from "lucide-react";
import { MailServiceAPI, type TwoFactorSetup, type TwoFactorStatus } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { useAuth } from "@/lib/context/AuthContext";
import { Section } from "@/components/settings/Section";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { CopyButton, CopyField } from "@/components/ui/CopyButton";
import { Dialog } from "@/components/ui/Dialog";
import { Field, FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { useToast } from "@/components/ui/Toast";

// Two-step sign-in: after the password, sign-in asks for a code from an
// authenticator app (Google Authenticator, 1Password, Authy, …), or one of
// the recovery codes saved when it was turned on.
export function TwoFactorSection() {
    const { refresh: refreshMe } = useAuth();
    const toast = useToast();
    const [status, setStatus] = useState<TwoFactorStatus | null>(null);
    const [error, setError] = useState<string | null>(null);
    // Turning it on: password → scan and confirm → recovery codes
    const [setup, setSetup] = useState<TwoFactorSetup | null>(null);
    const [askPassword, setAskPassword] = useState(false);
    const [codes, setCodes] = useState<string[] | null>(null);
    // Turning it off, or new recovery codes: both ask for password and code
    const [confirming, setConfirming] = useState<"disable" | "codes" | null>(null);

    const load = useCallback(() => {
        MailServiceAPI.twoFactorStatus()
            .then(setStatus)
            .catch((err) => setError(errorMessage(err)));
    }, []);
    useEffect(load, [load]);

    const finishSetup = (recoveryCodes: string[]) => {
        setSetup(null);
        setCodes(recoveryCodes);
        load();
        refreshMe().catch(() => {});
        toast({ title: "Two-step sign-in is on", description: "You're signed out everywhere else." });
    };

    return (
        <Section
            title="Two-step sign-in"
            description="After your password, sign-in asks for a code from an authenticator app on your phone, so a stolen password alone isn't enough."
        >
            {error && <FormMessage>{error}</FormMessage>}
            {!status && !error && <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" aria-label="Loading" />}

            {codes ? (
                <RecoveryCodes codes={codes} onDone={() => setCodes(null)} />
            ) : setup ? (
                <ConfirmSetup setup={setup} onCancel={() => setSetup(null)} onEnabled={finishSetup} />
            ) : status && !status.enabled ? (
                <div className="space-y-4">
                    <p className="flex items-center gap-2 text-[13px]">
                        <Badge variant="outline">Off</Badge>
                        <span className="text-muted-foreground">Sign-in asks only for your password.</span>
                    </p>
                    <Button onClick={() => setAskPassword(true)}>
                        <ShieldCheck />
                        Turn on two-step sign-in
                    </Button>
                </div>
            ) : status?.enabled ? (
                <div className="space-y-4">
                    <p className="flex flex-wrap items-center gap-2 text-[13px]">
                        <Badge>On</Badge>
                        <span className="text-muted-foreground">Sign-in asks for a code from your authenticator app.</span>
                    </p>
                    <p className={status.recovery_codes_left <= 3 ? "text-[13px] text-destructive" : "text-[13px] text-muted-foreground"}>
                        {status.recovery_codes_left === 0
                            ? "You have no recovery codes left. Make new ones so a lost phone doesn't lock you out."
                            : `${status.recovery_codes_left} recovery ${status.recovery_codes_left === 1 ? "code" : "codes"} left.`}
                    </p>
                    <div className="flex flex-wrap gap-2">
                        <Button variant="outline" onClick={() => setConfirming("codes")}>
                            <KeyRound />
                            New recovery codes
                        </Button>
                        <Button variant="outline" onClick={() => setConfirming("disable")}>
                            Turn off
                        </Button>
                    </div>
                </div>
            ) : null}

            <PasswordDialog
                open={askPassword}
                onClose={() => setAskPassword(false)}
                onReady={(s) => {
                    setAskPassword(false);
                    setSetup(s);
                }}
            />
            <ConfirmDialog
                mode={confirming}
                onClose={() => setConfirming(null)}
                onDone={(newCodes) => {
                    const mode = confirming;
                    setConfirming(null);
                    load();
                    refreshMe().catch(() => {});
                    if (newCodes) setCodes(newCodes);
                    else if (mode === "disable") toast({ title: "Two-step sign-in is off" });
                }}
            />
        </Section>
    );
}

// Step 1: the password again, so a session left open can't turn this on and
// lock its owner out
function PasswordDialog({ open, onClose, onReady }: {
    open: boolean;
    onClose: () => void;
    onReady: (setup: TwoFactorSetup) => void;
}) {
    const [password, setPassword] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (open) {
            setPassword("");
            setError(null);
        }
    }, [open]);

    const submit = async (e: React.FormEvent) => {
        e.preventDefault();
        setBusy(true);
        setError(null);
        try {
            onReady(await MailServiceAPI.setupTwoFactor(password));
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onClose={onClose} title="Turn on two-step sign-in" description="Confirm your password to continue.">
            <form onSubmit={submit} className="space-y-4">
                <Field label="Password" htmlFor="tf-password">
                    <Input
                        id="tf-password"
                        type="password"
                        autoComplete="current-password"
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        autoFocus
                        required
                    />
                </Field>
                {error && <FormMessage>{error}</FormMessage>}
                <div className="flex justify-end gap-2">
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" disabled={busy || !password}>
                        {busy && <Loader2 className="animate-spin" />}
                        Continue
                    </Button>
                </div>
            </form>
        </Dialog>
    );
}

// Step 2: add the account to the app, then prove it with a code
function ConfirmSetup({ setup, onCancel, onEnabled }: {
    setup: TwoFactorSetup;
    onCancel: () => void;
    onEnabled: (codes: string[]) => void;
}) {
    const [code, setCode] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const codeRef = useRef<HTMLInputElement>(null);

    const submit = async (e: React.FormEvent) => {
        e.preventDefault();
        setBusy(true);
        setError(null);
        try {
            const res = await MailServiceAPI.enableTwoFactor(code.trim());
            onEnabled(res.recovery_codes);
        } catch (err) {
            setError(errorMessage(err));
            requestAnimationFrame(() => codeRef.current?.select());
        } finally {
            setBusy(false);
        }
    };

    return (
        <form onSubmit={submit} className="space-y-5">
            <ol className="list-decimal space-y-2 pl-5 text-[13px] leading-5">
                <li>Open an authenticator app on your phone, such as Google Authenticator, Microsoft Authenticator, 1Password or Authy.</li>
                <li>Add an account and scan this code.</li>
                <li>Enter the six-digit code the app shows.</li>
            </ol>
            <div className="flex flex-col gap-5 sm:flex-row sm:items-start">
                {/* A white margin around the code, so it scans in dark mode too */}
                <img
                    src={setup.qr}
                    alt="QR code to scan with your authenticator app"
                    width={180}
                    height={180}
                    className="h-[180px] w-[180px] shrink-0 rounded-lg bg-white p-2 [image-rendering:pixelated]"
                />
                <div className="min-w-0 flex-1 space-y-4">
                    <div className="space-y-1.5">
                        <p className="text-[13px] text-muted-foreground">Can't scan it? Type this key into the app instead:</p>
                        <CopyField value={setup.secret} />
                    </div>
                    <Field label="Code from the app" htmlFor="tf-code">
                        <Input
                            ref={codeRef}
                            id="tf-code"
                            value={code}
                            onChange={(e) => setCode(e.target.value)}
                            autoComplete="one-time-code"
                            inputMode="numeric"
                            pattern="[0-9 ]*"
                            maxLength={7}
                            placeholder="123456"
                            className="max-w-[12rem] tabular-nums tracking-widest"
                            autoFocus
                            required
                        />
                    </Field>
                </div>
            </div>
            {error && <FormMessage>{error}</FormMessage>}
            <div className="flex gap-2">
                <Button type="submit" disabled={busy || code.trim().length < 6}>
                    {busy && <Loader2 className="animate-spin" />}
                    Turn on
                </Button>
                <Button variant="ghost" onClick={onCancel}>Cancel</Button>
            </div>
        </form>
    );
}

// Step 3: the recovery codes, shown this once
function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
    const text = codes.join("\n");
    const download = () => {
        const url = URL.createObjectURL(new Blob([
            `Recovery codes for ${window.location.host}\nEach code works once, in place of a code from your authenticator app.\n\n${text}\n`,
        ], { type: "text/plain" }));
        const a = document.createElement("a");
        a.href = url;
        a.download = `recovery-codes-${window.location.hostname}.txt`;
        a.click();
        URL.revokeObjectURL(url);
    };

    return (
        <div className="space-y-4">
            <FormMessage tone="success">
                Save these recovery codes somewhere safe, like a password manager. If you lose your phone, each one
                signs you in once. They won&apos;t be shown again.
            </FormMessage>
            <ul className="grid max-w-md grid-cols-2 gap-x-6 gap-y-1.5 rounded-lg border bg-muted/40 px-4 py-3 font-mono text-[13px]">
                {codes.map((c) => (
                    <li key={c}>{c}</li>
                ))}
            </ul>
            <div className="flex flex-wrap items-center gap-2">
                <span className="inline-flex items-center gap-1 text-[13px] text-muted-foreground">
                    <CopyButton value={text} label="Copy all codes" /> Copy
                </span>
                <Button variant="outline" size="sm" onClick={download}>
                    <Download />
                    Download
                </Button>
                <Button size="sm" onClick={onDone}>I saved them</Button>
            </div>
        </div>
    );
}

// Turning it off, or making new recovery codes: password and a code
function ConfirmDialog({ mode, onClose, onDone }: {
    mode: "disable" | "codes" | null;
    onClose: () => void;
    onDone: (codes?: string[]) => void;
}) {
    const [password, setPassword] = useState("");
    const [code, setCode] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (mode) {
            setPassword("");
            setCode("");
            setError(null);
        }
    }, [mode]);

    const submit = async (e: React.FormEvent) => {
        e.preventDefault();
        setBusy(true);
        setError(null);
        try {
            if (mode === "disable") {
                await MailServiceAPI.disableTwoFactor(password, code.trim());
                onDone();
            } else {
                const res = await MailServiceAPI.newRecoveryCodes(password, code.trim());
                onDone(res.recovery_codes);
            }
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog
            open={mode !== null}
            onClose={onClose}
            title={mode === "disable" ? "Turn off two-step sign-in" : "New recovery codes"}
            description={mode === "disable"
                ? "Sign-in will ask only for your password."
                : "Your current recovery codes stop working."}
        >
            <form onSubmit={submit} className="space-y-4">
                <Field label="Password" htmlFor="tfc-password">
                    <Input
                        id="tfc-password"
                        type="password"
                        autoComplete="current-password"
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        autoFocus
                        required
                    />
                </Field>
                <Field label="Code from your app, or a recovery code" htmlFor="tfc-code">
                    <Input
                        id="tfc-code"
                        value={code}
                        onChange={(e) => setCode(e.target.value)}
                        autoComplete="one-time-code"
                        autoCapitalize="none"
                        spellCheck={false}
                        required
                    />
                </Field>
                {error && <FormMessage>{error}</FormMessage>}
                <div className="flex justify-end gap-2">
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" variant={mode === "disable" ? "destructive" : "default"} disabled={busy || !password || !code.trim()}>
                        {busy && <Loader2 className="animate-spin" />}
                        {mode === "disable" ? "Turn off" : "Make new codes"}
                    </Button>
                </div>
            </form>
        </Dialog>
    );
}
