"use client";

import { useEffect, useRef, useState } from "react";
import { ImageUp, Loader2, Trash2 } from "lucide-react";
import { BrandingAPI } from "@/lib/api";
import { APP_NAME } from "@/lib/brand";
import { brandingChanged, useBranding } from "@/lib/branding";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Field, Select } from "@/components/ui/Field";
import { Section } from "@/components/settings/Section";
import { BANNER_CHANGED } from "@/components/layout/Banner";
import { useToast } from "@/components/ui/Toast";

const MAX_PICTURE = 2 * 1024 * 1024;

// The service's name, the sign-in page's picture, and an announcement every
// signed-in reader sees above their mail
export default function BrandingPage() {
    const toast = useToast();
    const branding = useBranding();
    const [name, setName] = useState("");
    const [bannerText, setBannerText] = useState("");
    const [bannerLevel, setBannerLevel] = useState<"info" | "warning">("info");
    const [loaded, setLoaded] = useState(false);
    const [saving, setSaving] = useState(false);
    const [uploading, setUploading] = useState(false);
    const fileRef = useRef<HTMLInputElement>(null);

    useEffect(() => {
        Promise.all([BrandingAPI.get(), BrandingAPI.banner()])
            .then(([b, banner]) => {
                setName(b.site_name);
                setBannerText(banner.text);
                setBannerLevel(banner.level);
            })
            .catch((err) => toast({ title: "Couldn't load branding", description: errorMessage(err), tone: "error" }))
            .finally(() => setLoaded(true));
    }, [toast]);

    const save = async (e: React.FormEvent) => {
        e.preventDefault();
        setSaving(true);
        try {
            const res = await BrandingAPI.save({ site_name: name, banner_text: bannerText, banner_level: bannerLevel });
            setName(res.branding.site_name);
            brandingChanged(res.branding);
            window.dispatchEvent(new Event(BANNER_CHANGED));
            toast({ title: "Saved" });
        } catch (err) {
            toast({ title: "Couldn't save", description: errorMessage(err), tone: "error" });
        } finally {
            setSaving(false);
        }
    };

    const upload = async (file: File | undefined) => {
        if (!file) return;
        if (file.size > MAX_PICTURE) {
            toast({ title: "The picture can be up to 2 MB", tone: "error" });
            return;
        }
        setUploading(true);
        try {
            brandingChanged(await BrandingAPI.setBackground(file));
            toast({ title: "Sign-in picture updated" });
        } catch (err) {
            toast({ title: "Couldn't upload the picture", description: errorMessage(err), tone: "error" });
        } finally {
            setUploading(false);
            if (fileRef.current) fileRef.current.value = "";
        }
    };

    const removePicture = async () => {
        setUploading(true);
        try {
            await BrandingAPI.removeBackground();
            brandingChanged({ site_name: branding.site_name, background: "" });
            toast({ title: "Sign-in picture removed" });
        } catch (err) {
            toast({ title: "Couldn't remove the picture", description: errorMessage(err), tone: "error" });
        } finally {
            setUploading(false);
        }
    };

    if (!loaded) {
        return (
            <div className="flex justify-center py-12 text-muted-foreground">
                <Loader2 className="h-5 w-5 animate-spin" />
            </div>
        );
    }

    return (
        <div>
            <form onSubmit={save}>
                <Section title="Name" description="Shown in the sidebar, the tab title, notifications and the sign-in page.">
                    <Field label="Service name" htmlFor="site-name" hint={`Leave it empty for “${APP_NAME}”. Up to 60 characters.`}>
                        <Input id="site-name" value={name} maxLength={60} placeholder={APP_NAME} onChange={(e) => setName(e.target.value)} />
                    </Field>
                </Section>

                <Section
                    title="Announcement"
                    description="A short note above everyone’s mail, such as planned maintenance. Each reader can close it; a new announcement shows again."
                >
                    <Field label="Text" htmlFor="banner-text" hint="Plain text, up to 500 characters. Leave it empty to show nothing.">
                        <textarea
                            id="banner-text"
                            value={bannerText}
                            maxLength={500}
                            rows={3}
                            onChange={(e) => setBannerText(e.target.value)}
                            className="flex w-full rounded-md border border-input bg-background px-3 py-2 text-[13px] shadow-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                            placeholder="The server restarts on Sunday at 22:00 for about 5 minutes."
                        />
                    </Field>
                    <Field label="Style" htmlFor="banner-level">
                        <Select id="banner-level" value={bannerLevel} onChange={(e) => setBannerLevel(e.target.value as "info" | "warning")} className="w-48">
                            <option value="info">Information</option>
                            <option value="warning">Warning</option>
                        </Select>
                    </Field>
                    <div>
                        <Button type="submit" disabled={saving}>
                            {saving && <Loader2 className="animate-spin" />}
                            Save
                        </Button>
                    </div>
                </Section>
            </form>

            <Section title="Sign-in picture" description="Fills the sign-in page behind the form. PNG, JPEG or WebP, up to 2 MB.">
                {branding.background ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img src={branding.background} alt="The current sign-in picture" className="h-40 w-full max-w-md rounded-xl border object-cover" />
                ) : (
                    <p className="text-[13px] text-muted-foreground">No picture: the sign-in page uses the plain background.</p>
                )}
                <div className="flex flex-wrap gap-2">
                    <input
                        ref={fileRef}
                        type="file"
                        accept="image/png,image/jpeg,image/webp"
                        className="hidden"
                        onChange={(e) => upload(e.target.files?.[0])}
                    />
                    <Button type="button" variant="outline" disabled={uploading} onClick={() => fileRef.current?.click()}>
                        {uploading ? <Loader2 className="animate-spin" /> : <ImageUp />}
                        {branding.background ? "Replace picture" : "Upload picture"}
                    </Button>
                    {branding.background && (
                        <Button type="button" variant="ghost" disabled={uploading} onClick={removePicture}>
                            <Trash2 />
                            Remove
                        </Button>
                    )}
                </div>
            </Section>
        </div>
    );
}
