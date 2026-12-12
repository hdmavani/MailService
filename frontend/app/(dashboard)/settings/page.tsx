"use client";

import { useState } from "react";
import { Loader2 } from "lucide-react";
import { MailServiceAPI } from "@/lib/api";
import { errorMessage, formatDate } from "@/lib/format";
import { useAuth } from "@/lib/context/AuthContext";
import { Field, FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { Button } from "@/components/ui/Button";
import { Badge } from "@/components/ui/Badge";
import { CopyButton } from "@/components/ui/CopyButton";
import { useToast } from "@/components/ui/Toast";
import { Section } from "@/components/settings/Section";
import { TwoFactorSection } from "@/components/settings/TwoFactorSection";
import { NotificationsSection } from "@/components/settings/NotificationsSection";
import { UndoSendSection } from "@/components/settings/UndoSendSection";

export default function AccountSettingsPage() {
    return (
        <div>
            <AddressesSection />
            <ProfileSection />
            <PasswordSection />
            <TwoFactorSection />
            <NotificationsSection />
            <UndoSendSection />
        </div>
    );
}


function AddressesSection() {
    const { me, isAdmin } = useAuth();
    const addresses = me.mailboxes.map((m) => m.address);

    return (
        <Section
            title="Addresses"
            description={isAdmin
                ? "As an administrator you read every mailbox and can send as any address on a configured domain."
                : "You read mail sent to these addresses and can send as them. Ask an administrator to add or change one."}
        >
            {addresses.length ? (
                <ul className="divide-y rounded-lg border">
                    {addresses.map((address) => (
                        <li key={address} className="flex items-center justify-between gap-3 py-1 pl-3 pr-1">
                            <span className="truncate font-mono text-[13px]">{address}</span>
                            <CopyButton value={address} />
                        </li>
                    ))}
                </ul>
            ) : (
                <p className="rounded-lg border border-dashed px-3 py-2.5 text-[13px] text-muted-foreground">
                    {isAdmin ? "No addresses are assigned to your own account." : "No addresses are assigned to you yet."}
                </p>
            )}
        </Section>
    );
}

function ProfileSection() {
    const { me, refresh } = useAuth();
    const toast = useToast();
    const [email, setEmail] = useState(me.user.email);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        setSaving(true);
        setError(null);
        try {
            await MailServiceAPI.updateProfile({ email });
            await refresh();
            toast({ title: "Profile saved" });
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <Section title="Profile" description={`Member since ${formatDate(me.user.created_at)}.`}>
            <form onSubmit={handleSubmit} className="space-y-4">
                <div className="grid gap-4 lg:grid-cols-2">
                    <Field label="Username" htmlFor="profile-username" hint="Usernames can't be changed.">
                        <Input id="profile-username" value={me.user.username} disabled />
                    </Field>
                    <Field label="Contact email" htmlFor="profile-email" hint="Where an administrator can reach you.">
                        <Input
                            id="profile-email"
                            type="email"
                            value={email}
                            onChange={(e) => setEmail(e.target.value)}
                            placeholder="you@company.com"
                        />
                    </Field>
                </div>
                <div className="flex items-center gap-2 text-[13px] text-muted-foreground">
                    Role
                    <Badge variant={me.user.role === "admin" ? "brand" : "outline"}>
                        {me.user.role === "admin" ? "Administrator" : "Member"}
                    </Badge>
                </div>
                {error && <FormMessage>{error}</FormMessage>}
                <Button type="submit" disabled={saving || email === me.user.email}>
                    {saving && <Loader2 className="animate-spin" />}
                    Save profile
                </Button>
            </form>
        </Section>
    );
}

function PasswordSection() {
    const toast = useToast();
    const [oldPassword, setOldPassword] = useState("");
    const [newPassword, setNewPassword] = useState("");
    const [confirmPassword, setConfirmPassword] = useState("");
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        setError(null);

        if (newPassword !== confirmPassword) {
            setError("The new passwords don't match.");
            return;
        }

        setLoading(true);
        try {
            await MailServiceAPI.changePassword(oldPassword, newPassword);
            setOldPassword("");
            setNewPassword("");
            setConfirmPassword("");
            toast({ title: "Password updated", description: "You're signed out everywhere else." });
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setLoading(false);
        }
    }

    return (
        <Section title="Password" description="Use at least 8 characters. You'll stay signed in on this device.">
            <form onSubmit={handleSubmit} className="space-y-4">
                <Field label="Current password" htmlFor="pw-current">
                    <Input
                        id="pw-current"
                        type="password"
                        autoComplete="current-password"
                        value={oldPassword}
                        onChange={(e) => setOldPassword(e.target.value)}
                        required
                    />
                </Field>
                <div className="grid gap-4 lg:grid-cols-2">
                    <Field label="New password" htmlFor="pw-new">
                        <Input
                            id="pw-new"
                            type="password"
                            autoComplete="new-password"
                            minLength={8}
                            value={newPassword}
                            onChange={(e) => setNewPassword(e.target.value)}
                            required
                        />
                    </Field>
                    <Field label="Confirm new password" htmlFor="pw-confirm">
                        <Input
                            id="pw-confirm"
                            type="password"
                            autoComplete="new-password"
                            minLength={8}
                            value={confirmPassword}
                            onChange={(e) => setConfirmPassword(e.target.value)}
                            required
                        />
                    </Field>
                </div>
                {error && <FormMessage>{error}</FormMessage>}
                <Button type="submit" disabled={loading || !oldPassword || !newPassword}>
                    {loading && <Loader2 className="animate-spin" />}
                    Update password
                </Button>
            </form>
        </Section>
    );
}
