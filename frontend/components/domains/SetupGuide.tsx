"use client";

import { useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import {
    ArrowLeft,
    ArrowRight,
    ArrowUpRight,
    Check,
    ChevronDown,
    Globe,
    Hand,
    Inbox,
    Loader2,
    Send,
    Zap,
} from "lucide-react";
import type { Domain } from "@/lib/api";
import { useDomain } from "@/lib/context/DomainContext";
import { useAuth } from "@/lib/context/AuthContext";
import { cn } from "@/lib/utils";
import { Button, buttonStyles } from "@/components/ui/Button";
import { Select } from "@/components/ui/Field";
import { segmentItem, segmentTrack } from "@/components/ui/Segmented";
import { EmptyState } from "@/components/ui/EmptyState";
import { CopyField } from "@/components/ui/CopyButton";
import { CodeBlock } from "@/components/ui/CodeBlock";
import { CloudflareConnect } from "@/components/domains/CloudflareConnect";

// One Worker serves every domain, the same one Connect automatically deploys.
// Each domain's signing secret is its own secret in it, named by secretName.
const WORKER = "mailservice-inbound";

// The Worker's secret for domain: HMAC_KEY_ and the domain in capitals with
// "-" as "__" and "." as "_" (worker/index.js reads the same name)
function secretName(domain: string) {
    return "HMAC_KEY_" + domain.toUpperCase().replace(/-/g, "__").replace(/\./g, "_");
}

// addresses makes Wrangler set the domains' catch-alls to this Worker on
// deploy (Wrangler 4.113 or later), which is the routing step done for you.
// It lists every domain the Worker serves.
function wranglerToml(domain: string) {
    return `name = "${WORKER}"
main = "index.js"
compatibility_date = "2025-01-01"
# One entry per domain this Worker serves; keep the ones already here
addresses = ["*@${domain}"]`;
}

function cliCommands(domain: string) {
    return `npx wrangler login
npx wrangler deploy
npx wrangler secret put ${secretName(domain)}   # paste the signing secret from the next step
npx wrangler secret put INBOUND_API   # paste the inbound URL from the next step (once)`;
}

// Deep links into the Cloudflare dashboard; they survive menu renames better
// than written paths do
const LINKS = {
    dashboard: "https://dash.cloudflare.com/",
    emailRouting: "https://dash.cloudflare.com/?to=/:account/email-service/routing",
    workers: "https://dash.cloudflare.com/?to=/:account/workers-and-pages",
    routingDocs: "https://developers.cloudflare.com/email-service/get-started/route-emails/",
    workerDocs: "https://developers.cloudflare.com/email-service/api/route-emails/email-handler/",
};

function Code({ children }: { children: React.ReactNode }) {
    return <code className="rounded bg-muted px-1 py-0.5 font-mono text-[12px] text-foreground">{children}</code>;
}

// A location in the Cloudflare dashboard, e.g. Compute › Email Service
function Where({ path }: { path: string[] }) {
    return <span className="font-medium text-foreground">{path.join(" › ")}</span>;
}

function Strong({ children }: { children: React.ReactNode }) {
    return <span className="font-medium text-foreground">{children}</span>;
}

function External({ href, children }: { href: string; children: React.ReactNode }) {
    return (
        <a href={href} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-0.5 font-medium text-foreground underline underline-offset-4">
            {children}
            <ArrowUpRight className="h-3 w-3" />
        </a>
    );
}

// Numbered instructions inside a step
function Checklist({ children }: { children: React.ReactNode }) {
    return <ol className="list-decimal space-y-2 pl-5 marker:text-muted-foreground">{children}</ol>;
}

const problems: { signal: string; fix: (domain: string) => React.ReactNode }[] = [
    { signal: "403 Invalid signature", fix: (d) => <>The Worker&apos;s <Code>{secretName(d)}</Code> doesn&apos;t match this domain&apos;s secret. Copy it again and redeploy.</> },
    { signal: "403 Domain not configured", fix: (d) => <>The mail was for a domain other than <Code>{d}</Code> as added here. Check for a typo or a subdomain.</> },
    { signal: "400 Mailbox does not belong to domain", fix: () => <>The worker forwarded an address on another domain. Give each domain its own routing rule.</> },
    { signal: "413 Email too large", fix: () => <>The message is larger than this server accepts.</> },
    { signal: "Senders get “Address does not exist”", fix: () => <>No routing rule matched. Turn on the catch-all rule.</> },
    { signal: "Timeouts or 5xx errors", fix: () => <>INBOUND_API must be exactly this server&apos;s inbound URL, reachable over HTTPS.</> },
];

type Method = "auto" | "manual";

interface StepDef {
    key: string;
    title: string;
    summary: string; // under the title in the step list
    render: () => React.ReactNode;
}

// The guide for routing a domain's mail here through Cloudflare Email
// Routing and an Email Worker, one step at a time. The step and method live
// in the URL (?step=, ?method=), so a step can be linked to.
export function SetupGuide({ script }: { script: string | null }) {
    const router = useRouter();
    const params = useSearchParams();
    const { domains, isLoading, setCurrentDomain } = useDomain();
    const { isAdmin } = useAuth();
    const [workerMethod, setWorkerMethod] = useState<"dashboard" | "cli">("dashboard");
    const [showProblems, setShowProblems] = useState(false);

    const domain = domains.find((d) => d.id === params.get("domain")) ?? domains[0];
    // maild serves this page, so its origin is where the Worker posts mail
    const apiBase = typeof window !== "undefined" ? window.location.origin : "";
    const inboundUrl = `${apiBase}/api/inbound/email`;
    // Only admins can connect automatically; it also needs a public https origin
    const method: Method = isAdmin && params.get("method") !== "manual" ? "auto" : "manual";

    if (!domain) {
        return isLoading ? (
            <div className="flex justify-center py-16 text-muted-foreground">
                <Loader2 className="h-5 w-5 animate-spin" />
            </div>
        ) : (
            <div className="rounded-xl border">
                <EmptyState
                    icon={Globe}
                    title="Add a domain first"
                    description="The guide fills in your domain's signing secret, so start by adding the domain."
                    action={<Link href="/settings/domains" className={buttonStyles()}>Go to domains</Link>}
                />
            </div>
        );
    }

    const secret = secretName(domain.name);
    const steps = buildSteps(method);
    const current = steps.find((s) => s.key === params.get("step")) ?? steps[0];
    const index = steps.indexOf(current);

    const go = (patch: { step?: string; method?: Method; domain?: string }) => {
        const q = new URLSearchParams(params.toString());
        if (patch.domain) {
            q.set("domain", patch.domain);
            q.delete("step");
        }
        if (patch.method) {
            q.set("method", patch.method);
            q.delete("step");
        }
        if (patch.step) q.set("step", patch.step);
        router.replace(`/settings/domains/setup?${q.toString()}`, { scroll: false });
    };

    const openInbox = () => {
        setCurrentDomain(domain);
        router.push("/");
    };

    function buildSteps(m: Method): StepDef[] {
        const onCloudflare: StepDef = {
            key: "cloudflare",
            title: "Put the domain on Cloudflare",
            summary: "Cloudflare manages its DNS",
            render: () => (
                <>
                    <p>
                        Email Routing works for domains whose DNS Cloudflare manages. If <Code>{domain.name}</Code> is already
                        on Cloudflare, go on to the next step.
                    </p>
                    <Checklist>
                        <li>Open the <External href={LINKS.dashboard}>Cloudflare dashboard</External> and choose <Strong>Add a domain</Strong>.</li>
                        <li>Enter <Code>{domain.name}</Code> and pick the Free plan.</li>
                        <li>At your registrar, switch the nameservers to the two Cloudflare gives you. It can take a few hours to show as Active.</li>
                    </Checklist>
                </>
            ),
        };

        const test: StepDef = {
            key: "test",
            title: "Send a test email",
            summary: "Check mail arrives",
            render: () => (
                <>
                    <p>
                        From any other mailbox, send a message to <Code>test@{domain.name}</Code>. It shows up in the inbox
                        within a few seconds.
                    </p>
                    <Button variant="outline" size="sm" onClick={openInbox}>
                        <Inbox />
                        Open inbox for {domain.name}
                    </Button>
                    <div className="rounded-lg border">
                        <button
                            type="button"
                            onClick={() => setShowProblems((v) => !v)}
                            aria-expanded={showProblems}
                            className="flex w-full items-center justify-between px-3 py-2.5 text-left text-[13px] font-medium text-foreground"
                        >
                            If mail doesn&apos;t arrive
                            <ChevronDown className={cn("h-4 w-4 text-muted-foreground transition-transform", showProblems && "rotate-180")} />
                        </button>
                        {showProblems && (
                            <div className="space-y-3 border-t px-3 py-3">
                                <p>
                                    Check the worker&apos;s logs in <Where path={["Workers & Pages", WORKER, "Logs"]} /> (or run{" "}
                                    <Code>npx wrangler tail</Code>). They show what this server answered:
                                </p>
                                <dl className="divide-y rounded-md border">
                                    {problems.map((p) => (
                                        <div key={p.signal} className="grid gap-1 px-3 py-2 sm:grid-cols-[13rem_1fr] sm:gap-4">
                                            <dt className="font-mono text-xs leading-5 text-foreground">{p.signal}</dt>
                                            <dd>{p.fix(domain.name)}</dd>
                                        </div>
                                    ))}
                                </dl>
                                <p>
                                    Cloudflare docs: <External href={LINKS.routingDocs}>Route emails</External> and{" "}
                                    <External href={LINKS.workerDocs}>Email handler for Workers</External>
                                </p>
                            </div>
                        )}
                    </div>
                </>
            ),
        };

        const sending: StepDef = {
            key: "sending",
            title: "Set up sending",
            summary: domain.can_send ? "Done" : "Optional: your SMTP provider",
            render: () => <SendingStep domain={domain} />,
        };

        if (m === "auto") {
            return [
                onCloudflare,
                {
                    key: "connect",
                    title: "Connect Cloudflare",
                    summary: "One click with an API token",
                    render: () => (
                        <>
                            <p>
                                MailService deploys the Email Worker with this domain&apos;s secret, turns on Email Routing, and
                                points the catch-all and every existing address rule at the Worker. Run it again any time, for
                                example after rotating the domain&apos;s secret.
                            </p>
                            <CloudflareConnect domain={domain} inboundUrl={inboundUrl} embedded />
                        </>
                    ),
                },
                test,
                sending,
            ];
        }

        return [
            onCloudflare,
            {
                key: "routing",
                title: "Turn on Email Routing",
                summary: "Cloudflare receives the mail",
                render: () => (
                    <>
                        <Checklist>
                            <li>
                                Open <External href={LINKS.emailRouting}>Email Routing</External> (under{" "}
                                <Where path={["Compute", "Email Service", "Email Routing"]} />).
                            </li>
                            <li>Choose <Strong>Onboard Domain</Strong>, pick <Code>{domain.name}</Code> and select <Strong>Done</Strong>.</li>
                        </Checklist>
                        <p>Cloudflare adds and locks these DNS records:</p>
                        <div className="overflow-x-auto rounded-lg border">
                            <table className="w-full text-left font-mono text-xs">
                                <thead className="bg-muted/40 text-muted-foreground">
                                    <tr>
                                        <th className="px-3 py-2 font-medium">Type</th>
                                        <th className="px-3 py-2 font-medium">Name</th>
                                        <th className="px-3 py-2 font-medium">Content</th>
                                    </tr>
                                </thead>
                                <tbody className="text-foreground">
                                    {["route1", "route2", "route3"].map((r) => (
                                        <tr key={r} className="border-t">
                                            <td className="px-3 py-2">MX</td>
                                            <td className="px-3 py-2">{domain.name}</td>
                                            <td className="px-3 py-2">{r}.mx.cloudflare.net</td>
                                        </tr>
                                    ))}
                                    <tr className="border-t">
                                        <td className="px-3 py-2">TXT</td>
                                        <td className="px-3 py-2">{domain.name}</td>
                                        <td className="px-3 py-2">v=spf1 include:_spf.mx.cloudflare.net ~all</td>
                                    </tr>
                                    <tr className="border-t">
                                        <td className="px-3 py-2">TXT</td>
                                        <td className="px-3 py-2">cf2024-1._domainkey.{domain.name}</td>
                                        <td className="px-3 py-2">v=DKIM1; … (generated by Cloudflare)</td>
                                    </tr>
                                </tbody>
                            </table>
                        </div>
                        <p>
                            If onboarding stops with error 2008 (&ldquo;Non-Cloudflare MX records exist&rdquo;), delete the old
                            provider&apos;s MX records under <Where path={["DNS", "Records"]} /> and onboard again straight away. If
                            you already have an SPF record, add <Code>include:_spf.mx.cloudflare.net</Code> to it rather than adding
                            a second one.
                        </p>
                    </>
                ),
            },
            {
                key: "worker",
                title: "Create the Email Worker",
                summary: "Forwards each message here",
                render: () => (
                    <>
                        <div className={segmentTrack} role="tablist" aria-label="How to create the worker">
                            {(["dashboard", "cli"] as const).map((m) => (
                                <button
                                    key={m}
                                    type="button"
                                    role="tab"
                                    aria-selected={workerMethod === m}
                                    onClick={() => setWorkerMethod(m)}
                                    className={segmentItem(workerMethod === m, "h-7 px-2.5")}
                                >
                                    {m === "dashboard" ? "In the dashboard" : "With Wrangler (CLI)"}
                                </button>
                            ))}
                        </div>
                        {workerMethod === "dashboard" ? (
                            <Checklist>
                                <li>Already have <Code>{WORKER}</Code> from another domain? Skip to the next step.</li>
                                <li>
                                    Open <External href={LINKS.workers}>Workers &amp; Pages</External>, choose <Strong>Create</Strong>,
                                    start from <Strong>Hello world</Strong>, name it <Code>{WORKER}</Code> and deploy.
                                </li>
                                <li>Choose <Strong>Edit code</Strong>, replace the code with the script below, and deploy again.</li>
                            </Checklist>
                        ) : (
                            <>
                                <p>
                                    With Node.js installed, save the script below as <Code>index.js</Code> next to this{" "}
                                    <Code>wrangler.toml</Code> in a new folder, then run these commands there:
                                </p>
                                <CodeBlock code={wranglerToml(domain.name)} filename="wrangler.toml" />
                                <CodeBlock code={cliCommands(domain.name)} title="Terminal" />
                            </>
                        )}
                        {script ? (
                            <CodeBlock code={script} filename="index.js" />
                        ) : (
                            <p>The worker script ships with MailService as <Code>worker/index.js</Code>.</p>
                        )}
                        <p>The worker only signs each message and forwards it here. It doesn&apos;t read or keep your mail.</p>
                    </>
                ),
            },
            {
                key: "secrets",
                title: "Add the worker's secrets",
                summary: "Signing secret and inbound URL",
                render: () => (
                    <>
                        <p>
                            {workerMethod === "dashboard" ? (
                                <>Open <Where path={["Workers & Pages", WORKER, "Settings", "Variables and Secrets"]} />, choose <Strong>Add</Strong>, add both with type <Strong>Secret</Strong>, and deploy.</>
                            ) : (
                                <>The <Code>wrangler secret put</Code> commands from the previous step ask for these values.</>
                            )}
                        </p>
                        <div className="grid gap-x-4 gap-y-3 rounded-lg border p-3 sm:grid-cols-[auto_minmax(0,1fr)] sm:items-center [&>*]:min-w-0">
                            <span className="break-all font-mono text-xs text-foreground">{secret}</span>
                            <CopyField value={domain.hmac_secret} masked />
                            <span className="font-mono text-xs text-foreground">INBOUND_API</span>
                            <CopyField value={inboundUrl} />
                        </div>
                        <p>
                            One worker serves all your domains: each has its own secret in it, named after the domain, and
                            INBOUND_API is shared. If you rotate this domain&apos;s secret, update <Code>{secret}</Code> straight
                            away, because its mail is refused until you do.
                        </p>
                    </>
                ),
            },
            {
                key: "route",
                title: "Send the mail to the worker",
                summary: "Catch-all rule",
                render: () => (
                    <>
                        {workerMethod === "cli" ? (
                            <p>
                                Already done: the <Code>addresses</Code> line in <Code>wrangler.toml</Code> made{" "}
                                <Code>wrangler deploy</Code> point the catch-all at <Code>{WORKER}</Code>. To check, open the domain
                                in <External href={LINKS.emailRouting}>Email Routing</External> under <Strong>Routing Rules</Strong>.
                            </p>
                        ) : (
                            <Checklist>
                                <li>In <External href={LINKS.emailRouting}>Email Routing</External>, select <Code>{domain.name}</Code> and open <Strong>Routing Rules</Strong>.</li>
                                <li>Turn on the <Strong>Catch-all rule</Strong> so it shows as Active.</li>
                                <li>Set the action to <Strong>Send to a Worker</Strong>, choose <Code>{WORKER}</Code> and save.</li>
                            </Checklist>
                        )}
                        <p>
                            Cloudflare checks address rules before the catch-all, so if <Code>{domain.name}</Code> already has
                            rules that forward an address elsewhere, change each to <Strong>Send to a Worker</Strong> →{" "}
                            <Code>{WORKER}</Code> too, or that address&apos;s mail never arrives here.
                        </p>
                    </>
                ),
            },
            test,
            sending,
        ];
    }

    return (
        <div className="space-y-6">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <Link href="/settings/domains" className="inline-flex items-center gap-1.5 text-[13px] text-muted-foreground hover:text-foreground">
                    <ArrowLeft className="h-4 w-4" />
                    All domains
                </Link>
                {domains.length > 1 && (
                    <Select value={domain.id} onChange={(e) => go({ domain: e.target.value })} className="w-56" aria-label="Domain to set up">
                        {domains.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
                    </Select>
                )}
            </div>

            <div className="space-y-1.5">
                <h3 className="text-lg font-semibold">Connect {domain.name}</h3>
                <p className="max-w-2xl text-[13px] leading-relaxed text-muted-foreground">
                    Cloudflare Email Routing receives your domain&apos;s mail and a small Email Worker forwards each message
                    here. It all fits in Cloudflare&apos;s free plan.
                </p>
            </div>

            {isAdmin && (
                <div className="grid gap-3 sm:grid-cols-2" role="radiogroup" aria-label="How to set it up">
                    {([
                        ["auto", Zap, "Connect automatically", "Paste a Cloudflare API token and MailService does the setup. About 2 minutes."],
                        ["manual", Hand, "Set up by hand", "Follow the steps in the Cloudflare dashboard yourself. About 10 minutes."],
                    ] as const).map(([key, Icon, title, text]) => (
                        <button
                            key={key}
                            type="button"
                            role="radio"
                            aria-checked={method === key}
                            onClick={() => method !== key && go({ method: key })}
                            className={cn(
                                "flex gap-3 rounded-xl border p-4 text-left transition-colors",
                                method === key ? "border-brand/60 bg-brand/5 ring-1 ring-brand/30" : "hover:bg-accent/50"
                            )}
                        >
                            <span className={cn("flex h-8 w-8 shrink-0 items-center justify-center rounded-lg", method === key ? "bg-brand/15 text-brand" : "bg-secondary")}>
                                <Icon className="h-4 w-4" />
                            </span>
                            <span>
                                <span className="flex items-center gap-2 text-[13px] font-medium">
                                    {title}
                                    {key === "auto" && <span className="rounded-full bg-brand/10 px-1.5 text-[10px] font-medium text-brand">Recommended</span>}
                                </span>
                                <span className="mt-0.5 block text-xs leading-5 text-muted-foreground">{text}</span>
                            </span>
                        </button>
                    ))}
                </div>
            )}

            <div className="grid gap-6 lg:grid-cols-[220px_minmax(0,1fr)]">
                {/* Step list: a rail on wide screens, a progress line on narrow ones */}
                <nav aria-label="Setup steps" className="hidden lg:block">
                    <ol className="space-y-1">
                        {steps.map((s, i) => {
                            const done = i < index;
                            const active = i === index;
                            return (
                                <li key={s.key}>
                                    <button
                                        type="button"
                                        onClick={() => go({ step: s.key })}
                                        aria-current={active ? "step" : undefined}
                                        className={cn(
                                            "flex w-full gap-3 rounded-lg px-2.5 py-2 text-left transition-colors",
                                            active ? "bg-accent" : "hover:bg-accent/50"
                                        )}
                                    >
                                        <span
                                            className={cn(
                                                "mt-px flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[11px] font-medium tabular-nums",
                                                done ? "bg-success/15 text-success" : active ? "bg-brand text-white" : "bg-secondary text-muted-foreground"
                                            )}
                                        >
                                            {done ? <Check className="h-3 w-3" /> : i + 1}
                                        </span>
                                        <span className="min-w-0">
                                            <span className={cn("block text-[13px] leading-5", active ? "font-medium text-foreground" : "text-foreground/80")}>{s.title}</span>
                                            <span className="block truncate text-xs text-muted-foreground">{s.summary}</span>
                                        </span>
                                    </button>
                                </li>
                            );
                        })}
                    </ol>
                </nav>

                <section className="min-w-0 rounded-xl border bg-card">
                    <div className="border-b px-5 py-4">
                        <div className="mb-3 flex gap-1 lg:hidden" aria-hidden>
                            {steps.map((s, i) => (
                                <span key={s.key} className={cn("h-1 flex-1 rounded-full", i <= index ? "bg-brand" : "bg-secondary")} />
                            ))}
                        </div>
                        <p className="text-xs font-medium text-muted-foreground">Step {index + 1} of {steps.length}</p>
                        <h4 className="mt-0.5 text-base font-semibold">{current.title}</h4>
                    </div>
                    <div className="space-y-4 px-5 py-5 text-[13px] leading-relaxed text-muted-foreground">{current.render()}</div>
                    <div className="flex items-center justify-between gap-3 border-t px-5 py-3">
                        <Button variant="ghost" size="sm" disabled={index === 0} onClick={() => go({ step: steps[index - 1].key })}>
                            <ArrowLeft />
                            Back
                        </Button>
                        {index < steps.length - 1 ? (
                            <Button size="sm" onClick={() => go({ step: steps[index + 1].key })}>
                                Next: {steps[index + 1].title}
                                <ArrowRight />
                            </Button>
                        ) : (
                            <Link href="/settings/domains" className={buttonStyles({ size: "sm" })}>
                                <Check />
                                Finish
                            </Link>
                        )}
                    </div>
                </section>
            </div>
        </div>
    );
}

function SendingStep({ domain }: { domain: Domain }) {
    return (
        <>
            {domain.can_send ? (
                <p className="flex items-center gap-2 text-foreground">
                    <Check className="h-4 w-4 text-success" />
                    Sending is set up: mail to outside addresses goes out through your SMTP relay.
                </p>
            ) : (
                <>
                    <p>
                        Cloudflare only receives mail. To send to outside addresses (Gmail, customers, anyone not on this
                        server), add the SMTP credentials from your email provider, such as Resend, Brevo, Amazon SES, Mailgun
                        or Postmark: <Strong>host</Strong>, <Strong>port</Strong> (587, or 465 for TLS), <Strong>username</Strong>{" "}
                        and <Strong>password</Strong>.
                    </p>
                    <p>
                        Verify <Code>{domain.name}</Code> with that provider first and add the DNS records it gives you, so your
                        mail isn&apos;t marked as spam. Keep a single SPF record: add the provider&apos;s include to the one
                        Email Routing created. Until then, people on this domain can still mail each other.
                    </p>
                </>
            )}
            <Link href={`/settings/domains?sending=${domain.id}`} className={buttonStyles({ variant: "outline", size: "sm" })}>
                <Send />
                {domain.can_send ? "Change sending settings" : "Add SMTP credentials"}
            </Link>
        </>
    );
}
