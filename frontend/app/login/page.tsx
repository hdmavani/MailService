"use client"

import { Suspense, useEffect, useRef, useState } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import { Eye, EyeOff, Loader2, Smartphone } from 'lucide-react'
import { ApiError, MailServiceAPI, type AppDownload } from '@/lib/api'
import { useBranding } from '@/lib/branding'
import { BrandMark } from '@/components/layout/Sidebar'
import { errorMessage } from '@/lib/format'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { Field, FormMessage } from '@/components/ui/Field'

const ERROR_ID = 'login-error'

// Fields marked aria-invalid after a wrong password get a red edge
const invalidField = 'aria-[invalid=true]:border-destructive/60 aria-[invalid=true]:focus-visible:ring-destructive/15'

// "about 3 minutes" / "about 40 seconds": said once in the alert, so screen
// readers aren't read a ticking clock
function roughWait(seconds: number) {
    if (seconds >= 90) return `about ${Math.round(seconds / 60)} minutes`
    if (seconds >= 60) return 'about a minute'
    return `${seconds} seconds`
}

// 0:42, 3:05: the visible countdown on the button
function clock(seconds: number) {
    return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}

// Seconds left until `until` (a Date.now() timestamp), ticking once a second
function useCountdown(until: number | null) {
    const [now, setNow] = useState(() => Date.now())
    useEffect(() => {
        if (!until) return
        setNow(Date.now())
        const timer = setInterval(() => setNow(Date.now()), 1000)
        return () => clearInterval(timer)
    }, [until])
    return until ? Math.max(0, Math.ceil((until - now) / 1000)) : 0
}

function LoginForm() {
    const [username, setUsername] = useState('')
    const [password, setPassword] = useState('')
    const [showPassword, setShowPassword] = useState(false)
    const [capsLock, setCapsLock] = useState(false)
    const [error, setError] = useState('')
    const [badCredentials, setBadCredentials] = useState(false)
    const [lockedUntil, setLockedUntil] = useState<number | null>(null)
    const [loading, setLoading] = useState(false)
    // Two-step sign-in: the password was right and the account wants a code
    const [needCode, setNeedCode] = useState(false)
    const [code, setCode] = useState('')
    const [recovery, setRecovery] = useState(false)
    const passwordRef = useRef<HTMLInputElement>(null)
    const codeRef = useRef<HTMLInputElement>(null)
    const router = useRouter()
    const sessionEnded = useSearchParams().get('session') === 'expired'

    const waitLeft = useCountdown(lockedUntil)
    const locked = waitLeft > 0

    // Already signed in (the session cookie is valid): go straight to the
    // inbox. Without one this quietly fails and the form stays.
    useEffect(() => {
        let live = true
        MailServiceAPI.me()
            .then(() => live && router.replace('/'))
            .catch(() => {})
        return () => {
            live = false
        }
    }, [router])

    // The wait is over: clear the notice so the next try starts clean
    useEffect(() => {
        if (lockedUntil && waitLeft === 0) {
            setLockedUntil(null)
            setError('')
        }
    }, [lockedUntil, waitLeft])

    const handleSubmit = async (e: React.FormEvent) => {
        e.preventDefault()
        if (loading || locked) return
        setError('')
        setBadCredentials(false)
        setLoading(true)

        try {
            // maild sets the HttpOnly session cookie
            await MailServiceAPI.login(username.trim(), password, needCode ? code.trim() : undefined)
            router.push('/')
        } catch (err) {
            setLoading(false)
            if (err instanceof ApiError && err.status === 401 && err.twoFactor) {
                if (needCode) {
                    setError(recovery
                        ? "That recovery code didn't work. Each one works only once."
                        : "That code didn't work. Use the newest code in your authenticator app.")
                    requestAnimationFrame(() => codeRef.current?.select())
                } else {
                    setNeedCode(true)
                    requestAnimationFrame(() => codeRef.current?.focus())
                }
            } else if (err instanceof ApiError && err.status === 429) {
                const wait = err.retryAfter ?? 60
                setLockedUntil(Date.now() + wait * 1000)
                setError(`Too many failed sign-in attempts. You can try again in ${roughWait(wait)}.`)
            } else if (err instanceof ApiError && err.status === 401) {
                setBadCredentials(true)
                setError("That username and password don't match. Check them and try again.")
                // Back to the password, selected, so it can be retyped at once
                requestAnimationFrame(() => passwordRef.current?.select())
            } else {
                setError(errorMessage(err))
            }
        }
    }

    const checkCapsLock = (e: React.KeyboardEvent<HTMLInputElement>) => {
        setCapsLock(e.getModifierState?.('CapsLock') ?? false)
    }

    const describedBy = error ? ERROR_ID : undefined

    // Back to the password, for another account or a mistyped name
    const startOver = () => {
        setNeedCode(false)
        setCode('')
        setRecovery(false)
        setError('')
        setPassword('')
        requestAnimationFrame(() => passwordRef.current?.focus())
    }

    if (needCode) {
        return (
            <form onSubmit={handleSubmit} className="space-y-5" aria-busy={loading}>
                {error && (
                    <div id={ERROR_ID}>
                        <FormMessage>{error}</FormMessage>
                    </div>
                )}
                <p className="text-[13px] leading-5 text-muted-foreground">
                    {recovery
                        ? 'Enter one of the recovery codes you saved when you turned on two-step sign-in.'
                        : 'Open your authenticator app and enter the code it shows for this server.'}
                </p>
                <Field label={recovery ? 'Recovery code' : 'Code'} htmlFor="code">
                    <Input
                        ref={codeRef}
                        id="code"
                        name="code"
                        value={code}
                        onChange={(e) => setCode(e.target.value)}
                        autoComplete="one-time-code"
                        inputMode={recovery ? 'text' : 'numeric'}
                        pattern={recovery ? undefined : '[0-9 ]*'}
                        maxLength={recovery ? 20 : 7}
                        autoCapitalize="none"
                        autoCorrect="off"
                        spellCheck={false}
                        autoFocus
                        required
                        aria-invalid={Boolean(error) || undefined}
                        aria-describedby={describedBy}
                        className={cn('h-10 px-3 text-sm tracking-widest', recovery ? 'font-mono' : 'tabular-nums', invalidField)}
                    />
                </Field>
                <Button type="submit" size="lg" className="h-10 w-full" disabled={loading || locked}>
                    {loading ? (
                        <>
                            <Loader2 className="animate-spin" aria-hidden />
                            Checking…
                        </>
                    ) : locked ? (
                        <span aria-hidden>Try again in {clock(waitLeft)}</span>
                    ) : (
                        'Sign in'
                    )}
                </Button>
                <div className="flex items-center justify-between text-[13px]">
                    <button
                        type="button"
                        onClick={() => {
                            setRecovery((r) => !r)
                            setCode('')
                            setError('')
                            requestAnimationFrame(() => codeRef.current?.focus())
                        }}
                        className="text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
                    >
                        {recovery ? 'Use the authenticator app' : 'Use a recovery code'}
                    </button>
                    <button
                        type="button"
                        onClick={startOver}
                        className="text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
                    >
                        Start over
                    </button>
                </div>
            </form>
        )
    }

    return (
        <form onSubmit={handleSubmit} className="space-y-5" aria-busy={loading}>
            {sessionEnded && !error && (
                <FormMessage tone="success">Your session ended. Sign in again to continue.</FormMessage>
            )}
            {error && (
                <div id={ERROR_ID}>
                    <FormMessage>{error}</FormMessage>
                </div>
            )}

            <Field label="Username" htmlFor="username">
                <Input
                    id="username"
                    name="username"
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    autoComplete="username"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                    autoFocus
                    required
                    aria-invalid={badCredentials || undefined}
                    aria-describedby={describedBy}
                    className={cn("h-10 px-3 text-sm", invalidField)}
                />
            </Field>

            <Field
                label="Password"
                htmlFor="password"
                hint={capsLock ? <span role="status">Caps Lock is on.</span> : undefined}
            >
                <div className="relative">
                    <Input
                        ref={passwordRef}
                        id="password"
                        name="password"
                        type={showPassword ? 'text' : 'password'}
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        onKeyDown={checkCapsLock}
                        onKeyUp={checkCapsLock}
                        onBlur={() => setCapsLock(false)}
                        autoComplete="current-password"
                        autoCapitalize="none"
                        autoCorrect="off"
                        spellCheck={false}
                        required
                        aria-invalid={badCredentials || undefined}
                        aria-describedby={describedBy}
                        className={cn("h-10 pl-3 pr-10 text-sm", invalidField)}
                    />
                    <button
                        type="button"
                        onClick={() => setShowPassword((v) => !v)}
                        aria-label={showPassword ? 'Hide password' : 'Show password'}
                        aria-pressed={showPassword}
                        aria-controls="password"
                        className="absolute right-1 top-1/2 flex h-8 w-8 -translate-y-1/2 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                    >
                        {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                    </button>
                </div>
            </Field>

            <Button type="submit" size="lg" className="h-10 w-full" disabled={loading || locked}>
                {loading ? (
                    <>
                        <Loader2 className="animate-spin" aria-hidden />
                        Signing in…
                    </>
                ) : locked ? (
                    // The live countdown is visual only; the alert above says how long once
                    <span aria-hidden>Try again in {clock(waitLeft)}</span>
                ) : (
                    'Sign in'
                )}
                {locked && <span className="sr-only">Sign in is paused</span>}
            </Button>
        </form>
    )
}

// The Android app, when this server offers it: someone setting up a new
// phone lands here before they have a session
function useAndroidApp() {
    const [app, setApp] = useState<AppDownload | null>(null)
    useEffect(() => {
        let live = true
        MailServiceAPI.apps()
            .then((apps) => live && setApp(apps.android))
            .catch(() => {})
        return () => {
            live = false
        }
    }, [])
    return app
}

// A calm, centred card on the sidebar canvas, the way the dashboard puts
// content on a raised panel
export default function LoginPage() {
    const android = useAndroidApp()
    // The name and picture an admin gave the service (Settings → Branding)
    const { name, background } = useBranding()

    return (
        <main
            className="flex min-h-dvh flex-col items-center justify-center bg-sidebar bg-cover bg-center px-4 py-10 sm:px-6"
            style={background ? { backgroundImage: `url("${background}")` } : undefined}
        >
            <div className="w-full max-w-[380px]">
                <div className="rounded-xl border border-border bg-background px-6 py-8 shadow-sm dark:shadow-none sm:px-8 sm:py-10">
                    <div className="flex flex-col items-center text-center">
                        <BrandMark className="h-10 w-10 rounded-[10px] text-lg" />
                        <h1 className="mt-5 text-xl font-semibold tracking-tight">Sign in to {name}</h1>
                        <p className="mt-1.5 text-[13px] text-muted-foreground">
                            Mail for your domains, on your own server.
                        </p>
                    </div>

                    <div className="mt-8">
                        <Suspense>
                            <LoginForm />
                        </Suspense>
                    </div>
                </div>

                {/* On a picture the notes below the card get a backing of their own */}
                <div className={cn(background && "mt-4 rounded-lg bg-background/85 px-3 py-2 backdrop-blur-sm")}>
                <p className={cn("text-center text-[13px] text-muted-foreground", !background && "mt-6")}>
                    Need an account? Ask your administrator.
                </p>

                {android && (
                    <p className={cn("text-center text-[13px]", background ? "mt-1" : "mt-3")}>
                        <a
                            href={android.url}
                            download
                            className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 font-medium text-muted-foreground transition-colors hover:bg-background hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                        >
                            <Smartphone className="h-4 w-4" aria-hidden />
                            Get the Android app
                        </a>
                    </p>
                )}
                </div>
            </div>
        </main>
    )
}
