"use client"

import * as React from "react"
import { CheckCircle2, AlertCircle, X } from "lucide-react"
import { cn } from "@/lib/utils"

interface ToastInput {
    title: string
    description?: string
    tone?: "default" | "error"
    // A button in the toast (Undo); pressing it closes the toast
    action?: { label: string; onClick: () => void }
    // How long it stays, in ms (default 4 s)
    duration?: number
}

interface ToastItem extends ToastInput {
    id: number
}

const ToastContext = React.createContext<((toast: ToastInput) => void) | null>(null)

const TOAST_DURATION_MS = 4000

export function ToastProvider({ children }: { children: React.ReactNode }) {
    const [toasts, setToasts] = React.useState<ToastItem[]>([])
    const nextId = React.useRef(0)

    const dismiss = React.useCallback((id: number) => {
        setToasts((current) => current.filter((t) => t.id !== id))
    }, [])

    const toast = React.useCallback((input: ToastInput) => {
        const id = ++nextId.current
        setToasts((current) => [...current.slice(-2), { ...input, id }])
        setTimeout(() => dismiss(id), input.duration ?? TOAST_DURATION_MS)
    }, [dismiss])

    return (
        <ToastContext.Provider value={toast}>
            {children}
            <div aria-live="polite" className="pointer-events-none fixed bottom-4 left-1/2 z-[60] flex w-full max-w-sm -translate-x-1/2 flex-col gap-2 px-4 sm:left-auto sm:right-4 sm:translate-x-0 sm:px-0">
                {toasts.map((t) => (
                    <div
                        key={t.id}
                        className="pointer-events-auto flex items-start gap-3 rounded-lg border bg-popover px-3.5 py-3 text-popover-foreground shadow-xl shadow-black/20 animate-slide-up"
                    >
                        {t.tone === "error"
                            ? <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-destructive" />
                            : <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />}
                        <div className="min-w-0 flex-1">
                            <p className="text-[13px] font-medium">{t.title}</p>
                            {t.description && (
                                <p className={cn("mt-0.5 text-[13px]", t.tone === "error" ? "text-destructive" : "text-muted-foreground")}>
                                    {t.description}
                                </p>
                            )}
                        </div>
                        {t.action && (
                            <button
                                type="button"
                                onClick={() => {
                                    dismiss(t.id)
                                    t.action?.onClick()
                                }}
                                className="-my-1 shrink-0 rounded-md px-2 py-1 text-[13px] font-medium text-brand hover:bg-brand/10"
                            >
                                {t.action.label}
                            </button>
                        )}
                        <button
                            type="button"
                            onClick={() => dismiss(t.id)}
                            aria-label="Dismiss"
                            className="rounded p-0.5 text-muted-foreground hover:text-foreground"
                        >
                            <X className="h-3.5 w-3.5" />
                        </button>
                    </div>
                ))}
            </div>
        </ToastContext.Provider>
    )
}

export function useToast() {
    const toast = React.useContext(ToastContext)
    if (!toast) throw new Error("useToast must be used within a ToastProvider")
    return toast
}
