"use client"

import * as React from "react"
import { Dialog } from "@/components/ui/Dialog"
import { Button } from "@/components/ui/Button"

interface ConfirmOptions {
    title: string
    description?: React.ReactNode
    confirmLabel?: string
    destructive?: boolean
}

type ConfirmFn = (options: ConfirmOptions) => Promise<boolean>

const ConfirmContext = React.createContext<ConfirmFn | null>(null)

// Promise-based replacement for window.confirm:
//   if (!(await confirm({ title: "Delete user?", destructive: true }))) return
export function ConfirmProvider({ children }: { children: React.ReactNode }) {
    const [request, setRequest] = React.useState<(ConfirmOptions & { resolve: (ok: boolean) => void }) | null>(null)

    const confirm = React.useCallback<ConfirmFn>(
        (options) => new Promise((resolve) => setRequest({ ...options, resolve })),
        []
    )

    const settle = (ok: boolean) => {
        request?.resolve(ok)
        setRequest(null)
    }

    return (
        <ConfirmContext.Provider value={confirm}>
            {children}
            <Dialog
                open={!!request}
                onClose={() => settle(false)}
                title={request?.title ?? ""}
                description={request?.description}
                footer={
                    <>
                        <Button variant="ghost" onClick={() => settle(false)}>Cancel</Button>
                        <Button
                            variant={request?.destructive ? "destructive" : "default"}
                            onClick={() => settle(true)}
                            autoFocus
                        >
                            {request?.confirmLabel ?? "Confirm"}
                        </Button>
                    </>
                }
            />
        </ConfirmContext.Provider>
    )
}

export function useConfirm(): ConfirmFn {
    const confirm = React.useContext(ConfirmContext)
    if (!confirm) throw new Error("useConfirm must be used within a ConfirmProvider")
    return confirm
}
