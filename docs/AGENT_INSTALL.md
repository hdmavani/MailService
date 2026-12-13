# Installing MailService with an AI agent

This page is written for an AI agent (Claude Code, Codex, Cursor, or any agent with shell access
to the server) that has been asked to deploy MailService. Follow it from top to bottom. Each step
says what to run, how to check it worked, and when to stop and ask the operator.

[DEPLOY.md](./DEPLOY.md) is the full runbook behind this page. Use it for details, manual installs,
rollback and troubleshooting. If `DEPLOYMENT.local.md` exists at the repository root, it describes
this operator's own server and overrides both pages where they differ.

## For the operator: the prompt to give your agent

Paste this into your agent, filling in the three values:

```text
Deploy MailService (https://github.com/hdmavani/MailService) on my server by following
docs/AGENT_INSTALL.md in that repository, step by step.

Server: <ssh user@ip, or "this machine">
Public hostname for the dashboard: <mail.example.com>
Mail domain(s): <example.com>

Ask me before anything that needs my accounts or changes DNS. Never ask me to paste a
Cloudflare token or SMTP password into chat: I enter those in the dashboard myself.
```

## What the finished setup looks like

```
Sender → Cloudflare MX → Email Worker ──HTTPS + HMAC──► nginx :443 ──► maild 127.0.0.1:9876
Browser ───────────────────────────────HTTPS──────────► nginx :443 ──► maild (dashboard + API)
```

- One service, `maild`, serves the dashboard and the API on `127.0.0.1:9876`. Only nginx is public.
- **Receiving** is only through Cloudflare Email Routing. The server opens **no mail ports**.
- **Sending** to outside addresses is only through the operator's own SMTP provider (Resend,
  Brevo, SES…). Mail between addresses on the server needs no provider.

## Rules

**Never:**
- open ports 25, 465 or 587, or bind maild to a public address;
- ask for, type, log or commit a Cloudflare API token, SMTP password, `jwt_secret`,
  `cloudflare.token_key` or HMAC secret. The operator enters tokens and SMTP credentials in the
  dashboard. The installer generates the server's own secrets;
- sign up for any account (Cloudflare, SMTP provider) on the operator's behalf;
- delete `/var/lib/mailservice` (`mail.db` and the `.eml` mailstore are the operator's mail);
- reinstall over an existing install. If one exists, upgrade instead (Step 2);
- change DNS or Cloudflare settings yourself. Tell the operator exactly what to change.

**Always:**
- run each step's check before going on, and stop on a failed check: report the output and ask;
- tell the operator the first admin password once, and ask them to change it after signing in.

## Step 0. Collect the inputs

Ask the operator for anything missing:

| Input | Example | Notes |
|---|---|---|
| Server access | `ssh root@203.0.113.10` | Linux with systemd, x86_64 or arm64, root or sudo |
| Public hostname | `mail.example.com` | Where the dashboard lives; DNS must point it at the server (or proxy it through Cloudflare) |
| Mail domain(s) | `example.com` | Must already be on Cloudflare (nameservers pointed at Cloudflare) |
| TLS | certbot, or a Cloudflare Origin Certificate | Ask which they prefer if the hostname is proxied by Cloudflare |

Not needed from them: Node.js, Go, Docker, a database server. The release is one static binary.

## Step 1. Check the server

```bash
uname -s -m                                   # check: Linux, and x86_64 or aarch64
command -v systemctl curl tar sha256sum openssl
systemctl is-active maild 2>/dev/null || echo "not installed"
sudo ss -ltnp | grep -E ':(80|443|9876)\b' || true
```

- Not Linux, no systemd, or another architecture: stop and tell the operator (see
  [DEPLOY.md, Build from source](./DEPLOY.md#b-build-from-source)).
- `maild` is already installed: go to Step 2's upgrade, not a fresh install.
- Something else already listens on 9876: stop and ask.
- Missing `curl` or `openssl`: install them with the system package manager
  (`apt-get install -y curl openssl` or `dnf install -y curl openssl`).

Also make sure the firewall allows inbound **80 and 443** (for nginx and TLS). Nothing else needs
to be open.

## Step 2. Install (or upgrade)

Fresh install:

```bash
curl -fsSL https://github.com/hdmavani/MailService/releases/latest/download/install.sh | sudo sh
```

The installer downloads the latest release and checks its SHA-256 checksum. It then:

- creates the `mailservice` user and its folders;
- writes `/etc/mailservice/maild.yaml` with a new `jwt_secret` and `cloudflare.token_key`;
- installs and starts the `maild` systemd service;
- creates the first admin, printing the password once.

Check:

```bash
curl -fsS http://127.0.0.1:9876/health                                   # check: {"status":"ok"}
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:9876/login   # check: 200
```

Pass the printed admin password to the operator once, in your reply, and don't repeat it later.
If the output says "An admin account already exists", the database is from an earlier install;
the operator already has their password.

Already installed? Upgrade instead. It backs up `mail.db` and the config, then switches to the new
release. If the new version fails its health check, it restores the previous version on its own:

```bash
sudo mailservice-update
```

To install a specific release, set `MAILSERVICE_VERSION=v0.3.0` before `sh` or `mailservice-update`.

## Step 3. nginx and TLS

maild listens on loopback only, so nginx must serve the public hostname. Install nginx if it isn't
there, then:

```bash
HOST=mail.example.com
sudo cp /opt/mailservice/current/configs/nginx.conf.example /etc/nginx/sites-available/mailservice
sudo sed -i "s/mail\.example\.com/$HOST/g" /etc/nginx/sites-available/mailservice
sudo ln -sfn /etc/nginx/sites-available/mailservice /etc/nginx/sites-enabled/mailservice
```

On systems without `sites-available` (RHEL family), put the file in `/etc/nginx/conf.d/mailservice.conf`.

Get a certificate for `$HOST`:
- **certbot:** run `sudo certbot --nginx -d "$HOST"`. It needs the hostname's DNS to point at this
  server, unproxied, while it runs.
- **Proxied through Cloudflare:** the operator creates a Cloudflare Origin Certificate and sets SSL
  mode to **Full (strict)**. You place the certificate and key on the server and point the
  `ssl_certificate` lines at them.

Check:

```bash
sudo nginx -t && sudo systemctl reload nginx
curl -fsS "https://$HOST/health"                                    # check: {"status":"ok"}
curl -s -o /dev/null -w '%{http_code}\n' "https://$HOST/api/me"     # check: 401
curl -s -o /dev/null -w '%{http_code}\n' "https://$HOST/login"      # check: 200
```

If `https://$HOST` doesn't answer, check the DNS record for `$HOST`, the firewall (443), and
`sudo journalctl -u nginx -n 30`.

## Step 4. Hand over to the operator

From here, the rest happens in the dashboard with the operator's own accounts. Tell them:

1. **Sign in:** open `https://$HOST`, sign in as `admin` with the password from Step 2, and change
   it under Settings.
2. **Add the mail domain:** Settings → Domains → **Add domain**.
3. **Connect it to Cloudflare:** open the domain's **Setup guide** → **Connect automatically**.
   - Choose **Create the token in Cloudflare**; the form opens pre-filled.
   - Check it has two permission policies:
     - an account policy with **Workers: Edit**;
     - a zone policy for the domain with **Zone: Read**, **Zone Settings: Edit** and **Email Routing Rules: Edit**.
   - Create the token, paste it into the dashboard, and optionally tick **Save this token** so other
     domains in the same Cloudflare account connect in one click.
   - All five steps should show a check mark.
4. **Backup address (recommended):** so mail isn't bounced while the server is down, add a
   verified Email Routing destination address in Cloudflare and set it as the Worker secret
   `FALLBACK_ADDRESS`. See [INSTALL.md, Step 6](./INSTALL.md#step-6-add-a-backup-address-recommended).
5. **Sending (optional):** Settings → Domains → **Sending**: SMTP host, port, username and password
   from their email provider. They should verify the domain with that provider first and add its
   `include:` to the existing SPF record, not add a second SPF record.
6. **Inboxes and people:** in the sidebar, **+ New inbox** under the domain creates an address, for
   a user or for no one (then admins read it). People are added under **Settings → Accounts**.

If the operator wants you to add the domain for them, use the API with the admin password; see
[DEPLOY.md, Step 7](./DEPLOY.md#7-add-the-mail-domain). Don't handle the Cloudflare token or the SMTP
password yourself.

## Step 5. Verify end to end

Ask the operator to send a message from an outside mailbox (Gmail, for example) to
`test@<mail domain>`, then:

```bash
sudo grep 'inbound email received' /var/lib/mailservice/maild.log | tail -n 3     # check: the test message
sudo find /var/lib/mailservice/mailstore -name '*.eml' -newermt '-10 minutes' | head
```

The message also appears in the dashboard inbox. If it doesn't arrive, look at
[TROUBLESHOOTING.md](./TROUBLESHOOTING.md#mail-isnt-arriving). Most often:
- the Worker's `INBOUND_API` doesn't match `https://$HOST/api/inbound/email`;
- `https://$HOST` isn't reachable from the internet;
- old MX records are still there (Cloudflare error 2008).

## Step 6. Report back

Finish with a short report to the operator:

- version installed (`/opt/mailservice/current/bin/maild -version`), the dashboard URL;
- results of the checks in Steps 2, 3 and 5;
- what is still theirs to do (Step 4 items not done yet);
- how to upgrade later: **Settings → Updates** in the dashboard (or automatic updates there), or `sudo mailservice-update`;
- where things are: config `/etc/mailservice/maild.yaml`, data `/var/lib/mailservice`,
  backups `/var/backups/mailservice`, log `/var/lib/mailservice/maild.log`
  (startup failures: `sudo journalctl -u maild`);
- what to read next: [docs/ADMIN_GUIDE.md](./ADMIN_GUIDE.md) for running it, and
  [docs/USER_GUIDE.md](./USER_GUIDE.md) for the people who use it.

Don't include any secret in the report except the first admin password, and only if you haven't
already given it.
