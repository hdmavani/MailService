# MailService

Your own email, on your own server, for your own domains. A web dashboard and phone apps to read
and send mail, without running a mail server: Cloudflare receives your mail, a sending provider of
your choice delivers it, and every message is kept as a plain `.eml` file on a server you control.

[![CI](https://github.com/hdmavani/MailService/actions/workflows/ci.yml/badge.svg)](https://github.com/hdmavani/MailService/actions/workflows/ci.yml)

```
Receiving   Sender ─► Cloudflare Email Routing ─► Email Worker ─HTTPS, signed─► your server
Sending     your server ─► your SMTP provider (Resend, Brevo, SES…) ─► recipient
Internal    colleague to colleague: straight into their inbox, no provider needed
```

No mail ports are opened on your server, and its address never appears in your mail DNS records.

The software calls itself *MailService* in the dashboard, on the server and in Cloudflare.

## Install

On a Linux server with systemd:

```bash
curl -fsSL https://github.com/hdmavani/MailService/releases/latest/download/install.sh | sudo sh
```

This installs the `maild` service and prints your first admin password. Then put nginx and HTTPS in
front, add your domain in the dashboard and let it set up Cloudflare for you. The
**[Install guide](./docs/INSTALL.md)** walks through all of it.

Using an AI agent such as Claude Code? Give it **[docs/AGENT_INSTALL.md](./docs/AGENT_INSTALL.md)**.

Upgrade later from the dashboard (**Settings → Updates**, or turn on automatic updates) or with
`sudo mailservice-update`. Either way it backs up first, and goes back to the previous version on
its own if the new one doesn't start.

## What you need

- A Linux server (x86_64 or arm64) with ports 80 and 443 open
- A domain on Cloudflare (the free plan works)
- For mail to outside addresses: SMTP details from a sending provider. Without one, people on your
  server can still mail each other

## Features

- **Mail for many domains and many people.** Admins give each person their own addresses; admins
  read every mailbox
- **A fast web dashboard:** conversations, full-text search, attachment previews, undo send,
  scheduled send, drafts, templates and signatures
- **Organizing:** favorites, tags, rules, blocked senders, and automatic Spam and Promotions folders
- **Privacy when reading:** remote images stay hidden until you allow them, and every link shows
  where it really goes, without tracking
- **Contacts** that fill in as you type
- **Android and iOS apps** that sign in to your server
- **Two-step sign-in** with an authenticator app and recovery codes
- **Agent access:** a built-in MCP endpoint and scoped tokens let AI agents read, draft or send mail
- **Webhooks** that tell your own service when mail arrives
- **Backups:** a daily database copy, a one-click full download, and automatic clean-up of old trash
  and spam
- **Import** from Resend or `.eml` files
- **A backup address** that catches mail while your server is down, instead of bouncing it

## Documentation

**[All guides →](./docs/README.md)**

| | |
|---|---|
| [How MailService works](./docs/HOW_IT_WORKS.md) | The big picture in five minutes |
| [Install guide](./docs/INSTALL.md) | From an empty server to a working mailbox |
| [User guide](./docs/USER_GUIDE.md) | Reading, writing and organizing mail |
| [Admin guide](./docs/ADMIN_GUIDE.md) | Domains, accounts, sending, backups, upgrades |
| [Configuration](./docs/CONFIGURATION.md) | Every setting in `maild.yaml` |
| [Troubleshooting](./docs/TROUBLESHOOTING.md) | Mail not arriving, sending failing, the dashboard not loading |
| [Deploy runbook](./docs/DEPLOY.md) | Every command for manual installs, upgrades, rollback and restore |
| [Development guide](./docs/DEVELOPMENT.md) | Building, testing and releasing |

## Built with

Go and SQLite for the server (one static binary, no CGO), Next.js and Tailwind CSS for the
dashboard, a JavaScript Cloudflare Worker, Kotlin with Jetpack Compose for Android, and Swift with
SwiftUI for iOS.

## Contributing and security

Start with the [Development guide](./docs/DEVELOPMENT.md). Report vulnerabilities privately as
described in [SECURITY.md](./SECURITY.md).

## License

MIT. See [LICENSE](./LICENSE).
