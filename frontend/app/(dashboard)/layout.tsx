"use client"

import { AppShell } from "@/components/layout/AppShell";
import { AuthProvider } from "@/lib/context/AuthContext";
import { ComposeProvider } from "@/lib/context/ComposeContext";
import { ContactsProvider } from "@/lib/context/ContactsContext";
import { DomainProvider } from "@/lib/context/DomainContext";
import { TagsProvider } from "@/lib/context/TagsContext";

export default function DashboardLayout({
    children,
}: Readonly<{
    children: React.ReactNode;
}>) {
    // Providers load in order: account first, then that account's domains, tags
    // and contacts. Compose sits inside them all: it offers contacts as you type.
    return (
        <AuthProvider>
            <DomainProvider>
                <TagsProvider>
                    <ContactsProvider>
                        <ComposeProvider>
                            <AppShell>{children}</AppShell>
                        </ComposeProvider>
                    </ContactsProvider>
                </TagsProvider>
            </DomainProvider>
        </AuthProvider>
    );
}
