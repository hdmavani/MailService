"use client";

import { useEffect, useState } from "react";
import { ArrowDown, ArrowUp, ListFilter, Loader2, Pencil, Play, Plus, Trash2, X } from "lucide-react";
import {
    MailServiceAPI,
    RulesAPI,
    notifyMailChanged,
    notifyUnreadChanged,
    type Rule,
    type RuleCondition,
    type RuleField,
    type RuleFolder,
    type RuleInput,
    type RuleOp,
    type Tag,
} from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { Dialog } from "@/components/ui/Dialog";
import { Field, FormMessage, Label, Select } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { EmptyState } from "@/components/ui/EmptyState";
import { useConfirm } from "@/components/ui/Confirm";
import { useToast } from "@/components/ui/Toast";
import { TagDot } from "@/components/tags/TagChip";

const fields: { value: RuleField; label: string }[] = [
    { value: "from", label: "From" },
    { value: "to", label: "To or Cc" },
    { value: "subject", label: "Subject" },
    { value: "body", label: "Message text" },
];
const ops: { value: RuleOp; label: string }[] = [
    { value: "contains", label: "contains" },
    { value: "not_contains", label: "doesn't contain" },
    { value: "is", label: "is" },
    { value: "ends_with", label: "ends with" },
];
const folders: { value: RuleFolder; label: string }[] = [
    { value: "", label: "Leave it where it goes" },
    { value: "inbox", label: "Inbox (never Spam or Promotions)" },
    { value: "archive", label: "Archive" },
    { value: "promotions", label: "Promotions" },
    { value: "spam", label: "Spam" },
    { value: "trash", label: "Trash" },
];

const placeholders: Record<RuleField, string> = {
    from: "name, address, or @domain.com",
    to: "an address you receive at",
    subject: "words in the subject",
    body: "words anywhere in the message",
};

// The body is tested only for whether it contains something
const bodyOps: RuleOp[] = ["contains", "not_contains"];

const blank: RuleInput = {
    name: "",
    enabled: true,
    match_all: true,
    conditions: [{ field: "from", op: "contains", value: "" }],
    actions: { folder: "archive" },
};

// One line saying what a rule does, for the list
function describe(rule: Rule, tags: Tag[]): string {
    const cond = rule.conditions
        .map((c) => `${fields.find((f) => f.value === c.field)?.label ?? c.field} ${ops.find((o) => o.value === c.op)?.label ?? c.op} “${c.value}”`)
        .join(rule.match_all ? " and " : " or ");
    const a = rule.actions;
    const acts: string[] = [];
    if (a.folder) acts.push(a.folder === "inbox" ? "keep in Inbox" : `move to ${folders.find((f) => f.value === a.folder)?.label}`);
    if (a.read) acts.push("mark read");
    if (a.favorite) acts.push("star");
    if (a.tag_id) acts.push(`tag ${tags.find((t) => t.id === a.tag_id)?.name ?? "(deleted tag)"}`);
    if (a.stop) acts.push("stop");
    return `If ${cond}: ${acts.join(", ")}`;
}

// Rules for arriving mail: this account's own, tried top to bottom
export default function RulesPage() {
    const [rules, setRules] = useState<Rule[] | null>(null);
    const [tags, setTags] = useState<Tag[]>([]);
    const [error, setError] = useState("");
    const [editing, setEditing] = useState<Rule | "new" | null>(null);
    const [running, setRunning] = useState<string | null>(null);
    const toast = useToast();
    const confirm = useConfirm();

    useEffect(() => {
        RulesAPI.list()
            .then(setRules)
            .catch((err) => {
                setRules([]);
                setError(errorMessage(err));
            });
        MailServiceAPI.listTags().then(setTags).catch(() => setTags([]));
    }, []);

    const move = async (index: number, by: number) => {
        if (!rules) return;
        const next = [...rules];
        const [r] = next.splice(index, 1);
        next.splice(index + by, 0, r);
        setRules(next);
        try {
            setRules(await RulesAPI.reorder(next.map((x) => x.id)));
        } catch (err) {
            setRules(rules);
            toast({ title: "Couldn't reorder", description: errorMessage(err), tone: "error" });
        }
    };

    const toggle = async (rule: Rule) => {
        try {
            const saved = await RulesAPI.update(rule.id, { ...rule, enabled: !rule.enabled });
            setRules((prev) => prev?.map((r) => (r.id === saved.id ? saved : r)) ?? null);
        } catch (err) {
            toast({ title: "Couldn't change the rule", description: errorMessage(err), tone: "error" });
        }
    };

    const remove = async (rule: Rule) => {
        const ok = await confirm({
            title: `Delete the rule “${rule.name}”?`,
            description: "Mail it already filed stays where it is.",
            confirmLabel: "Delete rule",
            destructive: true,
        });
        if (!ok) return;
        try {
            await RulesAPI.remove(rule.id);
            setRules((prev) => prev?.filter((r) => r.id !== rule.id) ?? null);
            toast({ title: "Rule deleted", description: rule.name });
        } catch (err) {
            toast({ title: "Couldn't delete the rule", description: errorMessage(err), tone: "error" });
        }
    };

    const run = async (rule: Rule) => {
        setRunning(rule.id);
        try {
            const { matched } = await RulesAPI.run(rule.id);
            toast({
                title: matched ? `Applied to ${matched} message${matched === 1 ? "" : "s"}` : "No messages in your inbox match",
                description: rule.name,
            });
            if (matched) {
                notifyMailChanged();
                notifyUnreadChanged();
            }
        } catch (err) {
            toast({ title: "Couldn't run the rule", description: errorMessage(err), tone: "error" });
        } finally {
            setRunning(null);
        }
    };

    return (
        <div className="space-y-6">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="max-w-xl text-[13px] leading-5 text-muted-foreground">
                    Rules run on mail as it arrives at your addresses, top first. A rule never drops mail; even
                    “Trash” keeps it in the trash. Blocked senders, and mail the server’s block list catches, always go to Spam.
                </p>
                <Button onClick={() => setEditing("new")}>
                    <Plus />
                    New rule
                </Button>
            </div>
            {error && <FormMessage>{error}</FormMessage>}

            {rules === null ? (
                <div className="flex justify-center py-12 text-muted-foreground">
                    <Loader2 className="h-5 w-5 animate-spin" />
                </div>
            ) : rules.length === 0 ? (
                <div className="rounded-xl border">
                    <EmptyState
                        icon={ListFilter}
                        title="No rules yet"
                        description="For example: archive and tag everything whose subject contains “invoice”."
                    />
                </div>
            ) : (
                <ul className="divide-y overflow-hidden rounded-xl border bg-card">
                    {rules.map((rule, i) => {
                        const tag = tags.find((t) => t.id === rule.actions.tag_id);
                        return (
                            <li key={rule.id} className="flex items-center gap-3 px-4 py-3 text-[13px]">
                                <div className="flex shrink-0 flex-col">
                                    <button type="button" onClick={() => move(i, -1)} disabled={i === 0} aria-label={`Move ${rule.name} up`}
                                        className="rounded p-0.5 text-muted-foreground hover:text-foreground disabled:opacity-30">
                                        <ArrowUp className="h-3.5 w-3.5" />
                                    </button>
                                    <button type="button" onClick={() => move(i, 1)} disabled={i === rules.length - 1} aria-label={`Move ${rule.name} down`}
                                        className="rounded p-0.5 text-muted-foreground hover:text-foreground disabled:opacity-30">
                                        <ArrowDown className="h-3.5 w-3.5" />
                                    </button>
                                </div>
                                <label className="flex shrink-0 items-center" title={rule.enabled ? "On" : "Off"}>
                                    <input type="checkbox" checked={rule.enabled} onChange={() => toggle(rule)} aria-label={`${rule.name} on`}
                                        className="h-4 w-4 accent-primary" />
                                </label>
                                <span className={`min-w-0 flex-1 ${rule.enabled ? "" : "opacity-50"}`}>
                                    <span className="flex items-center gap-1.5 truncate font-medium">
                                        {rule.name}
                                        {tag && <TagDot color={tag.color} className="h-2 w-2" />}
                                    </span>
                                    <span className="block truncate text-xs text-muted-foreground" title={describe(rule, tags)}>{describe(rule, tags)}</span>
                                </span>
                                <Button variant="ghost" size="sm" onClick={() => run(rule)} disabled={running !== null}
                                    title="Apply to the mail already in your inbox" className="text-muted-foreground">
                                    {running === rule.id ? <Loader2 className="animate-spin" /> : <Play />}
                                    Run now
                                </Button>
                                <Button variant="ghost" size="icon-sm" onClick={() => setEditing(rule)} aria-label={`Edit ${rule.name}`} className="text-muted-foreground">
                                    <Pencil />
                                </Button>
                                <Button variant="ghost" size="icon-sm" onClick={() => remove(rule)} aria-label={`Delete ${rule.name}`} className="text-muted-foreground">
                                    <Trash2 />
                                </Button>
                            </li>
                        );
                    })}
                </ul>
            )}

            {editing && (
                <RuleEditor
                    rule={editing === "new" ? null : editing}
                    tags={tags}
                    onClose={() => setEditing(null)}
                    onSaved={(saved) => {
                        setRules((prev) => {
                            const list = prev ?? [];
                            return list.some((r) => r.id === saved.id) ? list.map((r) => (r.id === saved.id ? saved : r)) : [...list, saved];
                        });
                        setEditing(null);
                        toast({ title: editing === "new" ? "Rule created" : "Rule saved", description: saved.name });
                    }}
                />
            )}
        </div>
    );
}

function RuleEditor({ rule, tags, onClose, onSaved }: {
    rule: Rule | null;
    tags: Tag[];
    onClose: () => void;
    onSaved: (rule: Rule) => void;
}) {
    const [draft, setDraft] = useState<RuleInput>(() =>
        rule ? { name: rule.name, enabled: rule.enabled, match_all: rule.match_all, conditions: rule.conditions, actions: rule.actions } : blank
    );
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");

    const setCondition = (i: number, change: Partial<RuleCondition>) =>
        setDraft((d) => ({
            ...d,
            conditions: d.conditions.map((c, j) => {
                if (j !== i) return c;
                const next = { ...c, ...change };
                // Switching to the body keeps only a test it takes
                if (next.field === "body" && !bodyOps.includes(next.op)) next.op = "contains";
                return next;
            }),
        }));
    const setActions = (change: Partial<RuleInput["actions"]>) => setDraft((d) => ({ ...d, actions: { ...d.actions, ...change } }));

    const save = async (e: React.FormEvent) => {
        e.preventDefault();
        setSaving(true);
        setError("");
        try {
            onSaved(rule ? await RulesAPI.update(rule.id, draft) : await RulesAPI.create(draft));
        } catch (err) {
            setError(errorMessage(err));
        } finally {
            setSaving(false);
        }
    };

    const a = draft.actions;
    return (
        <Dialog open onClose={onClose} title={rule ? "Edit rule" : "New rule"} className="max-w-2xl">
            <form id="rule-form" onSubmit={save} className="space-y-5">
                <Field label="Name" htmlFor="rule-name" hint="Leave it empty to name it after its first condition.">
                    <Input id="rule-name" value={draft.name} maxLength={100} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
                </Field>

                <div className="space-y-2">
                    <div className="flex flex-wrap items-center gap-2 text-[13px]">
                        <Label>When a message arrives that matches</Label>
                        <Select value={draft.match_all ? "all" : "any"} onChange={(e) => setDraft({ ...draft, match_all: e.target.value === "all" })}
                            className="w-auto" aria-label="Match all or any">
                            <option value="all">all of these</option>
                            <option value="any">any of these</option>
                        </Select>
                    </div>
                    {draft.conditions.map((c, i) => (
                        <div key={i} className="flex gap-2">
                            <Select value={c.field} onChange={(e) => setCondition(i, { field: e.target.value as RuleField })} className="w-32 shrink-0" aria-label="Field">
                                {fields.map((f) => <option key={f.value} value={f.value}>{f.label}</option>)}
                            </Select>
                            <Select value={c.op} onChange={(e) => setCondition(i, { op: e.target.value as RuleOp })} className="w-36 shrink-0" aria-label="Test">
                                {ops.filter((o) => c.field !== "body" || bodyOps.includes(o.value)).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
                            </Select>
                            <Input value={c.value} onChange={(e) => setCondition(i, { value: e.target.value })} placeholder={placeholders[c.field]}
                                aria-label="Value" maxLength={200} className="h-8 flex-1" autoCapitalize="none" spellCheck={false} />
                            <Button type="button" variant="ghost" size="icon-sm" aria-label="Remove condition" disabled={draft.conditions.length === 1}
                                onClick={() => setDraft((d) => ({ ...d, conditions: d.conditions.filter((_, j) => j !== i) }))}>
                                <X />
                            </Button>
                        </div>
                    ))}
                    {draft.conditions.length < 10 && (
                        <Button type="button" variant="ghost" size="sm"
                            onClick={() => setDraft((d) => ({ ...d, conditions: [...d.conditions, { field: "subject", op: "contains", value: "" }] }))}>
                            <Plus />
                            Add condition
                        </Button>
                    )}
                </div>

                <div className="space-y-3">
                    <Label>Then</Label>
                    <div className="grid gap-3 sm:grid-cols-2">
                        <Field label="Move to" htmlFor="rule-folder">
                            <Select id="rule-folder" value={a.folder ?? ""} onChange={(e) => setActions({ folder: e.target.value as RuleFolder })}>
                                {folders.map((f) => <option key={f.value} value={f.value}>{f.label}</option>)}
                            </Select>
                        </Field>
                        <Field label="Add tag" htmlFor="rule-tag" hint={tags.length === 0 ? "Make tags under Settings → Tags." : undefined}>
                            <Select id="rule-tag" value={a.tag_id ?? ""} onChange={(e) => setActions({ tag_id: e.target.value || undefined })}>
                                <option value="">No tag</option>
                                {tags.map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
                            </Select>
                        </Field>
                    </div>
                    <div className="flex flex-wrap gap-x-6 gap-y-2 text-[13px]">
                        {([
                            ["read", "Mark as read"],
                            ["favorite", "Star it"],
                            ["stop", "Don't try the rules below"],
                        ] as const).map(([key, label]) => (
                            <label key={key} className="flex items-center gap-2">
                                <input type="checkbox" checked={!!a[key]} onChange={(e) => setActions({ [key]: e.target.checked })} className="h-4 w-4 accent-primary" />
                                {label}
                            </label>
                        ))}
                    </div>
                </div>
                {error && <FormMessage>{error}</FormMessage>}
            </form>
            <div className="flex justify-end gap-2 pt-6">
                <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
                <Button type="submit" form="rule-form" disabled={saving}>
                    {saving && <Loader2 className="animate-spin" />}
                    {rule ? "Save" : "Create rule"}
                </Button>
            </div>
        </Dialog>
    );
}
