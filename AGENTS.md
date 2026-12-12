# Branch
Work on `main` by default. Never create another branch unless the user explicitly asks.

# Purpose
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

## Deploying

Any agent asked to install MailService on a server starts with **[docs/AGENT_INSTALL.md](docs/AGENT_INSTALL.md)**: the one-command installer, nginx and TLS, a check after each step, and what to hand to the operator. For upgrades, rollback and manual installs, follow **[docs/DEPLOY.md](docs/DEPLOY.md)** step by step. It is the single runbook: inputs to collect, commands, a check after each step, and what must be handed to a human (Cloudflare login, DNS, Email Routing).

- If `DEPLOYMENT.local.md` exists at the repository root, it describes this operator's own server and overrides the generic paths and ports in the runbook. It is gitignored: read it, never copy it into tracked files.
- Mail model: **receiving** is only Cloudflare Email Routing → Email Worker → maild. **Sending** to outside addresses is only through the operator's own SMTP provider, set per domain (Settings → Domains → Sending; runbook Step 10). Ask the operator for the SMTP host, port, username and password. Never invent them, sign up for a provider, run a mail server, or open port 25. Without SMTP a domain still receives, and its users can mail each other.
- Prefer installing a tagged GitHub Release (built by `.github/workflows/release.yml`) over building on the server.
- Back up `mail.db` and the config before every upgrade; migrations only go forward.
- Never commit or echo secrets, never open SMTP ports, never delete the mailstore.
- Releasing is a maintainer action: push a `vX.Y.Z` tag only when the user asks.

---

## Branch Policy

- Work directly on `main`. Do not create, switch to, or commit on another branch or a git worktree unless the user names a different branch for the task.
- When the user names a branch, use it for that task only, then go back to `main` for later work unless told otherwise.
- Before starting, run `git fetch origin` and check `git log HEAD..origin/main`; if `main` is behind, fast-forward it (`git pull --ff-only`) so work isn't built on a stale base.
- Commit and push only when the user asks.

This applies to every agent role above.
