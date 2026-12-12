"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { MailServiceAPI, type Contact, type ContactInput } from "@/lib/api";

interface ContactsContextType {
    // The account's contacts, by name (those without one by address)
    contacts: Contact[];
    // False until the first load answers
    loaded: boolean;
    // The contact saved for an address, whatever its case
    byEmail: (email: string) => Contact | undefined;
    refresh: () => Promise<void>;
    create: (input: ContactInput) => Promise<Contact>;
    update: (id: string, input: ContactInput) => Promise<Contact>;
    remove: (id: string) => Promise<void>;
}

const ContactsContext = createContext<ContactsContextType | undefined>(undefined);

const label = (c: Contact) => c.name || c.email;
const byLabel = (a: Contact, b: Contact) =>
    label(a).localeCompare(label(b), undefined, { sensitivity: "base" }) || a.email.localeCompare(b.email);

// The signed-in account's address book, loaded once and shared by compose
// (which offers contacts as you type), the reader (which saves a sender) and
// Settings, so a contact saved in one shows in the others at once
export function ContactsProvider({ children }: { children: React.ReactNode }) {
    const [contacts, setContacts] = useState<Contact[]>([]);
    const [loaded, setLoaded] = useState(false);

    const refresh = useCallback(async () => {
        setContacts((await MailServiceAPI.listContacts()).sort(byLabel));
        setLoaded(true);
    }, []);

    useEffect(() => {
        refresh().catch(() => {}); // Mail works without contacts; Settings shows the error
    }, [refresh]);

    const value = useMemo<ContactsContextType>(() => {
        const index = new Map(contacts.map((c) => [c.email, c]));
        return {
            contacts,
            loaded,
            byEmail: (email) => index.get(email.trim().toLowerCase()),
            refresh,
            async create(input) {
                const created = await MailServiceAPI.createContact(input);
                setContacts((list) => [...list.filter((c) => c.id !== created.id), created].sort(byLabel));
                return created;
            },
            async update(id, input) {
                const updated = await MailServiceAPI.updateContact(id, input);
                setContacts((list) => list.map((c) => (c.id === id ? updated : c)).sort(byLabel));
                return updated;
            },
            async remove(id) {
                await MailServiceAPI.deleteContact(id);
                setContacts((list) => list.filter((c) => c.id !== id));
            },
        };
    }, [contacts, loaded, refresh]);

    return <ContactsContext.Provider value={value}>{children}</ContactsContext.Provider>;
}

export function useContacts() {
    const context = useContext(ContactsContext);
    if (context === undefined) {
        throw new Error("useContacts must be used within a ContactsProvider");
    }
    return context;
}
