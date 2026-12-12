"use client";

import { createContext, useCallback, useContext, useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import { MailServiceAPI, type Me } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/Button";

interface AuthContextType {
    me: Me;
    isAdmin: boolean;
    refresh: () => Promise<void>;
    signOut: () => void;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

// Loads the signed-in account once for the whole dashboard. Children render
// only after it is known, so pages can rely on `me` being present.
export function AuthProvider({ children }: { children: React.ReactNode }) {
    const [me, setMe] = useState<Me | null>(null);
    const [error, setError] = useState<string | null>(null);

    const refresh = useCallback(async () => {
        setMe(await MailServiceAPI.me());
    }, []);

    // Without a session, the first call answers 401 and goes to sign-in
    const load = useCallback(() => {
        setError(null);
        refresh().catch((err) => setError(errorMessage(err)));
    }, [refresh]);

    useEffect(load, [load]);

    const signOut = useCallback(() => {
        MailServiceAPI.logout()
            .catch(() => {}) // Signed out or not, go to sign-in
            .finally(() => {
                window.location.href = "/login";
            });
    }, []);

    if (!me) {
        return (
            <div className="flex h-dvh flex-col items-center justify-center gap-4 text-sm text-muted-foreground">
                {error ? (
                    <>
                        <p>Couldn&apos;t reach the server: {error}</p>
                        <Button variant="outline" size="sm" onClick={load}>Try again</Button>
                    </>
                ) : (
                    <Loader2 className="h-5 w-5 animate-spin" />
                )}
            </div>
        );
    }

    return (
        <AuthContext.Provider value={{ me, isAdmin: me.user.role === "admin", refresh, signOut }}>
            {children}
        </AuthContext.Provider>
    );
}

export function useAuth() {
    const context = useContext(AuthContext);
    if (context === undefined) {
        throw new Error("useAuth must be used within an AuthProvider");
    }
    return context;
}
