"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { AtSign, Ban, CircleCheck, Inbox, KeyRound, Loader2, MoreHorizontal, Pencil, Plus, RefreshCw, Search, ShieldCheck, ShieldOff, Trash2, UserPlus, X } from "lucide-react";
import { AdminAPI, type AdminUser, type Role } from "@/lib/api";
import { errorMessage, formatRelative } from "@/lib/format";
import { Avatar } from "@/components/ui/Avatar";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Dialog } from "@/components/ui/Dialog";
import { Field, FormMessage, Select } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { Menu, MenuItem, MenuSeparator } from "@/components/ui/Menu";
import { Table, Td, Th } from "@/components/ui/Layout";
import { CopyField } from "@/components/ui/CopyButton";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";

interface UsersPanelProps {
    users: AdminUser[];
    domains: string[]; // names an address can be on
    currentUserId: string;
    onChange: () => void;
}

// 16 characters from an alphabet without look-alikes (0/O, 1/l/I)
function generatePassword(): string {
    const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789";
    return Array.from(crypto.getRandomValues(new Uint32Array(16)), (n) => alphabet[n % alphabet.length]).join("");
}

export function UsersPanel({ users, domains, currentUserId, onChange }: UsersPanelProps) {
    const router = useRouter();
    const confirm = useConfirm();
    const toast = useToast();
    const [filter, setFilter] = useState("");
    const [creating, setCreating] = useState(false);
    const [editing, setEditing] = useState<AdminUser | null>(null);
    const [resetting, setResetting] = useState<AdminUser | null>(null);
    const [addingTo, setAddingTo] = useState<AdminUser | null>(null);

    const needle = filter.trim().toLowerCase();
    const visible = users.filter(
        (u) =>
            !needle ||
            u.username.includes(needle) ||
            u.email.toLowerCase().includes(needle) ||
            u.mailboxes.some((m) => m.includes(needle))
    );

    async function removeAddress(user: AdminUser, address: string) {
        const ok = await confirm({
            title: `Remove ${address} from ${user.username}?`,
            description: "New mail to this address is kept for administrators until you assign it again. Mail it already received stays with " + user.username + ".",
            confirmLabel: "Remove address",
            destructive: true,
        });
        if (!ok) return;
        try {
            await AdminAPI.removeMailbox(address);
            toast({ title: `${address} removed` });
            onChange();
        } catch (err) {
            toast({ title: "Couldn't remove address", description: errorMessage(err), tone: "error" });
        }
    }

    const viewMail = (user: AdminUser) =>
        router.push(`/?${new URLSearchParams({ owner: user.id, name: user.username })}`);

    async function toggleSuspended(user: AdminUser) {
        const suspending = user.status === "active";
        if (suspending) {
            const ok = await confirm({
                title: `Suspend ${user.username}?`,
                description: "They're signed out at once and can't sign in until reactivated. Mail to their addresses keeps arriving.",
                confirmLabel: "Suspend account",
                destructive: true,
            });
            if (!ok) return;
        }
        try {
            await AdminAPI.updateUser(user.id, { status: suspending ? "suspended" : "active" });
            toast({ title: suspending ? `${user.username} suspended` : `${user.username} reactivated` });
            onChange();
        } catch (err) {
            toast({ title: "Couldn't update account", description: errorMessage(err), tone: "error" });
        }
    }

    // For someone who lost their phone and their recovery codes
    async function resetTwoFactor(user: AdminUser) {
        const ok = await confirm({
            title: `Turn off two-step sign-in for ${user.username}?`,
            description: "They sign in with only their password until they turn it on again. Check that it's really them asking, since this is what someone with a stolen password would want.",
            confirmLabel: "Turn off",
            destructive: true,
        });
        if (!ok) return;
        try {
            await AdminAPI.resetTwoFactor(user.id);
            toast({ title: `Two-step sign-in is off for ${user.username}` });
            onChange();
        } catch (err) {
            toast({ title: "Couldn't turn it off", description: errorMessage(err), tone: "error" });
        }
    }

    async function remove(user: AdminUser) {
        const count = user.mailboxes.length;
        const ok = await confirm({
            title: `Delete ${user.username}?`,
            description: count
                ? `Their ${count === 1 ? "address is" : `${count} addresses are`} freed to assign to someone else. Their stored mail is kept, and only administrators can read it.`
                : "The account is removed permanently. Their stored mail is kept for administrators.",
            confirmLabel: "Delete account",
            destructive: true,
        });
        if (!ok) return;
        try {
            await AdminAPI.deleteUser(user.id);
            toast({ title: `${user.username} deleted` });
            onChange();
        } catch (err) {
            toast({ title: "Couldn't delete account", description: errorMessage(err), tone: "error" });
        }
    }

    return (
        <div className="space-y-4">
            <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                <Input
                    startIcon={Search}
                    placeholder="Filter by username, email or address"
                    value={filter}
                    onChange={(e) => setFilter(e.target.value)}
                    className="sm:w-72"
                    aria-label="Filter accounts"
                />
                <Button onClick={() => setCreating(true)}>
                    <UserPlus />
                    New account
                </Button>
            </div>

            <Table>
                <thead>
                    <tr>
                        <Th>Account</Th>
                        <Th>Addresses</Th>
                        <Th>Status</Th>
                        <Th>Last sign-in</Th>
                        <Th className="w-12" />
                    </tr>
                </thead>
                <tbody>
                    {visible.map((user) => {
                        const isSelf = user.id === currentUserId;
                        return (
                            <tr key={user.id} className="group">
                                <Td>
                                    <div className="flex items-center gap-3">
                                        <Avatar fallback={user.username.slice(0, 2)} className="h-7 w-7" />
                                        <div className="min-w-0">
                                            <div className="flex items-center gap-1.5">
                                                <span className="font-medium">{user.username}</span>
                                                {user.role === "admin" && <Badge variant="brand">Admin</Badge>}
                                                {user.two_factor && (
                                                    <span title="Signs in with a code from an authenticator app" className="text-muted-foreground">
                                                        <ShieldCheck className="h-3.5 w-3.5" aria-label="Two-step sign-in on" />
                                                    </span>
                                                )}
                                                {isSelf && <span className="text-xs text-muted-foreground">you</span>}
                                            </div>
                                            <p className="max-w-[220px] truncate text-xs text-muted-foreground">{user.email || "No email"}</p>
                                        </div>
                                    </div>
                                </Td>
                                <Td>
                                    <div className="flex max-w-[360px] flex-wrap items-center gap-1.5">
                                        {user.mailboxes.map((address) => (
                                            <span key={address} className="inline-flex items-center gap-1 rounded-md border py-0.5 pl-2 pr-1 font-mono text-xs">
                                                {address}
                                                <button
                                                    type="button"
                                                    onClick={() => removeAddress(user, address)}
                                                    className="rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground"
                                                    aria-label={`Remove ${address}`}
                                                >
                                                    <X className="h-3 w-3" />
                                                </button>
                                            </span>
                                        ))}
                                        <Button variant="ghost" size="sm" onClick={() => setAddingTo(user)} className="h-6 px-1.5 text-xs">
                                            <Plus />
                                            {user.mailboxes.length ? "Add" : "Add address"}
                                        </Button>
                                    </div>
                                </Td>
                                <Td>
                                    {user.status === "active"
                                        ? <Badge variant="success">Active</Badge>
                                        : <Badge variant="warning">Suspended</Badge>}
                                </Td>
                                <Td className="whitespace-nowrap text-muted-foreground">{formatRelative(user.last_login_at)}</Td>
                                <Td className="text-right">
                                    <Menu
                                        trigger={
                                            <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${user.username}`}>
                                                <MoreHorizontal />
                                            </Button>
                                        }
                                    >
                                        <MenuItem icon={Inbox} onSelect={() => viewMail(user)}>View mail</MenuItem>
                                        <MenuItem icon={AtSign} onSelect={() => setAddingTo(user)}>Add address</MenuItem>
                                        <MenuItem icon={Pencil} onSelect={() => setEditing(user)}>Edit account</MenuItem>
                                        <MenuItem icon={KeyRound} onSelect={() => setResetting(user)}>Reset password</MenuItem>
                                        {user.two_factor && !isSelf && (
                                            <MenuItem icon={ShieldOff} onSelect={() => resetTwoFactor(user)}>Turn off two-step sign-in</MenuItem>
                                        )}
                                        {!isSelf && (
                                            <>
                                                <MenuItem
                                                    icon={user.status === "active" ? Ban : CircleCheck}
                                                    onSelect={() => toggleSuspended(user)}
                                                >
                                                    {user.status === "active" ? "Suspend" : "Reactivate"}
                                                </MenuItem>
                                                <MenuSeparator />
                                                <MenuItem icon={Trash2} destructive onSelect={() => remove(user)}>Delete account</MenuItem>
                                            </>
                                        )}
                                    </Menu>
                                </Td>
                            </tr>
                        );
                    })}
                    {visible.length === 0 && (
                        <tr>
                            <Td colSpan={5} className="py-10 text-center text-muted-foreground">No accounts match.</Td>
                        </tr>
                    )}
                </tbody>
            </Table>

            <UserDialog
                key={editing?.id ?? (creating ? "new" : "closed")}
                open={creating || !!editing}
                user={editing}
                domains={domains}
                isSelf={editing?.id === currentUserId}
                onClose={() => {
                    setCreating(false);
                    setEditing(null);
                }}
                onSaved={(message) => {
                    setCreating(false);
                    setEditing(null);
                    toast({ title: message });
                    onChange();
                }}
            />
            <ResetPasswordDialog user={resetting} onClose={() => setResetting(null)} />
            <AddressDialog
                key={`address-${addingTo?.id ?? "closed"}`}
                user={addingTo}
                domains={domains}
                onClose={() => setAddingTo(null)}
                onSaved={(address) => {
                    toast({ title: `${address} now goes to ${addingTo?.username}` });
                    setAddingTo(null);
                    onChange();
                }}
            />
        </div>
    );
}

// Suggests whole addresses on the configured domains as the local part is typed
function AddressSuggestions({ id, value, domains }: { id: string; value: string; domains: string[] }) {
    const local = value.split("@")[0].trim();
    return (
        <datalist id={id}>
            {local && domains.map((d) => <option key={d} value={`${local}@${d}`} />)}
        </datalist>
    );
}

function UserDialog({ open, user, domains, isSelf, onClose, onSaved }: {
    open: boolean;
    user: AdminUser | null; // null when creating
    domains: string[];
    isSelf: boolean;
    onClose: () => void;
    onSaved: (message: string) => void;
}) {
    const [username, setUsername] = useState("");
    const [email, setEmail] = useState(user?.email ?? "");
    const [password, setPassword] = useState(() => generatePassword());
    const [role, setRole] = useState<Role>(user?.role ?? "user");
    const [address, setAddress] = useState("");
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        setSaving(true);
        setError(null);
        try {
            if (user) {
                await AdminAPI.updateUser(user.id, { email, role });
                onSaved(`${user.username} updated`);
            } else {
                const mailboxes = address.trim() ? [address.trim()] : [];
                const created = await AdminAPI.createUser({ username, email, password, role, mailboxes });
                onSaved(`${created.username} created — share their password securely`);
            }
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <Dialog
            open={open}
            onClose={onClose}
            title={user ? `Edit ${user.username}` : "New account"}
            description={user ? undefined : "The account can sign in right away with this password."}
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" form="user-form" disabled={saving}>
                        {saving && <Loader2 className="animate-spin" />}
                        {user ? "Save changes" : "Create account"}
                    </Button>
                </>
            }
        >
            <form id="user-form" onSubmit={handleSubmit} className="space-y-4">
                {!user && (
                    <Field label="Username" htmlFor="user-username" hint="3–32 characters: lowercase letters, digits, . _ -">
                        <Input
                            id="user-username"
                            value={username}
                            onChange={(e) => setUsername(e.target.value)}
                            autoComplete="off"
                            autoFocus
                            required
                        />
                    </Field>
                )}
                <Field label="Email" htmlFor="user-email" hint="Optional. A contact address for the person, not one they read here.">
                    <Input id="user-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@company.com" />
                </Field>
                {!user && (
                    <Field label="Password" htmlFor="user-password" hint="At least 8 characters. Shown once; copy it before creating.">
                        <div className="flex gap-2">
                            <Input
                                id="user-password"
                                value={password}
                                onChange={(e) => setPassword(e.target.value)}
                                className="font-mono"
                                autoComplete="off"
                                minLength={8}
                                required
                            />
                            <Button variant="outline" size="icon" onClick={() => setPassword(generatePassword())} title="Generate" aria-label="Generate password">
                                <RefreshCw />
                            </Button>
                        </div>
                    </Field>
                )}
                {!user && (
                    <Field
                        label="Address"
                        htmlFor="user-address"
                        hint={domains.length
                            ? "Optional. The mailbox this person reads and sends as; you can add more later."
                            : "Add a domain in Settings first to give this person an address."}
                    >
                        <Input
                            id="user-address"
                            value={address}
                            onChange={(e) => setAddress(e.target.value)}
                            list="user-address-suggestions"
                            placeholder={domains[0] ? `name@${domains[0]}` : "name@example.com"}
                            className="font-mono"
                            autoComplete="off"
                            disabled={!domains.length}
                        />
                        <AddressSuggestions id="user-address-suggestions" value={address} domains={domains} />
                    </Field>
                )}
                <Field label="Role" htmlFor="user-role" hint={isSelf ? "You can't change your own role." : undefined}>
                    <Select id="user-role" value={role} onChange={(e) => setRole(e.target.value as Role)} disabled={isSelf}>
                        <option value="user">Member: reads only their own addresses</option>
                        <option value="admin">Administrator: reads every mailbox</option>
                    </Select>
                </Field>
                {role === "admin" && !isSelf && (
                    <p className="text-[13px] text-muted-foreground">
                        Administrators manage accounts, domains and addresses, and can read and send as any address.
                    </p>
                )}
                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    );
}

function ResetPasswordDialog({ user, onClose }: { user: AdminUser | null; onClose: () => void }) {
    const [password, setPassword] = useState(() => generatePassword());
    const [saving, setSaving] = useState(false);
    const [done, setDone] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const close = () => {
        setPassword(generatePassword());
        setDone(false);
        setError(null);
        onClose();
    };

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        if (!user) return;
        setSaving(true);
        setError(null);
        try {
            await AdminAPI.resetPassword(user.id, password);
            setDone(true);
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <Dialog
            open={!!user}
            onClose={close}
            title={done ? "Password reset" : `Reset password for ${user?.username ?? ""}`}
            description={done
                ? "Share this password with them securely. It won't be shown again."
                : "Their current password stops working right away."}
            footer={done ? <Button onClick={close}>Done</Button> : (
                <>
                    <Button variant="ghost" onClick={close}>Cancel</Button>
                    <Button type="submit" form="reset-form" disabled={saving}>
                        {saving && <Loader2 className="animate-spin" />}
                        Reset password
                    </Button>
                </>
            )}
        >
            {done ? (
                <CopyField value={password} />
            ) : (
                <form id="reset-form" onSubmit={handleSubmit} className="space-y-4">
                    <Field label="New password" htmlFor="reset-password">
                        <div className="flex gap-2">
                            <Input
                                id="reset-password"
                                value={password}
                                onChange={(e) => setPassword(e.target.value)}
                                className="font-mono"
                                autoComplete="off"
                                minLength={8}
                                required
                            />
                            <Button variant="outline" size="icon" onClick={() => setPassword(generatePassword())} title="Generate" aria-label="Generate password">
                                <RefreshCw />
                            </Button>
                        </div>
                    </Field>
                    {error && <FormMessage>{error}</FormMessage>}
                </form>
            )}
        </Dialog>
    );
}

function AddressDialog({ user, domains, onClose, onSaved }: {
    user: AdminUser | null;
    domains: string[];
    onClose: () => void;
    onSaved: (address: string) => void;
}) {
    const [address, setAddress] = useState("");
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function handleSubmit(e: React.FormEvent) {
        e.preventDefault();
        if (!user) return;
        setSaving(true);
        setError(null);
        try {
            await AdminAPI.assignMailbox(user.id, address.trim());
            onSaved(address.trim().toLowerCase());
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <Dialog
            open={!!user}
            onClose={onClose}
            title={`Add an address for ${user?.username ?? ""}`}
            description="They'll read mail sent to it and can send as it. Mail it received while unassigned comes with it."
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>Cancel</Button>
                    <Button type="submit" form="address-form" disabled={saving || !domains.length}>
                        {saving && <Loader2 className="animate-spin" />}
                        Add address
                    </Button>
                </>
            }
        >
            <form id="address-form" onSubmit={handleSubmit} className="space-y-4">
                <Field
                    label="Address"
                    htmlFor="address-input"
                    hint={domains.length ? `On ${domains.join(", ")}` : "Add a domain in Settings first."}
                >
                    <Input
                        id="address-input"
                        value={address}
                        onChange={(e) => setAddress(e.target.value)}
                        list="address-suggestions"
                        placeholder={domains[0] ? `name@${domains[0]}` : "name@example.com"}
                        className="font-mono"
                        autoComplete="off"
                        autoFocus
                        required
                        disabled={!domains.length}
                    />
                    <AddressSuggestions id="address-suggestions" value={address} domains={domains} />
                </Field>
                {error && <FormMessage>{error}</FormMessage>}
            </form>
        </Dialog>
    );
}
