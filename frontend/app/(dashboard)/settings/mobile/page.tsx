"use client";

import { useEffect, useState } from "react";
import { Download, Loader2 } from "lucide-react";
import { MailServiceAPI, type AppDownloads } from "@/lib/api";
import { errorMessage, formatBytes } from "@/lib/format";
import { buttonStyles } from "@/components/ui/Button";
import { CopyField } from "@/components/ui/CopyButton";
import { FormMessage } from "@/components/ui/Field";
import { Section } from "@/components/settings/Section";

// The phone apps: download the Android app straight from this server, and
// what to type into it
export default function MobileAppPage() {
    const [apps, setApps] = useState<AppDownloads | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [server, setServer] = useState("");

    useEffect(() => {
        setServer(window.location.origin);
        MailServiceAPI.apps()
            .then(setApps)
            .catch((err) => setError(errorMessage(err)));
    }, []);

    return (
        <div>
            <Section
                title="Android"
                description="Download the app from this server and install it on your phone. It isn't in the Play Store."
            >
                {error && <FormMessage>{error}</FormMessage>}
                {!apps && !error && (
                    <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
                        <Loader2 className="h-4 w-4 animate-spin" aria-hidden /> Loading…
                    </p>
                )}
                {apps && !apps.android && (
                    <p className="rounded-lg border border-dashed px-3 py-2.5 text-[13px] leading-5 text-muted-foreground">
                        This server doesn&apos;t include the Android app. An administrator adds it by installing a
                        release built with the app&apos;s signing key, or by building maild with{" "}
                        <code className="font-mono text-xs">ANDROID_APK</code> (see mobile/README.md).
                    </p>
                )}
                {apps?.android && (
                    <>
                        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                            {/* A plain link: the browser downloads it, and on a phone offers to install it */}
                            <a href={apps.android.url} download className={buttonStyles({ size: "lg" })}>
                                <Download aria-hidden />
                                Download for Android
                            </a>
                            <span className="text-[13px] text-muted-foreground">
                                {apps.android.version && <>Version {apps.android.version.replace(/^v/, "")} · </>}
                                {formatBytes(apps.android.size_bytes)} · Android 8 or later
                            </span>
                        </div>

                        <ol className="list-decimal space-y-2 pl-5 text-[13px] leading-5">
                            <li>
                                Open this page on your phone (sign in to {server ? <span className="font-mono">{server}</span> : "this server"}{" "}
                                in its browser) and tap <span className="font-medium">Download for Android</span>.
                            </li>
                            <li>
                                Open the downloaded file. If Android asks, allow your browser to install unknown apps,
                                then tap <span className="font-medium">Install</span>.
                            </li>
                            <li>Open MailService and sign in with this server address and your username and password.</li>
                        </ol>

                        <div className="space-y-1.5">
                            <p className="text-[13px] font-medium">Server address</p>
                            {server && <CopyField value={server} />}
                        </div>

                        <p className="text-[13px] leading-5 text-muted-foreground">
                            To update, download it again after the server is upgraded: it installs over the one you have
                            and keeps you signed in.
                        </p>

                        <details className="text-[13px] text-muted-foreground">
                            <summary className="cursor-pointer select-none hover:text-foreground">Check the download</summary>
                            <div className="mt-2 space-y-1.5">
                                <p>The file you downloaded should have this SHA-256 checksum:</p>
                                <CopyField value={apps.android.sha256} />
                            </div>
                        </details>
                    </>
                )}
            </Section>

            <Section
                title="iPhone and iPad"
                description="Apple installs apps only from the App Store or TestFlight, so there is no download here."
            >
                <p className="text-[13px] leading-5 text-muted-foreground">
                    The iOS app&apos;s source is in <code className="font-mono text-xs">mobile/ios</code>; an administrator can
                    build it with Xcode and share it through TestFlight. Until then, this dashboard works in Safari: add it
                    to your Home Screen from the Share menu.
                </p>
            </Section>
        </div>
    );
}

