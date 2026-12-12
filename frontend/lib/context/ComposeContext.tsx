"use client";

import { createContext, useContext, useState, ReactNode } from "react";
import { ComposeModal, type DraftContext, type ReplyContext } from "@/components/email/ComposeModal";

interface ComposeContextType {
    isOpen: boolean;
    openCompose: (replyContext?: ReplyContext) => void;
    // A new message already addressed, e.g. to a saved contact
    composeTo: (recipient: string) => void;
    openDraft: (draftContext: DraftContext) => void;
    closeCompose: () => void;
}

const ComposeContext = createContext<ComposeContextType | undefined>(undefined);

export function ComposeProvider({ children }: { children: ReactNode }) {
    const [isOpen, setIsOpen] = useState(false);
    const [replyContext, setReplyContext] = useState<ReplyContext | undefined>(undefined);
    const [draftContext, setDraftContext] = useState<DraftContext | undefined>(undefined);
    const [startTo, setStartTo] = useState<string | undefined>(undefined);

    const openCompose = (ctx?: ReplyContext) => {
        setDraftContext(undefined);
        setStartTo(undefined);
        setReplyContext(ctx);
        setIsOpen(true);
    };

    const composeTo = (recipient: string) => {
        setDraftContext(undefined);
        setReplyContext(undefined);
        setStartTo(recipient);
        setIsOpen(true);
    };

    const openDraft = (ctx: DraftContext) => {
        setReplyContext(undefined);
        setStartTo(undefined);
        setDraftContext(ctx);
        setIsOpen(true);
    };

    // Lists refresh through notifyMailChanged() after sends and saves,
    // so closing doesn't need to reload the page
    const closeCompose = () => {
        setIsOpen(false);
        setReplyContext(undefined);
        setDraftContext(undefined);
        setStartTo(undefined);
    };

    return (
        <ComposeContext.Provider value={{ isOpen, openCompose, composeTo, openDraft, closeCompose }}>
            {children}
            <ComposeModal isOpen={isOpen} onClose={closeCompose} replyContext={replyContext} draftContext={draftContext} startTo={startTo} onReopenDraft={openDraft} />
        </ComposeContext.Provider>
    );
}

export function useCompose() {
    const context = useContext(ComposeContext);
    if (context === undefined) {
        throw new Error("useCompose must be used within a ComposeProvider");
    }
    return context;
}
