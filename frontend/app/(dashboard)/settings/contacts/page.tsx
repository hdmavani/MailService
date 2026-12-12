"use client";

import { useEffect, useState } from "react";
import { BookUser, Loader2, MoreHorizontal, Pencil, Plus, Search, SquarePen, Trash2 } from "lucide-react";
import { formatRecipient, type Contact } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { useCompose } from "@/lib/context/ComposeContext";
import { useContacts } from "@/lib/context/ContactsContext";
import { Avatar } from "@/components/ui/Avatar";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { FormMessage } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";
import { ContactDialog } from "@/components/contacts/ContactDialog";

// The account's address book: save people here, or from a message's sender,
// and compose offers them as you type a recipient
export default function ContactsSettingsPage() {
    const { contacts, loaded, refresh, remove } = useContacts();
    const { composeTo } = useCompose();
    const confirm = useConfirm();
    const toast = useToast();

    const [error, setError] = useState<string | null>(null);
    const [query, setQuery] = useState("");
    // The contact being edited, or "new"
    const [editing, setEditing] = useState<Contact | "new" | null>(null);

    // Pick up contacts saved in another tab, and say so if they can't be loaded
    useEffect(() => {
        refresh().catch((err) => setError(errorMessage(err)));
    }, [refresh]);

    const needle = query.trim().toLowerCase();
    const shown = needle
        ? contacts.filter((c) => `${c.name}\n${c.email}\n${c.note}`.toLowerCase().includes(needle))
        : contacts;

    async function handleDelete(contact: Contact) {
        const ok = await confirm({
            title: `Delete ${contact.name || contact.email}?`,
            description: "Mail to and from them stays where it is. They just won't be offered when you compose.",
            confirmLabel: "Delete contact",
            destructive: true,
        });
        if (!ok) return;

        try {
            await remove(contact.id);
            toast({ title: "Contact deleted", description: contact.name || contact.email });
        } catch (err) {
            toast({ title: "Couldn't delete contact", description: errorMessage(err), tone: "error" });
        }
    }

    const newButton = (
        <Button onClick={() => setEditing("new")}>
            <Plus />
            New contact
        </Button>
    );

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="max-w-xl text-[13px] text-muted-foreground">
                    Start typing a name in To, Cc or Bcc and pick the contact. To save someone who wrote to you, open
                    their message and use the button beside their name.
                </p>
                {newButton}
            </div>

            {error && <FormMessage>{error}</FormMessage>}

            {!loaded ? (
                !error && (
                    <div className="flex justify-center rounded-lg border p-8 text-muted-foreground">
                        <Loader2 className="h-5 w-5 animate-spin" />
                    </div>
                )
            ) : contacts.length === 0 ? (
                <div className="rounded-lg border">
                    <EmptyState
                        icon={BookUser}
                        title="No contacts yet"
                        description="Save the people you write to often, and pick them by name instead of typing their address."
                        action={newButton}
                    />
                </div>
            ) : (
                <>
                    <Input
                        startIcon={Search}
                        placeholder="Search contacts"
                        aria-label="Search contacts"
                        value={query}
                        onChange={(e) => setQuery(e.target.value)}
                    />
                    {shown.length === 0 ? (
                        <div className="rounded-lg border">
                            <EmptyState
                                icon={Search}
                                title="No contacts match"
                                description={<>Nothing in your contacts matches &ldquo;{query.trim()}&rdquo;.</>}
                            />
                        </div>
                    ) : (
                        <div className="divide-y rounded-lg border">
                            {shown.map((contact) => (
                                <div key={contact.id} className="flex items-center gap-3 px-4 py-2.5">
                                    <Avatar fallback={(contact.name || contact.email).slice(0, 1)} seed={contact.email} />
                                    <button
                                        type="button"
                                        onClick={() => setEditing(contact)}
                                        className="min-w-0 flex-1 text-left text-[13px] leading-5"
                                    >
                                        <p className="truncate">
                                            <span className="font-medium">{contact.name || contact.email}</span>
                                            {contact.name && <span className="ml-2 text-muted-foreground">{contact.email}</span>}
                                        </p>
                                        {contact.note && <p className="truncate text-muted-foreground">{contact.note}</p>}
                                    </button>
                                    <Button variant="outline" size="sm" onClick={() => composeTo(`${formatRecipient(contact)}, `)}>
                                        <SquarePen />
                                        Write
                                    </Button>
                                    <Menu
                                        trigger={
                                            <Button variant="ghost" size="icon-sm" aria-label={`More actions for ${contact.name || contact.email}`}>
                                                <MoreHorizontal />
                                            </Button>
                                        }
                                    >
                                        <MenuItem icon={Pencil} onSelect={() => setEditing(contact)}>Edit</MenuItem>
                                        <MenuSeparator />
                                        <MenuItem icon={Trash2} destructive onSelect={() => handleDelete(contact)}>Delete contact</MenuItem>
                                    </Menu>
                                </div>
                            ))}
                        </div>
                    )}
                    <p className="text-xs text-muted-foreground">
                        {contacts.length === 1 ? "1 contact" : `${contacts.length} contacts`}. Only you see them.
                    </p>
                </>
            )}

            {editing && (
                <ContactDialog
                    contact={editing === "new" ? null : editing}
                    onClose={() => setEditing(null)}
                    onSaved={(saved) =>
                        toast({ title: editing === "new" ? "Contact saved" : "Changes saved", description: saved.name || saved.email })
                    }
                />
            )}
        </div>
    );
}
