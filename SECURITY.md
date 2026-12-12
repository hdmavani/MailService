# Security Policy

MailService receives and stores real email, so security reports are taken seriously.

## Reporting a vulnerability

Please **do not open a public issue** for security problems.

Report privately through GitHub: **Security → Report a vulnerability** on this repository
(GitHub private vulnerability reporting). Include:

- what an attacker can do, and what they need first (network position, an account, a domain secret)
- steps or a request that reproduces it
- the commit or release you tested

You should get a first reply within a week. Please give a reasonable window for a fix before
disclosing publicly.

## Scope

Especially in scope:

- the inbound path: Cloudflare IP check (`security.HopIP`), HMAC signature and timestamp checks,
  payload limits (`POST /api/inbound/email`)
- mailbox isolation: one user reading, sending as, or claiming another user's mail or addresses
- authentication, sessions, login rate limiting, and client-address handling (`security.ClientIP`)
- rendering of untrusted email HTML in the dashboard

Out of scope: spam filtering, and issues that require an already-compromised server or admin account.

## How data is protected

- **In transit:** browsers reach maild over HTTPS through the reverse proxy (maild sends HSTS once it
  sees HTTPS); the Email Worker posts mail over HTTPS, signed per domain; SMTP relays are reached
  only over TLS (implicit on 465, STARTTLS otherwise) before credentials are sent.
- **Stored credentials:** with `cloudflare.token_key` set (the installer sets it), saved Cloudflare
  tokens, each domain's signing secret and SMTP passwords are encrypted in `mail.db` with
  AES-256-GCM, each bound to its row. Passwords are bcrypt hashes; agent tokens are stored as
  SHA-256 hashes.
- **Never sent to the browser:** SMTP passwords and saved Cloudflare tokens. A saved SMTP password
  is reused only for the same host, port and username, so changing the relay needs it again. Domain signing
  secrets are shown to admins only, for setting up the Worker.
- **Sessions:** the dashboard's session is an `HttpOnly`, `SameSite=Strict` cookie (`Secure` over
  HTTPS) that page scripts can't read. It's set only for sign-ins that carry the dashboard's
  `X-Requested-With` header, and changes made with it need that header too, so other sites can
  neither act with a session nor plant one. A session lasts until you sign out (it renews while
  the dashboard is used); signing out ends it on the server, and changing your password ends
  every session. Agents use bearer tokens.
- **Pages:** maild sends a Content-Security-Policy (the dashboard may only talk to its own origin),
  `X-Frame-Options: DENY`, `nosniff` and `Referrer-Policy: no-referrer`. Mail HTML is sanitized and
  shown in a sandboxed frame without scripts; remote images load only when the reader allows it.
- **Not encrypted by maild:** message files (`.eml`) and their metadata. Use full-disk encryption
  on the server (LUKS, or your provider's encrypted volumes) and encrypt backups.

## Operating it safely

- Let maild generate each domain's signing secret (Settings → Domains) and **Connect automatically**
  copy it into the Worker. Never commit a secret or paste it into chat.
- Keep `maild.yaml` out of version control. It holds `jwt_secret` and `cloudflare.token_key`; back
  it up separately from `mail.db`, since together they unlock the stored credentials.
- Expose `maild` only behind an HTTPS reverse proxy on the same machine. If the proxy runs
  elsewhere, list it in `security.trusted_proxies`.
- The full checklist is in the [Admin guide](./docs/ADMIN_GUIDE.md#security-checklist).
