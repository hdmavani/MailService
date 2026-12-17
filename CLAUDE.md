@AGENTS.md

# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

This is a **self-hosted, Cloudflare-fronted email management system**. The architecture uses Cloudflare Email Routing as a security shield to receive emails and forward them to a private VPS for storage and management, keeping the VPS IP hidden from MX records and spam scanners.

**Critical Philosophy**: This project is **infrastructure-first, not UI-first**. It builds "boring, predictable, long-running infrastructure software" using standard Go conventions. Email punishes optimism—strict adherence to the architectural spec is non-negotiable.

## Primary Documentation

- **`cloudflare_based_mail_service_full_stack_project_overview.md`** - PRIMARY SOURCE OF TRUTH
  - Complete architecture diagrams
  - API specifications
  - Security model
  - Mandated project structure
- **`AGENTS.md`** - Agent role boundaries and constraints
- **`docs/AGENT_INSTALL.md`** - Short path for an AI agent deploying with the one-command installer; start here for "install it on my server"
- **`docs/WEBHOOKS.md`** - Webhook payloads, retries and checking signatures
- **`docs/README.md`** - Index of the operator and user guides (`INSTALL`, `CONFIGURATION`, `ADMIN_GUIDE`, `USER_GUIDE`, `TROUBLESHOOTING`, `DEVELOPMENT`). When a change alters what an operator or user does or sees, update the guide it affects; `CONFIGURATION.md` lists every `maild.yaml` key and environment variable
- **`docs/DEPLOY.md`** - Deploy runbook (install, upgrade, rollback, release). Follow it for any deployment; `DEPLOYMENT.local.md` (gitignored, if present) overrides it for this operator's server

**Always** verify implementation decisions against the overview doc before making changes.

## Architecture Flow

### Inbound Email
```
Internet → Cloudflare MX → Cloudflare Email Worker → Backend API (VPS) → Disk (.eml) + DB (metadata)
```

### Outbound Email
```
Frontend/API ─┬→ recipient on a hosted domain → Disk (.eml) + DB, straight to their inbox
              └→ anyone else → SMTP Relay (Resend/SES/Brevo) → Recipient
```
Receiving is only Cloudflare Email Routing; sending to the internet is only through the SMTP credentials an admin sets per domain (`domains.outbound_config`, Settings → Domains → Sending). There is no built-in MTA. A send splits its envelope (`splitRecipients` in `internal/http/local_delivery.go`): addresses on domains in the `domains` table are stored locally without the Bcc header, exactly like inbound mail. Only the rest goes to the relay (`SendRequest.RelayTo`). A domain with no relay can still mail colleagues; outside recipients are refused before anything is stored.

**Key Principle**: Cloudflare handles exposure, your server handles ownership.

## Technology Stack

- **Backend**: Go 1.22+
- **Edge**: Cloudflare Workers (JavaScript)
- **Database**: SQLite (metadata only; maild turns on WAL and a busy timeout in `db.New`). Postgres is not supported: the SQL uses FTS5 and `VACUUM INTO`
- **Storage**: Local filesystem (`.eml` files are source of truth)
- **Frontend**: Next.js 14+ (TypeScript, TailwindCSS)

## Project Structure

```
mail-service/
├── backend/            # Go Backend
│   ├── cmd/maild/      # Binary entrypoint (keep main.go small)
│   ├── internal/       # Private application code
│   │   ├── config/     # Configuration loading
│   │   ├── http/       # HTTP server infrastructure only
│   │   ├── inbound/    # Email ingestion (handler, validator, streaming)
│   │   ├── mailstore/  # Durable email storage (disk is source of truth)
│   │   ├── parser/     # Lightweight header parsing only
│   │   ├── domain/     # Multi-domain isolation
│   │   ├── mailbox/    # Which account reads which address
│   │   ├── email/      # Email metadata entities
│   │   ├── outbound/   # Outbound mail abstraction (SMTP providers)
│   │   ├── security/   # HMAC validation, Cloudflare IP checks, rate limits
│   │   ├── search/     # Inbox search and filtering
│   │   ├── webui/      # Serves the dashboard embedded from webui/dist
│   │   ├── mobileapp/  # The Android APK embedded for download (mobileapp/dist)
│   │   └── db/         # Database lifecycle and migrations
│   ├── pkg/            # Reusable utilities (logger, etc.)
│   ├── configs/        # Configuration files
│   ├── go.mod
│   └── go.sum
├── frontend/           # Next.js Dashboard (static export, embedded in maild)
├── mobile/             # Native apps: android/ (Kotlin, Compose), ios/ (Swift, SwiftUI); see mobile/README.md
├── worker/             # Cloudflare Email Worker
├── agents/mail-router/ # Optional Claude topic router beside maild (own go.mod); uses only the public API
└── scripts/            # build.sh (one binary) and deployment scripts
```

**Architectural Rules**:
- No circular dependencies
- Disk before database (DB can be rebuilt from `.eml` files)
- Nothing in `pkg/` may import `internal/`
- Keep Workers dumb—no parsing, storage, or business logic
- Cloudflare setup from the dashboard (`internal/cloudflare`, `POST /api/domains/{id}/cloudflare`, admin and session only): the admin pastes an API token for one run; maild uploads one shared Worker per Cloudflare account, `mailservice-inbound` (`backend/internal/cloudflare/worker.js`, a copy of `worker/index.js` kept identical by a test), adding the domain's secret as `secret_text` binding `cloudflare.SecretName(domain)` (`HMAC_KEY_EXAMPLE_COM`; the Worker computes the same name, falling back to `HMAC_KEY` for older one-domain Workers) plus `INBOUND_API`, with `keep_bindings: ["secret_text"]` so other domains' secrets stay, enables Email Routing, points the catch-all at it and moves every enabled address rule to it. The token is never logged and only sent to `api.cloudflare.com`. It is kept only when the admin chooses to save it and `cloudflare.token_key` is set: `internal/cftoken` seals it with AES-256-GCM (row ID as associated data) in `cloudflare_tokens`, and no API response ever contains it (`GET/POST/DELETE /api/cloudflare/tokens`, `GET /api/domains/{id}/cloudflare/token` finds a saved token that can see the domain; all admin and session only). Adding a domain starts from Cloudflare: `GET /api/cloudflare/tokens/{id}/zones` lists a saved token's domains, `.../zones/{zone}/email` inspects its routing and Workers read-only (`cloudflare.Inspect`; a Worker with `INBOUND_API` and an `HMAC_KEY`/`HMAC_KEY_*` binding is a MailService Worker), and `POST /api/domains/cloudflare` creates the domain and runs Connect on the chosen Worker (`Setup.Worker`), writing the new domain's secret into it. Cloudflare never returns secret values, so an existing Worker's old secret is never read, only replaced. When you change `worker/index.js`, copy it over
- Multi-domain support from day one
- Mailbox isolation: an admin assigns addresses to users (`internal/mailbox`). Inbound mail gets `emails.owner_id` from the address that received it ("" when no one holds it). Every email read goes through `email.Viewer`: users see only their own mail, other IDs answer 404; admins (`Viewer.All`) see everything
- Users send and save drafts only as their own addresses; admins as any address on a configured domain
- Dashboard sessions are an `HttpOnly`, `SameSite=Strict` cookie (`auth.SessionCookie`, `Secure` when `security.IsHTTPS`) set by `/api/login` and cleared by `/api/logout`. Sessions don't expire on their own: each sign-in is a `sessions` row named by the token's `sid` claim, the token and cookie last 400 days and are renewed once a day while used, `/api/logout` ends that session server-side, and a password change ends all of them (tokens without `sid` from before work until their 24h expiry and are never renewed); the middleware accepts it for login sessions only (never `mvat_` tokens) and requires `X-Requested-With` on changes made with it. The dashboard never reads the token. maild sets security headers itself (`internal/http/headers.go`: CSP with `connect-src 'self'`, frame/referrer policy, HSTS over HTTPS)
- New mail shows up without a reload: `useMailCheck` (`frontend/lib/mailCheck.ts`) refreshes lists and counts every 30 s while the tab is visible and the moment the reader returns to it. `useNewMailWatcher` (`lib/newMail.ts`, in `AppShell`) keeps the unread count in the tab title and, when this browser turned notifications on (Settings → Account; `localStorage`, browser permission), shows a desktop notification for inbox mail that arrives while the tab is hidden (checked every minute there). The Android app does the same with WorkManager every 15 minutes (`notify/NewMail.kt`). There is no push service. Open dashboards also hear of arrivals at once over Server-Sent Events: `GET /api/events` (session only, `internal/http/events.go`) sends `event: mail` with only the folder, to the owner's streams and every admin's, from `mailStored` (inbound and local delivery, not imports); the dashboard keeps one `EventSource` per tab (`onMailArrival` in `lib/mailCheck.ts`) and reloads through the normal API, so visibility is unchanged. At most 8 streams per account, a ping every 25 s, each closed after 30 minutes so a suspended account stops listening; `Shutdown` ends them
- Conversations (`email/threads.go`, migration 000018): every stored message gets `emails.thread_id` from Message-ID, In-Reply-To and References (`email_refs` keeps each message's references, at most the last 20, so a reply that arrives before its original still joins it; threads that a message links are merged). `Repository.Insert` assigns it; maild threads older mail at startup (`BackfillThreads`). Visibility is unchanged: a thread can span accounts, and each reader only ever gets their own messages of it. `/api/emails?threads=1` lists one row per conversation (its newest message in the folder, with `thread_count` and `thread_unread` over the reader's messages outside drafts and trash); `GET /api/emails/{id}/thread` (mail:read) returns the conversation oldest first. The dashboard threads Inbox, Sent, Archive, Spam and Promotions; opening a conversation reads all of it, and archive, spam, delete and move act on every message of it in that folder. The apps and MCP list single messages (the default)
- Two-step sign-in (`internal/totp`, migration 000017): an account can require a code from an authenticator app (RFC 6238: SHA-1, 6 digits, 30 s, ±1 step). `/api/login` takes `code`; a right password without one answers 401 with `X-Two-Factor: required` (not counted as a failure), a wrong code is a failed sign-in, and wrong codes are also limited to 5 per account per 15 minutes. Each code works once (`users.totp_last_step`). Ten one-time recovery codes are stored as SHA-256 hashes (`recovery_codes`). The secret is sealed with `cloudflare.token_key` like domain secrets (`user.Repository.SetSealer`) and never loaded into `user.User` (only `two_factor`). Setup, enable, disable and new recovery codes are `/api/me/two-factor/*` (session only; setup needs the password, disable and new codes the password and a code); turning it on signs out every other session. Admins turn it off for an account with `DELETE /api/admin/users/{id}/two-factor`, operators with `create-admin -reset-two-factor`. Agent tokens are unaffected
- Domain signing secrets and relay configs (SMTP passwords) are encrypted at rest with `cloudflare.token_key` (`domain.Repository.SetSealer`, values prefixed `enc:v1:`; maild encrypts older plaintext rows at startup). SMTP passwords are never returned by the API (`redactOutbound`; an empty `smtp_pass` on update keeps the saved one)
- Client addresses (rate limits, logs) come from `security.ClientIP`: X-Forwarded-For is read only from `security.trusted_proxies` (loopback by default), right to left, stepping past at most one Cloudflare hop. Never read forwarding headers directly
- Filing (`internal/filter`): arriving mail (inbound, imported, local delivery) gets a `spam` or `promotion` flag and shows under Spam or Promotions instead of the inbox; nothing is dropped. Spam: the reader's blocked senders (`blocked_senders`, per account; for mail no one holds, any admin's blocks), an upstream X-Spam verdict, or the topmost Authentication-Results failing DMARC (or SPF with no passing DKIM). Promotion: List-Unsubscribe-Post, Precedence: bulk, or a marketing X-Mailer (plain List-Id/List-Unsubscribe stays in the inbox). Readers move mail with `POST /api/emails/{id}/spam|promotion|inbox` (mail:modify); `/api/blocked-senders` is session only, and blocking files that sender's existing mail under Spam
- Rules (`internal/filter/rules.go`, migration 000023) are each account's own (`rules` keyed by account, up to 100, each with up to 10 conditions on From, To/Cc or Subject: contains, doesn't contain, is, ends with; all or any). `Filter.File` runs them on arriving mail (inbound, imported, local delivery) after the block list (a blocked sender always goes to Spam) and the header filing, which a rule can override: move to Inbox, Archive, Promotions, Spam or Trash (the first matching rule that names a folder wins), mark read, star, tag (one of the account's own tags), stop. Stars and tags are written after insert (`Filing.Mark`) as the rule's owner's marks. Mail no one holds gets every active admin's rules, oldest admin first for the folder. A rule never drops mail. `/api/rules` (list, create, `PUT`/`DELETE /api/rules/{id}`, `POST /api/rules/reorder`, `POST /api/rules/{id}/run` to apply one to the inbox it covers) is session only; Settings → Rules. Deleting an account removes its rules. A condition can also test the message text (`body`, contains or doesn't contain only), read at arrival with `parser.ArrivalText` (and from disk by Run now)
- Server block list (`filter.ServerBlocks`, migration 000025, `/api/admin/blocklist`, admin and session only, audited; Settings → Server block list): up to 500 lowercase values matched as "contains" on sender, subject or body. `Filter.File` checks it right after the reader's blocked senders: a match goes to Spam and no rule applies. Arriving mail only; nothing is dropped
- Sign-in codes (migration 000025): arriving mail (inbound, imported, local delivery) gets `emails.code` from `parser.FindCode` (4 to 8 digits, or capitals with a digit, near a keyword such as code, verification, OTP; no AI, nothing leaves the server). Listings, webhooks (`data.code`) and desktop notifications carry it; the dashboard shows a copy chip (`CodeChip`)
- Admin statistics (`GET /api/admin/stats`, admin and session only; Settings → Statistics): counts only (accounts, domains, addresses, messages, last 30 days per day, per domain, disk incl. free space via `statfs`)
- Branding (settings keys `branding.*`; Settings → Branding): `GET /api/branding` and `/api/branding/background` are public (the sign-in page), `GET /api/banner` is session only, `PUT /api/admin/branding` and `PUT/DELETE /api/admin/branding/background` are admin and session only. The picture is checked by its bytes (PNG, JPEG, WebP, up to 2 MB). The dashboard reads the name through `useBranding` (`lib/branding.ts`); `NEXT_PUBLIC_APP_NAME` stays the default
- Favorites and tags (`internal/tag`, migration 000015) are each reader's own marks, never part of the message: `email_favorites` and `email_tags` are keyed by account (a tag belongs to one account in `tags`: up to 100, names unique ignoring case, one of nine colors), so an admin reading someone's mail has their own stars and tags and neither sees the other's. Never put them in `emails.flags`, which every reader shares. Listings return them for the caller only (`Email.Favorite`, `Email.Tags` as tag IDs, filled from `Viewer.UserID`). `/api/emails` takes `favorite=1` and `tag=<id>` (another account's tag ID matches nothing) and the folder `all`, every folder but the trash, which is what Favorites (`/favorites`) and a tag's screen (`/tagged?tag=<id>`, a query string because the export has no dynamic routes) list. `POST/DELETE /api/emails/{id}/favorite` and `/tags/{tag}` and `POST /api/tags` are mail:modify, `GET /api/tags` is mail:read, renaming and deleting tags (`PUT/DELETE /api/tags/{id}`, Settings → Tags) is session only. Deleting a message, a tag or an account removes its rows
- Contacts (`internal/contact`, migration 000016) are each account's own address book: `contacts` is keyed by account (up to 2000, one per address ignoring case, with an optional name and note), so no one, admins included, sees another account's. `GET /api/contacts` is mail:read, so an agent can look an address up (MCP `list_contacts`, with an optional `query` over name, address and note); saving, changing and deleting (`POST /api/contacts`, `PUT/DELETE /api/contacts/{id}`, Settings → Contacts) is session only. The dashboard loads them once (`ContactsContext`): To, Cc and Bcc (`RecipientInput`) offer them as you type and write the pick as `Name <address>, ` (`formatRecipient`, the form `net/mail` parses), the reader saves a message's sender, and Write on a contact opens compose addressed to them (`composeTo`). Recipients stay plain comma-separated text; a contact is never needed to send. Deleting an account removes its contacts
- Undo send and scheduled send (`internal/http/outbox.go`, migration 000020): `POST /api/emails/send` takes `delay` (seconds, up to 60: the undo window) or `send_at` (RFC 3339, up to a year ahead; a time already passed sends at once) and answers 202 `{id, status: "scheduled", send_at}`. The message is checked, built, stored on disk (Bcc included, dated at its send time) and recorded under "sent" exactly as for an immediate send, with the `scheduled` flag and `emails.send_at` (Unix seconds; 0 otherwise). Nothing is buffered in memory: `Server.RunOutbox` (started by maild) checks every 5 s and sends what is due from the stored file (`outbound.RequestFromMessage`; recipients get it with the Bcc header removed by `outbound.WithoutBcc`) through the same `deliverSent` as immediate sends, sorting recipients afresh. `POST /api/emails/{id}/cancel-send` (mail:send) turns a waiting message into a draft and returns it; moving one to the trash cancels it too. Both send and cancel take it out of the queue with one conditional update (`email.ClaimScheduled`), so a message is never both. Waiting mail lists under the `scheduled` folder (Sent shows `send_at = 0` only). The dashboard keeps an undo window per browser (Settings → Account, default 10 s; Undo reopens compose with the message, attachments included), offers schedule times beside Send, and lists Scheduled with Cancel send. The apps send at once
- Signatures (`internal/signature`, migration 000019) are each account's own, one per address it sends from (`signatures` keyed by account and lowercase address, up to 200, 10 KB of HTML each; an admin sending as someone's address has their own). `GET/PUT /api/signatures` are session only; PUT checks `mayUseAddress` and a configured domain, and content with no text or image removes it. The server never adds them to mail: compose does. The dashboard (Settings → Signatures) puts the sanitized HTML in a `.mv-signature` block (blank line, `-- `, signature) above a reply's quote and swaps it when From changes; the apps append the plain-text `text` (`parser.HTMLToText`) the same way. A continued draft keeps what it has. Deleting an account removes its signatures
- Backups and retention (`internal/maintenance`, migration 000021): maild copies the database with `VACUUM INTO` once a day (`backup.dir`, default `backups` beside the SQLite file; newest `backup.keep`, default 7, files 0600; `backup.disabled` turns it off) and every hour deletes for good, row first then file, mail in the trash longer than `retention.trash_days` (counted from `emails.deleted_at`, which `UpdateFlags`, `Restore` and `ClaimScheduled` keep in step with the `deleted` flag) and spam older than `retention.spam_days` (settings, default 30, 0 keeps it; scheduled mail is never purged). Settings → Backups: `GET/POST /api/admin/backups`, `GET /api/admin/backups/{name}` (snapshot names only), `GET /api/admin/backups/archive` (`.tar.gz` of a fresh `mail.db` and `mailstore/`, without `.incoming`) and `PUT /api/admin/retention`, all admin and session only and audited. Nothing includes `maild.yaml`: its `token_key` must be kept apart. Restore steps are in `docs/DEPLOY.md`
- Full-text search (`internal/search`, migration 000022): `q` on `/api/emails` (dashboard, apps, MCP `search_emails`) matches any part of the subject, sender or recipients as before, or every typed word as the start of a word anywhere in the message, body and attachment names included, ignoring case and accents. `email_fts` is a contentless FTS5 index (no copy of the text; `email_index` maps its rowids to email IDs) filled by `search.Indexer` from the `.eml` files in the background, newest first, a few seconds after mail is stored and for all older mail at first start; storing a message never waits on it. A trigger on `emails` deletes a message's index rows however it is deleted. `search.Match` quotes every word, so nothing typed is FTS5 syntax. Visibility is unchanged: the match is one more condition inside the viewer's scope
- Reading mail never reports back to the sender on its own: HTML renders in a sandboxed iframe whose CSP blocks remote content, with DNS prefetch off and no Referer; `<link>`, `<meta>`, `<base>` and `ping=` are stripped (`sanitizeEmailDocument`). "Show images" asks first (it reveals the open), and every web link click goes through `LinkDialog`, which shows the real destination and offers it without redirects and tracking parameters (`frontend/lib/tracking.ts`)
- Attachment previews (`frontend/lib/preview.ts`, `AttachmentPreview`): the dashboard shows attachments from the copy it already parsed, never fetching them again. What can be shown is decided from the bytes, never the sender's type or name: PNG, JPEG, GIF, WebP and BMP signatures and SVG (only ever in an `<img>`) as images, `%PDF-` as a PDF in an unsandboxed iframe (browsers refuse PDFs in sandboxed frames; the blob's type is `application/pdf` only for real PDF bytes), and UTF-8 text files up to 2 MB as escaped text (the first 200,000 characters). Anything else, including an "image" whose bytes aren't one, only downloads. Image attachments get thumbnails; the viewer moves between previews with the arrow keys. The apps hand attachments to the phone's own viewer
- Importing mail (`internal/importer`): admins bring in mail from Resend or `.eml` files under Settings → Import mail (`POST /api/admin/import/eml?address=`, `/api/admin/import/resend/list`, `/api/admin/import/resend/email`; admin and session only) or with `cmd/import-eml`. Same path as inbound after verification: disk first, then metadata, duplicates (same Message-ID in the mailbox) skipped, owner from the address. `received_at` is the provider's receive time, else the Date header capped at now. A whole domain can be imported (`domain` instead of `address`: everything Resend lists, routed by To/Cc recipients on the domain). A Resend API key is sent per request, used only for that request, never stored or logged, or named by `key_domain`: a domain whose relay is `smtp.resend.com` lends its saved SMTP password (an API key) server-side, never returned (`GET /api/admin/import/resend/keys` lists only names); raw download links are https only and dialed through `outbound.PublicDialContext`
- Domains are admin-managed (`POST/PUT/DELETE /api/domains` need the admin role). Users list only the domains their addresses are on, without secrets or relay credentials
- Webhooks (`internal/webhook`, migration 000024, `docs/WEBHOOKS.md`): each account's own HTTPS endpoints (up to 10; all its inboxes or one; an admin's also cover inboxes no one holds, never other accounts' mail). `mailStored` queues an `email.received` event (the message's details and folder, never its body) for inbound and locally delivered mail, not imports; `Service.Run` sends them in the background from `webhook_deliveries`, at least once, retrying after 1 m, 5 m, 30 m, 2 h and 6 h, and keeps finished events 7 days. Requests are signed (`X-MailService-Signature: sha256=` HMAC of timestamp, `.`, body) with a `whsec_` secret shown only at creation and sealed with `cloudflare.token_key` when set. URLs must be `https` on a public host (`outbound.CheckHost`), are dialed through `outbound.PublicDialContext`, and redirects aren't followed; failure messages never name addresses of the server's network. `/api/webhooks` (list, create, `PUT`/`DELETE /api/webhooks/{id}`, `POST .../test`, `GET .../deliveries`) is session only; Settings → Webhooks. Deleting an account removes its webhooks
- Agent access (`internal/apitoken`, `docs/AGENT_ACCESS.md`): users create `mvat_` tokens with scopes (`mail:read`, `mail:draft`, `mail:modify`, `mail:send`). Only a SHA-256 hash is stored. A token acts with a plain user's rights even for admins (the auth middleware hands handlers a copy of the account with the user role). Every authenticated route is either behind `auth.RequireScope` or `auth.SessionOnly`, so a new route must pick one. `POST /api/mcp` is the MCP endpoint (stateless Streamable HTTP); its tools call the REST handlers in-process, so they share the same checks. Password changes and resets revoke the account's tokens
- Mobile apps (`mobile/`, spec in `mobile/README.md`): native Android and iOS clients of the same REST API. They sign in with `/api/login` and send its token as `Authorization: Bearer` (a login session, so session-only routes work; no cookie, no `X-Requested-With`). They read mail through `GET /api/emails/{id}/content` (`parser.ReadContent`: decoded headers, text, the sender's uncleaned HTML, numbered attachments) and `GET /api/emails/{id}/attachments/{index}` (`parser.OpenAttachment`, always `application/octet-stream` as a download), both mail:read, so MIME is parsed only in Go. The apps render HTML with JavaScript off, network blocked and a CSP, embed `cid:` images as `data:` URIs, confirm every link with the dashboard's tracking rules, and keep the token in the Keychain / Android Keystore. A change to an API the apps use must keep both apps working, and a privacy rule changed in the dashboard (`sanitize.ts`, `tracking.ts`) should change in `HtmlHardener`/`HTMLHardener` and `LinkCheck` too. maild hands out the Android app: `internal/mobileapp` embeds `dist/MailService.apk` (`ANDROID_APK=... scripts/build.sh`; releases build and sign it when the `ANDROID_KEYSTORE_BASE64` secrets exist), served publicly at `GET /download/MailService.apk` (resumable, 15-minute write deadline) and described by the public `GET /api/apps`; the dashboard offers it under Settings → Mobile app and on the sign-in page
- Updates (`internal/update`, `handlers_update.go`): `GET /api/about` (session only) gives everyone the version (`main.version`), shown under the Settings list. Settings → Updates (`GET /api/admin/update`, `POST .../check`, `POST .../install`, `PUT .../auto`; admin and session only, audited) checks GitHub's latest release (no drafts or pre-releases; installable only with this arch's archive, `SHA256SUMS`, `SHA256SUMS.sig` and `install.sh`). maild never replaces itself: it writes only the version into the request file named in `{update.state_dir}/updater.conf` (`/var/lib/mailservice/update-request`), `mailservice-update.path` runs `mailservice-update --from-dashboard` as root, which accepts only a newer `vX.Y.Z`, checks `SHA256SUMS.sig` with `ssh-keygen -Y verify` against the `RELEASE_KEYS` it was installed with (never keys from the download), verifies the release's `install.sh` against `SHA256SUMS` and runs it, handing over the checked `SHA256SUMS` (`MAILSERVICE_RELEASE_DIR`) (backup, restart, rollback), and reports in `status` and `last.log` there. Automatic updates (`update.auto` setting) check every 6 h and install a release out for a day, never retrying a failed one. Source builds and `update.disabled` show the version only
- One port: maild serves the API and the dashboard. `/api/*` and `/health` are routes; every other path goes to `internal/webui` (the `frontend/` static export embedded at build time). Unknown `/api` paths stay plain 404s. Dashboard and API share an origin, so there are no CORS headers and no API URL setting. The dashboard must stay a static export: client components only, no server actions, API routes, middleware or dynamic `[param]` routes

### Accounts and mailboxes

- Roles: `admin` (manages domains, accounts and addresses; reads all mail) and `user` (reads and sends as their assigned addresses). Status `suspended` blocks sign-in and rejects existing tokens, because the auth middleware reloads the account on every request
- Inboxes: admins create addresses on a domain (`POST /api/admin/inboxes`), for an account or for no one. A `mailboxes` row with `user_id = ''` is an inbox no one holds: its mail has `owner_id = ''`, so only admins read it, and admins send as it. Assigning it to an account later takes the row over. `GET /api/inboxes` lists the inboxes the caller reads (all of them for admins) with unread counts; `?address=` on `/api/emails` and `/api/emails/unread-count` narrows to one inbox. The sidebar lists them under each domain
- Assigning an address claims only the mail it received while unassigned (`owner_id = ''`). Removing an address keeps its mail with the previous holder; a deleted account's mail keeps its old owner ID, so only admins see it and a later holder of the address can't claim it
- There are no plans or quotas (removed in migration 000009)
- The first admin is created with `cmd/create-admin`; maild logs a warning at startup when no active admin exists

## Common Commands

### Build (dashboard embedded, one binary)
```bash
scripts/build.sh          # → backend/bin/maild, backend/bin/create-admin
```

### Build Backend only (serves the API, no dashboard)
```bash
cd backend
go build -o bin/maild ./cmd/maild
```

### Run Backend
```bash
cd backend
./bin/maild
```

### Test Backend (when implemented)
```bash
cd backend
go test ./...
```

### Run specific package tests (when implemented)
```bash
cd backend
go test ./internal/inbound/...
```

### CI and releases
- `.github/workflows/ci.yml` runs on pushes and PRs: gofmt, go vet, go test, frontend typecheck and static export build, Worker syntax check
- `agents/mail-router` is a separate Go module (Anthropic Go SDK, Go 1.25) that maild never imports: it hears of mail by webhook or polling, classifies it with Claude into configured topics, tags it with an `mvat_` token (mail:read, mail:modify) and POSTs a signed `email.routed` handoff to each topic's agent. CI runs its gofmt, vet and tests in the `mail-router` job. Keep AI out of maild itself
- `.github/workflows/mobile.yml` runs when `mobile/` changes: Android unit tests and debug APK (uploaded as an artifact), and an unsigned iOS simulator build on macOS. `mobile/android` builds with `./gradlew assembleDebug` (JDK 17+, Android SDK 36); `ApiIntegrationTest` runs the app's API client against a live maild when `MAILD_TEST_URL`, `MAILD_TEST_USER` and `MAILD_TEST_PASSWORD` are set
- `.github/workflows/release.yml` runs on a `v*.*.*` tag: same checks, builds the dashboard export once and (with the Android signing secrets) the signed APK, embeds them in static linux/amd64 + arm64 `maild` builds (`SKIP_WEB=1 scripts/build.sh`), and attaches those archives, the APK and `SHA256SUMS` to a **draft** GitHub Release. Releases are signed off GitHub: `scripts/release.sh vX.Y.Z`, run on the maintainer's Mac where the key `~/.ssh/mailservice-release` lives, pushes the tag, waits for the draft, checks its `install.sh` equals the tag's, signs `SHA256SUMS` (`ssh-keygen -Y sign -n mailservice-release`), uploads `SHA256SUMS.sig` and publishes. The public key is `RELEASE_KEYS` in `scripts/install.sh`; never put the private key in GitHub secrets
- The dashboard always calls `/api` on its own origin; `npm run dev` proxies `/api` and `/health` to `MAILD_URL` (default `http://localhost:9876`)
- `scripts/install.sh` is published with each release as `install.sh`: `curl -fsSL .../releases/latest/download/install.sh | sudo sh` installs (user, config, systemd service, first admin) and installs `mailservice-update`, which backs up `mail.db` and the config, upgrades, and rolls back if `/health` fails. It must stay POSIX sh (CI runs shellcheck -s sh)
- `maild -version` prints the version injected with `-ldflags "-X main.version=..."`

### Frontend Development
```bash
cd frontend
npm install
npm run dev               # :3000, proxies /api to maild on :9876
```

### Build Frontend
```bash
cd frontend
npm run build             # static export in out/; scripts/build.sh embeds it
```

## Branch Policy

- Work directly on `main`. Do not create, switch to, or commit on another branch or a git worktree unless the user names a different branch for the task.
- When the user names a branch, use it for that task only, then go back to `main` for later work unless told otherwise.
- Before starting, run `git fetch origin` and check `git log HEAD..origin/main`; if `main` is behind, fast-forward it (`git pull --ff-only`) so work isn't built on a stale base.
- Commit and push only when the user asks.

## Development Workflow

### Security-Critical Rules

1. **Inbound Email Validation** (3 layers):
   - Layer 1: Accept only Cloudflare IP ranges, checked on the hop: the address that connected to our own proxies (`security.HopIP`), never a caller-supplied header
   - Layer 2: HMAC signature verification (domain-scoped secret). The secret and timestamp are checked before the body is read; each signature is accepted once (a replay within the skew window → 403)
   - Layer 3: Payload size limits, stream to disk (never buffer fully). The body streams through the HMAC check into `{root}/.incoming/` and is moved into its mailbox only if the signature matches (`mailstore.StoreVerified`), so a rejected request leaves no file or folder

2. **Never expose SMTP ports** - Use relay abstraction for outbound

3. **Never trust inbound payloads blindly** - Validate before persisting

### Email Storage Pattern

- A stored file is fsynced, renamed out of `.incoming/`, and its folders fsynced before maild answers; the hourly maintenance run removes `.incoming/` uploads older than a day
- Store raw emails as `.eml` files in deterministic paths:
  ```
  /mailstore/{domain}/{mailbox}/YYYY/MM/{uuid}.eml
  ```
- Parse only headers for metadata
- Database stores metadata only (message_id, from, to, subject, received_at, file_path, flags)
- Full MIME parsing is deferred

### Inbound API Specification

**Endpoint**: `POST /api/inbound/email`

**Required Headers**:
```
X-Mail-Domain: example.com
X-Mailbox: user@example.com
X-Mail-Signature: <HMAC_SHA256>
X-Mail-Timestamp: <unix_epoch>
Content-Type: message/rfc822
```

**Body**: Raw RFC-822 email (binary-safe, no base64/JSON wrapping)

**HMAC Signature**:
```
signature = HMAC_SHA256(
  secret_for_domain,
  timestamp + '\n' + raw_email_bytes
)
```

**Validation**: Timestamp max skew ±300s, signature mismatch or reused signature → 403, body over `storage.max_size_bytes` → 413

**Response**: `202 Accepted` with `{"id": "uuid", "status": "stored"}`. A retry of a message already stored (same Message-ID in the same mailbox) is answered `202` with `{"id": "<first copy>", "status": "duplicate"}` and its new file is removed

### Cloudflare Worker Pattern

The worker in `worker/index.js` must remain minimal:
- Receive email from Cloudflare routing
- Attach routing metadata (domain, mailbox, timestamp)
- Sign with HMAC
- Forward raw email to backend
- **No parsing, storage, or business logic**
- When maild doesn't answer 2xx (or within 25 s), forward the message unchanged to `FALLBACK_ADDRESS` if that secret is set (a verified Email Routing destination; `docs/DEPLOY.md` Step 8); otherwise throw, so Cloudflare retries and then bounces

## Non-Goals

This project **intentionally does NOT**:
- Compete with Gmail or provide IMAP/POP3
- Handle end-user spam filtering
- Support public mailbox access
- Replace enterprise mail platforms

This is a **controlled mail ingestion system** and operator dashboard.

## Agent Constraints (from AGENTS.md)

When working on this codebase:

- **Backend Agent**: Handle inbound API, file storage, metadata indexing, search—never expose SMTP ports or trust payloads blindly
- **Cloudflare Agent**: Keep Workers lightweight—no heavy parsing, storage, or business logic
- **Security Agent**: Enforce token rotation, HMAC validation, IP allowlists—can block releases
- **Frontend Agent**: Build read-only dashboard with safe HTML rendering only

## Design Principles

- **One binary** - Single `maild` process
- **Disk before database** - `.eml` files are source of truth
- **Dumb edge, strict core** - Workers stay simple, backend enforces rules
- **SMTP is optional, inbound is sacred** - Receiving mail is core, sending is abstracted
- **Multi-domain from day one** - Scale across domains without duplicating infrastructure
- **Rebuildable state** - Database can be reconstructed from disk

## Configuration

Example config in `backend/configs/maild.example.yaml`:
- Server port/host
- HMAC secrets (domain-scoped, rotatable)
- Cloudflare IP allowlist
- Storage root directory
- Database DSN

Never commit secrets—use environment variables or external secret management.

## Future Enhancements (Post-MVP)

- Spam scoring (Rspamd)
- S3-based mailstore

## Code Style Notes

- Follow standard Go conventions
- Keep `backend/cmd/maild/main.go` small and explicit (no business logic)
- Use context propagation for request lifecycle
- Stream large payloads, never buffer fully in memory
- Fail loudly on startup errors
- Log audit entries for all inbound mail
