"use client"

import * as React from "react"

export type Theme = "dark" | "light" | "system"

type ThemeProviderProps = {
    children: React.ReactNode
    defaultTheme?: Theme
    storageKey?: string
}

type ThemeProviderState = {
    theme: Theme
    setTheme: (theme: Theme) => void
}

const initialState: ThemeProviderState = {
    theme: "system",
    setTheme: () => null,
}

const ThemeProviderContext = React.createContext<ThemeProviderState>(initialState)

// The matching pre-paint script in app/layout.tsx reads the same storage key
export function ThemeProvider({
    children,
    defaultTheme = "system",
    storageKey = "ui-theme",
    ...props
}: ThemeProviderProps) {
    const [theme, setTheme] = React.useState<Theme>(() => {
        if (typeof window === "undefined") return defaultTheme
        return (localStorage.getItem(storageKey) as Theme) || defaultTheme
    })

    React.useEffect(() => {
        const root = window.document.documentElement
        const media = window.matchMedia("(prefers-color-scheme: dark)")

        const apply = () => {
            const dark = theme === "dark" || (theme === "system" && media.matches)
            root.classList.remove("light", "dark")
            root.classList.add(dark ? "dark" : "light")
        }

        apply()
        localStorage.setItem(storageKey, theme)

        // Follow the OS while in system mode
        if (theme !== "system") return
        media.addEventListener("change", apply)
        return () => media.removeEventListener("change", apply)
    }, [theme, storageKey])

    const value = {
        theme,
        setTheme: (theme: Theme) => {
            setTheme(theme)
        },
    }

    return (
        <ThemeProviderContext.Provider {...props} value={value}>
            {children}
        </ThemeProviderContext.Provider>
    )
}

export const useTheme = () => {
    const context = React.useContext(ThemeProviderContext)

    if (context === undefined)
        throw new Error("useTheme must be used within a ThemeProvider")

    return context
}
