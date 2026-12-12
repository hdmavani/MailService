# Cloudflare‑Based Mail Service – Full‑Stack Project Overview

## 1. Project Purpose

Email is ancient, hostile, and unforgiving. Running a traditional mail server directly on a VPS exposes the server IP to spam abuse, blacklists, and deliverability nightmares. The goal of this project is to build a **self‑hosted, Cloudflare‑fronted email management system** that:

- Receives emails safely via **Cloudflare Email Routing**
- Stores emails securely on your own infrastructure
- Provides a **web‑based inbox UI** (search, filter, delete, view)
- Allows **replying to selected emails** via a pluggable SMTP relay
- Supports **multiple domains** without duplicated infrastructure
- Keeps your VPS IP **out of MX records and spam scanners**

This is **not** a Gmail replacement. It is a controlled, developer‑friendly mail ingestion and management platform.

---

## 2. High‑Level Architecture

```
Inbound Email Flow
──────────────────
Internet
  ↓
Cloudflare MX (Email Routing)
  ↓
Cloudflare Email Worker
  ↓  HTTPS (signed request)
Inbound Mail API (VPS)
  ↓
Mail Storage (.eml files + metadata DB)
  ↓
Web App Inbox UI

Outbound Email Flow
───────────────────
Web App / API
  ↓
SMTP Relay (SES / Brevo / Resend)
  ↓
Recipient
```

Key principle: **Cloudflare handles exposure, your server handles ownership.**

---

## 3. Core Features

### 3.1 Inbound Email Handling

- Accept emails from Cloudflare Email Workers only
- Receive full raw RFC‑822 email payload
- Validate authenticity using:
  - Shared secret / HMAC
  - Cloudflare IP allowlist
- Persist emails without parsing loss

### 3.2 Email Storage

**File Storage**
- Raw emails stored as `.eml`
- Deterministic directory structure

```
/mailstore/
  └── {domain}/
      └── {mailbox}/
          └── YYYY/MM/
              └── {uuid}.eml
```

**Database Storage (Metadata Only)**
- Fast search and filtering
- No MIME blobs in DB

Stored metadata:
- message_id
- from_address
- to_address
- subject
- received_at
- file_path
- flags (read, deleted, replied)
- domain_id

---

## 4. Full‑Stack Application Scope

### 4.1 Backend (Mail API)

Responsibilities:
- Inbound email ingestion
- Email indexing
- File management
- Search & filtering
- Outbound email sending (via relay abstraction)

Recommended stack (flexible):
- Runtime: Node.js / Bun / Go
- Framework: Express / Fastify / Hono
- DB: PostgreSQL or SQLite (initial)
- Storage: Local disk (upgradeable to S3 later)

Key services:
- `InboundService`
- `MailStoreService`
- `SearchService`
- `OutboundMailerService`

---

### 4.2 Frontend (Mail Dashboard)

A private admin‑style web UI.

Delivery: the dashboard is a static export of `frontend/` (Next.js
`output: 'export'`, no Node server) embedded in the `maild` binary
(`internal/webui`, built by `scripts/build.sh`). maild serves it and the API on
one port: `/api/*` and `/health` are the API, every other path is the
dashboard. The dashboard calls `/api` on its own origin, so there is no API URL
to configure and the API sends no CORS headers.

Features:
- Inbox per domain
- Mail list view
- Full email viewer (rendered safely)
- Search (subject, sender, date)
- Filters (unread, domain, date range)
- Delete (soft delete)
- Reply to email

Non‑features (by design):
- IMAP
- POP3
- Public mailbox access
- Self‑service signup (accounts are created by an admin)

This is an **operator dashboard**, not consumer email. The admin sets up
domains and creates accounts, giving each account the addresses (mailboxes)
it reads. A user sees only the mail of their own addresses and sends only as
them; the admin reads every mailbox. There are no plans or quotas: one
server, any number of domains, kept simple to deploy again elsewhere.

Mail between people on domains this server hosts never leaves the server: a
send stores it straight in each colleague's inbox. Only outside recipients go
through the domain's SMTP relay, so a company that only mails itself needs no
paid sending service.

---

## 5. Domain & Multi‑Tenant Design

### 5.1 Domain Model

Each domain:
- Uses Cloudflare Email Routing
- Points MX to Cloudflare
- Has its own routing token

Database entities:
- domains
- mailboxes
- emails

All domains feed into **one backend**, isolated logically.

---

## 6. Cloudflare Components

### 6.1 Email Routing

- MX records handled by Cloudflare
- Catch‑all or specific addresses

### 6.2 Email Worker

Responsibilities:
- Receive inbound email
- Attach routing metadata
- Forward raw email to VPS API

Non‑responsibilities:
- Parsing
- Storing
- Spam filtering

Workers stay lightweight and dumb.

---

## 7. Outbound Email Strategy (Pluggable)

Outbound email is abstracted.

### 7.1 Outbound Mail Interface

The backend defines a common interface:

- send(from, to, subject, body, headers)

Implementations:
- Amazon SES (SMTP or API)
- Brevo SMTP
- Resend API

This allows switching providers without touching UI logic.

---

## 8. Security Model

Inbound:
- HTTPS only
- Token or HMAC verification
- Reject non‑Cloudflare requests

Storage:
- File permissions restricted
- Optional encryption at rest

Outbound:
- No open SMTP ports
- Credentials stored securely

Frontend:
- Auth‑protected dashboard
- Same origin as the API; no CORS, so browsers refuse cross‑site API calls
- CSRF protection
- Rate limits on destructive actions

---

## 9. Email Authenticity & Deliverability

Cloudflare is **invisible** to recipients.

You control:
- SPF (via outbound relay)
- DKIM (via relay)
- DMARC

Inbound routing does not affect authenticity.

---

## 10. API Surface (Initial)

### Inbound
- `POST /api/inbound/email`

### Inbox
- `GET /api/emails`
- `GET /api/emails/{id}`
- `DELETE /api/emails/{id}`
- `POST /api/emails/{id}/reply`

### Domains
- `GET /api/domains`

---

## 11. Non‑Goals (Important)

This project intentionally does **not**:
- Compete with Gmail
- Offer IMAP/POP
- Handle end‑user spam filtering
- Replace enterprise mail platforms

It is a **controlled mail ingestion system**.

---

## 12. Future Enhancements

- Spam scoring (Rspamd)
- Full‑text search (Meilisearch / OpenSearch)
- Attachment previews
- Webhooks per domain
- S3‑based mailstore
- Retention policies

---

## 13. Why This Design Works

- VPS IP never exposed in MX
- Stateless Cloudflare edge
- Simple, auditable storage
- Scales across domains
- Easy provider switching

This architecture survives abuse, scale, and human mistakes.

---

## 14. Summary

This project builds a **developer‑owned email pipeline** using Cloudflare as a shield, not a crutch. You keep control, visibility, and flexibility while avoiding the classic mail‑server disasters.

Email is still awful. This just makes it manageable.


---

# AGENTS.md

## Purpose
This file defines **who does what** in the Cloudflare-based Mail Service project. It exists to keep humans, contractors, and AI agents from stepping on each other and inventing features that were never requested.

This project is **infrastructure-first**, not UI-first.

---

## Agent Roles

### 1. Architecture Agent (Owner)
**Responsibilities**:
- Owns overall system design
- Approves changes to mail flow
- Decides security boundaries

**Must NOT**:
- Write UI polish code
- Change SMTP providers casually

---

### 2. Cloudflare Agent (Edge)
**Responsibilities**:
- Email Routing configuration
- Email Worker logic
- Forwarding reliability

**Constraints**:
- No heavy parsing
- No storage
- No business logic

---

### 3. Backend Agent (Core)
**Responsibilities**:
- Inbound email API
- File storage
- Metadata indexing
- Search & filters
- Reply orchestration

**Constraints**:
- Never expose SMTP ports
- Never trust inbound payloads blindly

---

### 4. Frontend Agent (Dashboard)
**Responsibilities**:
- Inbox UI
- Email viewer
- Search & filters
- Delete & reply actions

**Constraints**:
- Read-only by default
- Safe HTML rendering only

---

### 5. Security Agent (Paranoid by Design)
**Responsibilities**:
- Token rotation
- HMAC validation
- IP allowlists
- Abuse prevention

**Authority**:
- Can block releases

---

# Inbound Email API – Exact Design

## Endpoint

```
POST /api/inbound/email
```

---

## Transport Rules

- HTTPS only
- No query params
- No retries without idempotency

---

## Required Headers

```
X-Mail-Domain: example.com
X-Mailbox: user@example.com
X-Mail-Signature: <HMAC_SHA256>
X-Mail-Timestamp: <unix_epoch>
Content-Type: message/rfc822
```

---

## Body

- Raw RFC-822 email (binary-safe)
- No base64 encoding
- No JSON wrapping

---

## Signature Model (HMAC)

```
signature = HMAC_SHA256(
  secret_for_domain,
  timestamp + '
' + raw_email_bytes
)
```

Validation rules:
- Timestamp max skew: ±300s, checked before the body is read
- Signature mismatch → 403
- Each signature is accepted once; a replayed request within the skew window → 403
- The body is streamed through the HMAC check to a staging file and kept only if it matches; never buffered in memory

---

## Security Enforcement

### Layer 1: Network
- Accept only Cloudflare IP ranges
- Reject everything else

### Layer 2: Signature
- Domain-scoped secret
- Rotatable

### Layer 3: Payload Limits
- Max size (ex: 25MB)
- Stream to disk, never buffer fully

---

## Response

```
202 Accepted
{
  "id": "uuid",
  "status": "stored"
}
```

---

# Cloudflare Email Worker (Inbound)

## Responsibilities

- Receive email from Cloudflare routing
- Attach routing metadata
- Forward raw email to backend

---

## Worker Logic (Minimal)

```js
export default {
  async email(message, env, ctx) {
    const raw = await message.raw;
    const timestamp = Math.floor(Date.now() / 1000);

    const data = new Uint8Array(await raw.arrayBuffer());

    const sig = await crypto.subtle.sign(
      'HMAC',
      env.HMAC_KEY,
      new TextEncoder().encode(timestamp + '
')
    );

    await fetch(env.INBOUND_API, {
      method: 'POST',
      headers: {
        'Content-Type': 'message/rfc822',
        'X-Mail-Domain': message.to.split('@')[1],
        'X-Mailbox': message.to,
        'X-Mail-Timestamp': timestamp.toString(),
        'X-Mail-Signature': btoa(String.fromCharCode(...new Uint8Array(sig)))
      },
      body: data
    });
  }
}
```

Worker stays dumb. That’s intentional.

---

# Backend Flow (End-to-End)

## Step 1: Receive Stream

- Validate IP
- Validate timestamp
- Validate HMAC

## Step 2: Persist Email

- Generate UUID
- Resolve domain + mailbox
- Write `.eml` to disk via stream

## Step 3: Index Metadata

- Parse headers only
- Store metadata row

## Step 4: Acknowledge

- Respond 202
- Log audit entry

---

## Backend Pseudocode

```js
app.post('/api/inbound/email', async (req, res) => {
  verifyCloudflareIP(req);
  verifyHMAC(req);

  const id = uuid();
  const path = mailPath(id);

  await streamToFile(req, path);

  const meta = parseHeaders(path);
  await db.insert(meta);

  res.status(202).json({ id, status: 'stored' });
});
```

---

# Reply Flow (Outbound)

1. User clicks Reply in UI
2. Backend loads original email
3. Constructs reply headers
4. Sends via SMTP adapter
5. Stores sent copy

SMTP provider is abstracted.

---

# Operational Rules

- No IMAP
- No POP3
- No direct SMTP inbound
- Disk is source of truth
- DB can be rebuilt

---

# Final Note

This project is not "email hosting".

It is **email ownership without exposure**.

If something here feels strict, that’s because email punishes optimism.


---

# Go Project Structure – Mail Service

This document defines the **recommended Go project structure** for the Cloudflare‑based Mail Service. The goal is to build **boring, predictable, long‑running infrastructure software** that does not collapse under email traffic, domain growth, or future you forgetting how it works.

This is **not** a Node-style folder salad. This follows standard Go conventions and enforces architectural boundaries.

---

## Project Tree

```text
mail-service/
├── backend/
│   ├── cmd/
│   │   └── maild/
│   │       └── main.go
│   │
│   ├── internal/
│   │   ├── config/
│   │   │   └── config.go
│   │   │
│   │   ├── http/
│   │   │   ├── server.go
│   │   │   ├── middleware.go
│   │   │   └── routes.go
│   │   │
│   │   ├── inbound/
│   │   │   ├── handler.go
│   │   │   ├── validator.go
│   │   │   └── stream.go
│   │   │
│   │   ├── mailstore/
│   │   │   ├── store.go
│   │   │   ├── filesystem.go
│   │   │   └── paths.go
│   │   │
│   │   ├── parser/
│   │   │   └── headers.go
│   │   │
│   │   ├── domain/
│   │   │   ├── domain.go
│   │   │   └── repository.go
│   │   │
│   │   ├── email/
│   │   │   ├── email.go
│   │   │   └── repository.go
│   │   │
│   │   ├── outbound/
│   │   │   ├── mailer.go
│   │   │   └── smtp/
│   │   │       └── smtp.go
│   │   │
│   │   ├── security/
│   │   │   ├── hmac.go
│   │   │   ├── cloudflare.go
│   │   │   └── limits.go
│   │   │
│   │   ├── search/
│   │   │   └── search.go
│   │   │
│   │   ├── webui/          # serves the embedded dashboard
│   │   │   ├── webui.go
│   │   │   └── dist/       # filled by scripts/build.sh
│   │   │
│   │   └── db/
│   │       ├── db.go
│   │       └── migrations/
│   │           └── 001_init.sql
│   │
│   ├── pkg/
│   │   └── logger/
│   │       └── logger.go
│   │
│   ├── configs/
│   │   └── maild.example.yaml
│   │
│   ├── go.mod
│   └── go.sum
│
├── frontend/
│   ├── app/
│   ├── components/
│   ├── lib/
│   ├── package.json
│   └── next.config.ts
│
├── worker/
│   └── index.js
│
├── scripts/
│   ├── build.sh            # dashboard + maild → one binary
│   └── deploy-backend.sh
│
├── AGENTS.md
├── CLAUDE.md
└── README.md
```

---

## Directory Responsibilities

### `backend/cmd/maild/`
Binary entrypoint.

**Responsibilities**:
- Load configuration
- Initialize logger
- Connect database
- Start HTTP server
- Exit loudly on failure

**Rules**:
- No business logic
- Keep `main.go` small and explicit

---

### `backend/internal/`
Private application code. Nothing here should be imported by external projects.

This protects architectural boundaries and prevents accidental coupling.

---

### `backend/internal/config/`
Configuration loading and validation.

Handles:
- Environment variables
- Config files
- Defaults
- Validation

No runtime logic belongs here.

---

### `backend/internal/http/`
HTTP infrastructure only.

Contains:
- Router
- Middleware
- Panic recovery
- Request limits

Must **not** contain email logic.

---

### `backend/internal/inbound/`
Inbound email ingestion core.

Responsibilities:
- Accept inbound requests
- Validate Cloudflare + HMAC
- Stream email body safely
- Coordinate storage and parsing

Files:
- `handler.go` – HTTP entrypoint
- `validator.go` – security checks
- `stream.go` – safe streaming to disk

---

### `backend/internal/mailstore/`
Durable email storage.

Responsibilities:
- Build directory paths
- Write `.eml` files atomically
- Ensure directory structure

Rules:
- Disk is source of truth
- No HTTP or DB logic here

---

### `backend/internal/parser/`
Lightweight parsing.

Handles:
- Headers only
- Message-ID
- From / To / Subject / Date

Avoid full MIME parsing initially.

---

### `backend/internal/domain/`
Multi-domain isolation layer.

Responsibilities:
- Domain lookup
- Secret management
- Mailbox resolution

This enables scaling across many domains safely.

---

### `backend/internal/email/`
Email metadata and lifecycle.

Handles:
- Email entity
- Flags (read, deleted, replied)
- State transitions

Does **not** send mail.

---

### `backend/internal/outbound/`
Outbound mail abstraction.

Defines interface:

```go
type Mailer interface {
    Send(ctx context.Context, msg Message) error
}
```

Implementations:
- SMTP
- Future providers (SES, Brevo, Resend)

No provider logic leaks into handlers.

---

### `backend/internal/security/`
Paranoid by design.

Handles:
- Cloudflare IP validation
- HMAC verification
- Payload size limits
- Rate limiting helpers

This folder should never be empty.

---

### `backend/internal/search/`
Inbox search and filtering.

Initial:
- SQL queries
- Date filters
- Status filters

Future:
- Meilisearch / OpenSearch

UI remains storage-agnostic.

---

### `backend/internal/db/`
Database lifecycle management.

Contains:
- Connection setup
- Health checks
- Migrations

Queries live with their domain logic.

---

### `backend/pkg/`
Reusable utilities only.

Example:
- Logging

Rule:
> If it imports `internal/`, it does not belong in `pkg/`.

---

### `scripts/`
Operational utilities.

Examples:
- Replay `.eml` files
- Bulk import
- Maintenance tasks

These tools save you during incidents.

---

## Design Principles

- One binary (API and dashboard on one port)
- No circular dependencies
- Disk before database
- Dumb edge, strict core
- SMTP is optional, inbound is sacred
- Multi-domain from day one
- Rebuildable state

---

## Recommended Build Order

1. Define database schema
2. Implement inbound handler
3. Implement mailstore streaming
4. Add Cloudflare IP validation
5. Wire HTTP server

---

This structure is intentionally boring. That’s why it works.

