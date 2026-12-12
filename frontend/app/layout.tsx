import type { Metadata } from "next";
import { Geist, Geist_Mono } from "next/font/google";
import { ThemeProvider } from "@/components/layout/ThemeProvider";
import { ToastProvider } from "@/components/ui/Toast";
import { ConfirmProvider } from "@/components/ui/Confirm";
import { APP_NAME, faviconSVG } from "@/lib/brand";
import "./globals.css";

// One quiet family for the interface, with its mono for text people copy
// (DNS records, secrets, message IDs).
const sans = Geist({
  subsets: ["latin", "latin-ext"],
  variable: "--font-sans",
  display: "swap",
});

const mono = Geist_Mono({
  subsets: ["latin"],
  variable: "--font-mono",
  display: "swap",
});

export const metadata: Metadata = {
  title: APP_NAME,
  description: "Secure, self-hosted email for your domains",
  // favicon.ico (sized, so browsers that read SVG skip it) for older browsers
  // and tools, then the SVG mark: sharp at any size and it follows light and
  // dark mode. The apple-touch-icon is for home screens and bookmarks.
  icons: {
    icon: [
      { url: "/favicon.ico", sizes: "32x32" },
      { url: `data:image/svg+xml,${encodeURIComponent(faviconSVG())}`, type: "image/svg+xml" },
    ],
    apple: { url: "/apple-touch-icon.png", sizes: "180x180" },
  },
};

// Dark (black) by default, like Resend; people can still pick light or system
const DEFAULT_THEME = "dark";

// Applies the saved theme before first paint so dark mode doesn't flash light
const themeScript = `try{var t=localStorage.getItem('ui-theme')||'${DEFAULT_THEME}';var d=t==='dark'||(t==='system'&&matchMedia('(prefers-color-scheme: dark)').matches);document.documentElement.classList.add(d?'dark':'light')}catch(e){}`;

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en" suppressHydrationWarning className={`${sans.variable} ${mono.variable}`}>
      <head>
        <script dangerouslySetInnerHTML={{ __html: themeScript }} />
      </head>
      <body className="min-h-screen">
        <ThemeProvider defaultTheme={DEFAULT_THEME}>
          <ToastProvider>
            <ConfirmProvider>{children}</ConfirmProvider>
          </ToastProvider>
        </ThemeProvider>
      </body>
    </html>
  );
}
