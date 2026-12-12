"use client";

import { useCallback, useEffect, useState } from "react";
import { Loader2, ShieldOff } from "lucide-react";
import { AdminAPI, MailServiceAPI, type AdminUser, type Domain } from "@/lib/api";
import { errorMessage, formatNumber } from "@/lib/format";
import { useAuth } from "@/lib/context/AuthContext";
import { EmptyState } from "@/components/ui/EmptyState";
import { FormMessage } from "@/components/ui/Field";
import { StatGroup, StatTile } from "@/components/ui/Layout";
import { UsersPanel } from "./UsersPanel";

interface AdminData {
    users: AdminUser[];
    domains: Domain[];
}

export function AdminConsole() {
    const { me, isAdmin, refresh } = useAuth();

    const [data, setData] = useState<AdminData | null>(null);
    const [error, setError] = useState<string | null>(null);

    const load = useCallback(async () => {
        try {
            const [users, domains] = await Promise.all([AdminAPI.listUsers(), MailServiceAPI.listDomains()]);
            setData({ users, domains });
            setError(null);
        } catch (err) {
            setError(errorMessage(err));
        }
    }, []);

    // An admin may change their own addresses here, which /api/me reports too
    const onChange = useCallback(() => {
        load();
        refresh().catch(() => {});
    }, [load, refresh]);

    useEffect(() => {
        if (isAdmin) load();
    }, [isAdmin, load]);

    if (!isAdmin) {
        return (
            <div className="flex justify-center py-16">
                <EmptyState icon={ShieldOff} title="Administrators only" description="Your account doesn't have access to this page." />
            </div>
        );
    }

    const active = data?.users.filter((u) => u.status === "active") ?? [];
    const addresses = data?.users.reduce((sum, u) => sum + u.mailboxes.length, 0) ?? 0;

    return (
        // Shown inside the settings layout, which gives the page its title
        <div>
                <div>
                    <StatGroup>
                    <StatTile
                        label="Accounts"
                        value={data ? formatNumber(data.users.length) : "–"}
                        hint={data ? `${formatNumber(active.length)} active` : undefined}
                    />
                    <StatTile label="Addresses" value={data ? formatNumber(addresses) : "–"} hint="assigned to accounts" />
                    <StatTile label="Domains" value={data ? formatNumber(data.domains.length) : "–"} hint="on this server" />
                    </StatGroup>
                </div>

                <div className="mt-8">
                    {error && <FormMessage>Couldn&apos;t load admin data: {error}</FormMessage>}
                    {!data && !error && (
                        <div className="flex justify-center py-16 text-muted-foreground">
                            <Loader2 className="h-5 w-5 animate-spin" />
                        </div>
                    )}
                    {data && (
                        <UsersPanel
                            users={data.users}
                            domains={data.domains.map((d) => d.name)}
                            currentUserId={me.user.id}
                            onChange={onChange}
                        />
                    )}
                </div>
        </div>
    );
}
