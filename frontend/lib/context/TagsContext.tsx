"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { MailServiceAPI, TAG_COLORS, notifyMailChanged, type Tag, type TagColor, type TagInput } from "@/lib/api";

interface TagsContextType {
    // The account's tags, by name
    tags: Tag[];
    // False until the first load answers, so "no such tag" isn't said too early
    loaded: boolean;
    byId: (id: string) => Tag | undefined;
    refresh: () => Promise<void>;
    create: (input: TagInput) => Promise<Tag>;
    update: (id: string, input: TagInput) => Promise<Tag>;
    // Deletes the tag and takes it off every message; the mail stays
    remove: (id: string) => Promise<void>;
    // A color for the next tag: the least used so far
    nextColor: () => TagColor;
}

const TagsContext = createContext<TagsContextType | undefined>(undefined);

const byName = (a: Tag, b: Tag) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" });

// The signed-in account's tags, loaded once and shared by the sidebar, the
// message list and the reading pane so they all name and color a tag alike
export function TagsProvider({ children }: { children: React.ReactNode }) {
    const [tags, setTags] = useState<Tag[]>([]);
    const [loaded, setLoaded] = useState(false);

    const refresh = useCallback(async () => {
        setTags((await MailServiceAPI.listTags()).sort(byName));
        setLoaded(true);
    }, []);

    useEffect(() => {
        refresh().catch(() => {}); // The dashboard works without tags; a later change loads them
    }, [refresh]);

    const value = useMemo<TagsContextType>(() => {
        const index = new Map(tags.map((t) => [t.id, t]));
        return {
            tags,
            loaded,
            byId: (id) => index.get(id),
            refresh,
            async create(input) {
                const created = await MailServiceAPI.createTag(input);
                setTags((list) => [...list.filter((t) => t.id !== created.id), created].sort(byName));
                return created;
            },
            async update(id, input) {
                const updated = await MailServiceAPI.updateTag(id, input);
                setTags((list) => list.map((t) => (t.id === id ? updated : t)).sort(byName));
                return updated;
            },
            async remove(id) {
                await MailServiceAPI.deleteTag(id);
                setTags((list) => list.filter((t) => t.id !== id));
                // Open lists still show the tag on their messages
                notifyMailChanged();
            },
            nextColor() {
                // Gray is the plain choice; offer the hues first
                const hues = TAG_COLORS.filter((c) => c !== "gray");
                const used = (c: TagColor) => tags.filter((t) => t.color === c).length;
                return hues.reduce((best, c) => (used(c) < used(best) ? c : best), hues[0]);
            },
        };
    }, [tags, loaded, refresh]);

    return <TagsContext.Provider value={value}>{children}</TagsContext.Provider>;
}

export function useTags() {
    const context = useContext(TagsContext);
    if (context === undefined) {
        throw new Error("useTags must be used within a TagsProvider");
    }
    return context;
}
