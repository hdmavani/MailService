"use client"

import * as React from "react"
import { X } from "lucide-react"
import { cn } from "@/lib/utils"

interface DialogProps {
    open: boolean;
    onClose: () => void;
    title: string;
    description?: React.ReactNode;
    children?: React.ReactNode;
    footer?: React.ReactNode;
    className?: string;
}

export function Dialog({ open, onClose, title, description, children, footer, className }: DialogProps) {
    const titleId = React.useId();

    // Escape closes, like every other dialog on the platform
    React.useEffect(() => {
        if (!open) return;
        const onKeyDown = (e: KeyboardEvent) => {
            if (e.key === "Escape") onClose();
        };
        document.addEventListener("keydown", onKeyDown);
        return () => document.removeEventListener("keydown", onKeyDown);
    }, [open, onClose]);

    if (!open) return null;

    return (
        <div
            // Above the compose window and menus (z-50), so confirmations opened from them show on top
            className="fixed inset-0 z-[60] flex items-start justify-center overflow-y-auto bg-black/60 p-4 pt-[12vh] animate-fade-in"
            onMouseDown={(e) => {
                if (e.target === e.currentTarget) onClose();
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-labelledby={titleId}
                className={cn(
                    "w-full max-w-md rounded-xl border bg-popover text-popover-foreground shadow-2xl shadow-black/40 animate-scale-in",
                    className
                )}
            >
                <div className="flex items-start justify-between gap-4 px-5 pt-5">
                    <div className="space-y-1">
                        <h2 id={titleId} className="text-[15px] font-semibold leading-tight">{title}</h2>
                        {description && <div className="text-[13px] leading-5 text-muted-foreground">{description}</div>}
                    </div>
                    <button
                        type="button"
                        onClick={onClose}
                        aria-label="Close"
                        className="-mr-1.5 -mt-1.5 rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                    >
                        <X className="h-4 w-4" />
                    </button>
                </div>
                {children && <div className="px-5 pt-4">{children}</div>}
                {footer ? (
                    <div className="flex justify-end gap-2 px-5 pb-5 pt-6">{footer}</div>
                ) : (
                    <div className="h-5" />
                )}
            </div>
        </div>
    );
}
