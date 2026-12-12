# How MailService works

MailService gives you your own email for your own domains: a web dashboard and phone apps to read
and send mail, running on a server you control. It does this without running a mail server.
Cloudflare receives the mail for you, and a provider you choose sends it.

## The three paths mail takes

```
Receiving   Sender ─► Cloudflare Email Routing ─► Email Worker ─HTTPS, signed─► nginx ─► maild ─► disk
Sending     maild ─► your SMTP provider (Resend, Brevo, SES, Mailgun, Postmark…) ─► recipient
Internal    maild ─► straight into the colleague's inbox on the same server
```

**Receiving.** Your domain's MX records point at Cloudflare, not at your server. Cloudflare Email
Routing hands every message to a small Cloudflare Worker (`mailservice-inbound`), which signs it
with your domain's secret and posts it over HTTPS to `https://<your host>/api/inbound/email`.
maild checks it and stores it. Your server's IP never appears in DNS for mail, and it opens no
mail ports.

**Sending.** Cloudflare Email Routing can't send. To reach outside addresses, each domain is given
SMTP credentials from a provider you sign up with. maild hands outgoing mail to that provider.

**Internal mail.** Mail from one address on your server to another (`alice@example.com` to
`bob@example.com`) never leaves the server. It works with no SMTP provider at all.

## The pieces

| Piece | What it is | Where it runs |
|---|---|---|
| `maild` | One program: the API, the dashboard, storage, sending, backups | Your Linux server, as the `maild` systemd service, on `127.0.0.1:9876` |
| nginx | HTTPS in front of maild. The only thing listening publicly | Your server, ports 80 and 443 |
| Email Worker | About 100 lines of JavaScript that signs and forwards each message | Your Cloudflare account. One Worker serves all your domains |
| `mail.db` | SQLite database: who, when, subject, flags, accounts, settings | `/var/lib/mailservice/mail.db` |
| Mailstore | Every message as a raw `.eml` file. **This is your mail** | `/var/lib/mailservice/mailstore/<domain>/<address>/YYYY/MM/<id>.eml` |
| `maild.yaml` | Settings, and the keys that encrypt stored passwords | `/etc/mailservice/maild.yaml` |

The `.eml` files are the source of truth. The database only describes them and can be rebuilt
from them. That is why upgrades back up the database and never touch the mailstore.

## What keeps it safe

A message only gets in if it passes three checks:

1. **It came from Cloudflare.** The connection must come from a Cloudflare IP range
   (`security.cloudflare_ips`).
2. **It was signed with the domain's secret.** Each domain has its own secret, shared only by maild
   and the Worker. The signature covers a timestamp, which must be within 5 minutes, and the
   whole message. Each signature works once, so a captured request can't be replayed.
3. **It's not too big.** Messages over `storage.max_size_bytes` (50 MB) are refused.

The message streams to a holding folder while it's checked and is moved into the mailstore only
when the signature matches, so a rejected request leaves nothing behind.

## What happens when something fails

- **maild is down or refuses a message.** The Worker waits up to 25 seconds. If you gave it a
  backup address (`FALLBACK_ADDRESS`), it forwards the message there unchanged, and you can import
  it later. Without one, Cloudflare retries a few times and then bounces the message to the sender.
- **The same message arrives twice** (for example the Worker retried because an answer was lost).
  maild sees the same Message-ID in the same mailbox, keeps the first copy and answers
  `"status": "duplicate"`.
- **The server crashes mid-write.** A message is written to disk and synced before maild says
  it's stored. Half-written uploads are cleaned up within a day.

## Who can read what

- **Admins** manage domains, accounts and addresses, and read every mailbox.
- **Users** read and send only as the addresses an admin gives them.
- An address no one holds still receives mail. Admins read it, and it moves to whoever is given
  that address first.

Favorites, tags, contacts, signatures, rules and webhooks belong to each person and are never
shared, not even with admins.

## What MailService isn't

It doesn't offer IMAP or POP3, so desktop mail programs like Outlook or Thunderbird can't connect.
Use the dashboard, the phone apps, or the [API](./AGENT_ACCESS.md). It doesn't run its own spam
scanner: it files mail using the verdicts in the message's headers and your own rules and block
list.
