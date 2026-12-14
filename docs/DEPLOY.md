# Deploying MailService

A runbook that a person or an AI agent can follow from top to bottom to install, upgrade or roll
back MailService on a Linux server. Every command is meant to be run as written, after setting
the variables in [Inputs](#inputs).

> **Setting up by hand for the first time?** The friendlier walk-through is
> [INSTALL.md](./INSTALL.md). This runbook has the same steps with every command spelled out.
>
> **Agents installing a new server:** the short path is [AGENT_INSTALL.md](./AGENT_INSTALL.md)
> (one-command installer, nginx and TLS, hand-over). Use this runbook for everything else.
>
> **Agents:** if `DEPLOYMENT.local.md` exists at the repository root, it describes this
> operator's own server (host, paths, ports, deploy script). Follow it instead of this
> generic layout wherever the two differ, and never copy its contents into tracked files.

## How it fits together

```
Sender → Cloudflare MX → Email Worker (one for all domains) ─HTTPS + HMAC─┐
                                                                       ▼
Browser ──HTTPS──► nginx ──► maild 127.0.0.1:9876 ─► SQLite + .eml files
                              ├─ /api/*, /health → API
                              └─ everything else → dashboard (embedded in the binary)
```

maild is one binary and one service: it serves the dashboard and the API on the same port, so
the dashboard calls `/api` on its own origin and there is no API or frontend URL to configure.

The server opens **no mail ports**. Mail model:

- **Receiving** goes only through Cloudflare Email Routing and the Worker (Steps 8–9).
- **Sending** to outside addresses goes only through the operator's own **SMTP provider**, whose
  credentials are set per domain (Step 10). MailService never delivers to the internet directly.
- **Mail between addresses on this server** is stored straight into the recipient's inbox and
  needs no SMTP provider.

## Rules for agents

**Do:**
- Prefer a tagged [GitHub Release](#a-install-from-a-release) over building on the server.
- Back up before an upgrade ([Upgrade](#upgrade)), and confirm each step with its check.
- Generate secrets on the server (`openssl rand -hex 32`) and keep them in files mode `600`.

**Don't:**
- Commit, print to logs, or paste into chat any secret (`jwt_secret`, HMAC secrets, SMTP passwords).
  Hand the first admin password to the operator privately, once.
- Open ports 25/465/587, or bind maild to a public interface. Only nginx listens publicly.
- Change `security.trusted_proxies` unless nginx runs on a different host than maild.
- Delete `mail.db` or the mailstore. The `.eml` files are the source of truth.
- Overwrite an existing install without asking. Check first with `systemctl status maild`.

**Hand these to a human:** `wrangler login` or a Cloudflare API token, DNS changes, enabling
Email Routing, the **SMTP credentials** for sending (ask the operator; never invent, reuse or
sign up for an account yourself), and any step that needs the operator's own credentials.

## Inputs

Collect these first. The rest of the runbook uses them as shell variables.

```bash
REPO=hdmavani/MailService        # GitHub repository releases come from
VERSION=v1.0.0                   # a tag from the Releases page
ARCH=amd64                       # amd64 or arm64 (uname -m: x86_64 → amd64, aarch64 → arm64)
HOST=mail.example.com            # public hostname for the dashboard and API
MAIL_DOMAIN=example.com          # domain that receives mail (repeat Steps 7–10 per domain)
```

For sending (Step 10), the operator also supplies their SMTP provider's **host, port, username and
password**. Ask for them when you reach that step. Without them the domain is receive-only, plus
mail between users on this server.

The server needs Linux with systemd, `sudo`, `nginx`, `curl`, `tar`, `openssl` and `sqlite3`.
Node.js is not needed at runtime: the dashboard is built into `maild`. Go and Node.js 20.9+ (npm)
are only needed when [building from source](#b-build-from-source).

## Layout

| Path | What |
|---|---|
| `/opt/mailservice/releases/<version>/` | unpacked release (`bin/maild` with the dashboard inside, `bin/create-admin`) |
| `/opt/mailservice/current` | symlink to the active version |
| `/etc/mailservice/maild.yaml` | configuration, mode `600`, owned by `mailservice` |
| `/var/lib/mailservice/mail.db` | SQLite metadata (rebuildable from the `.eml` files) |
| `/var/lib/mailservice/mailstore/` | raw `.eml` files, the source of truth |
| `/var/lib/mailservice/maild.log` | maild's log, JSON lines (startup failures go to `journalctl -u maild`) |
| `/var/lib/mailservice/backups/` | daily database copies made by maild (`mail-YYYYMMDD-HHMMSS.db`, newest 7) |
| `/var/backups/mailservice/` | backups taken before upgrades |

## Quick install (one command)

`install.sh`, attached to every release, does Steps 1–4 and 6 below in one go: user and
directories, the release (checksum verified), a config with a new `jwt_secret`, the systemd
service, and the first admin, whose password it prints once. It never touches nginx, TLS, DNS or
Cloudflare.

```bash
curl -fsSL https://github.com/$REPO/releases/latest/download/install.sh | sudo sh
# a specific version:
curl -fsSL https://github.com/$REPO/releases/latest/download/install.sh | sudo MAILSERVICE_VERSION=$VERSION sh
```

Check: it ends with `MailService <version> is running` and `curl -fsS http://127.0.0.1:9876/health`
prints `{"status":"ok"}`. Hand the printed admin password to the operator privately. Then continue
at [Step 5](#5-nginx-and-tls) and [Step 7](#7-add-the-mail-domain). An existing
`/etc/mailservice/maild.yaml` is kept as it is.

It also installs `/usr/local/sbin/mailservice-update` for upgrades, and the
`mailservice-update.path` unit that lets admins install releases from **Settings → Updates**
(see [Upgrade](#upgrade)).

## Fresh install

### 1. System user and directories

```bash
sudo useradd --system --home /var/lib/mailservice --shell /usr/sbin/nologin mailservice || true
sudo install -d -o mailservice -g mailservice -m 750 /var/lib/mailservice /var/lib/mailservice/mailstore
sudo install -d -o root -g mailservice -m 750 /etc/mailservice
sudo install -d -m 755 /opt/mailservice/releases
sudo install -d -m 700 /var/backups/mailservice
```

### 2. Get the software

#### A. Install from a release

Each release has `mailservice-<version>-linux-<arch>.tar.gz` (maild with the dashboard built in,
create-admin, example configs, the Worker), `SHA256SUMS` and, from v1.3.0, `SHA256SUMS.sig`: a
signature over `SHA256SUMS` made with the maintainer's release key, which is never on GitHub.
The public key is `RELEASE_KEYS` near the top of `scripts/install.sh`.

```bash
cd "$(mktemp -d)"
base="https://github.com/$REPO/releases/download/$VERSION"
curl -fLO "$base/mailservice-$VERSION-linux-$ARCH.tar.gz"
curl -fLO "$base/SHA256SUMS"
curl -fLO "$base/SHA256SUMS.sig"
# The release key, from install.sh (one line per key)
curl -fsSL "$base/install.sh" | sed -n "s/^RELEASE_KEYS='\(.*\)'$/mailservice-release namespaces=\"mailservice-release\" \1/p" >allowed_signers
ssh-keygen -Y verify -f allowed_signers -I mailservice-release -n mailservice-release \
  -s SHA256SUMS.sig <SHA256SUMS                    # must print Good "mailservice-release" signature
sha256sum --check --ignore-missing SHA256SUMS     # must print OK

sudo tar -xzf "mailservice-$VERSION-linux-$ARCH.tar.gz" -C /opt/mailservice/releases
sudo mv "/opt/mailservice/releases/mailservice-$VERSION-linux-$ARCH" "/opt/mailservice/releases/$VERSION"

sudo ln -sfn "/opt/mailservice/releases/$VERSION" /opt/mailservice/current
/opt/mailservice/current/bin/maild -version        # check: prints $VERSION
```

#### B. Build from source

Use this only when no release fits (for example an unreleased commit). It needs Go (the version
in `backend/go.mod`) and Node.js 20.9+ with npm. `scripts/build.sh` builds the dashboard, embeds
it and builds `maild` and `create-admin`.

```bash
git clone "https://github.com/$REPO.git" /tmp/mailservice-src && cd /tmp/mailservice-src
VERSION=$(git describe --tags --always)
out="/opt/mailservice/releases/$VERSION"
VERSION="$VERSION" scripts/build.sh                  # → backend/bin/maild, backend/bin/create-admin
sudo install -d "$out/bin" "$out/configs" "$out/worker"
sudo cp backend/bin/maild backend/bin/create-admin "$out/bin/"
sudo cp backend/configs/*.example* "$out/configs/"; sudo cp worker/index.js worker/wrangler.toml "$out/worker/"
sudo ln -sfn "$out" /opt/mailservice/current
```

### 3. Configure maild

```bash
sudo cp /opt/mailservice/current/configs/maild.example.yaml /etc/mailservice/maild.yaml
secret=$(openssl rand -hex 32)
sudo sed -i \
  -e "s|CHANGE_ME_RUN_openssl_rand_hex_32|$secret|" \
  -e 's|root: "./mailstore"|root: "/var/lib/mailservice/mailstore"|' \
  -e 's|dsn: "file:./mail.db?mode=rwc"|dsn: "file:/var/lib/mailservice/mail.db?mode=rwc"|' \
  /etc/mailservice/maild.yaml
unset secret
sudo chown root:mailservice /etc/mailservice/maild.yaml && sudo chmod 640 /etc/mailservice/maild.yaml
sudo grep -nE 'CHANGE_ME|\./' /etc/mailservice/maild.yaml   # check: prints nothing
```

maild refuses to start while `jwt_secret` is still the placeholder. Keep `host: "127.0.0.1"` and
`port: 9876`. The nginx config expects them.

### 4. Service

```bash
sudo tee /etc/systemd/system/maild.service >/dev/null <<'EOF'
[Unit]
Description=MailService daemon (maild)
After=network-online.target
Wants=network-online.target

[Service]
User=mailservice
Group=mailservice
WorkingDirectory=/var/lib/mailservice
Environment=CONFIG_PATH=/etc/mailservice/maild.yaml
ExecStart=/opt/mailservice/current/bin/maild
Restart=on-failure
RestartSec=5s
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/mailservice
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now maild
curl -fsS http://127.0.0.1:9876/health                     # check: {"status":"ok"}
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:9876/login   # check: 200 (the dashboard)
```

If maild doesn't start, read `sudo journalctl -u maild -n 50`. It fails loudly with the reason.

### 5. nginx and TLS

```bash
sudo cp /opt/mailservice/current/configs/nginx.conf.example /etc/nginx/sites-available/mailservice
sudo sed -i "s/mail\.example\.com/$HOST/g" /etc/nginx/sites-available/mailservice
sudo ln -sfn /etc/nginx/sites-available/mailservice /etc/nginx/sites-enabled/mailservice
```

Then get a certificate for `$HOST`: either `sudo certbot --nginx -d "$HOST"`, or, when the
hostname is proxied by Cloudflare, a Cloudflare Origin Certificate with SSL mode **Full
(strict)**. Point the `ssl_certificate` lines at it.

```bash
sudo nginx -t && sudo systemctl reload nginx
curl -fsS "https://$HOST/health"                                  # check: {"status":"ok"} (may be routed by your proxy)
curl -s -o /dev/null -w '%{http_code}\n' "https://$HOST/api/me"   # check: 401 (API reachable, needs login)
curl -s -o /dev/null -w '%{http_code}\n' "https://$HOST/login"    # check: 200 (dashboard)
```

### 6. First admin

```bash
ADMIN_PASSWORD=$(openssl rand -base64 18)
sudo -u mailservice CONFIG_PATH=/etc/mailservice/maild.yaml \
  /opt/mailservice/current/bin/create-admin -config /etc/mailservice/maild.yaml -username admin -password "$ADMIN_PASSWORD"
```

Give `admin` / `$ADMIN_PASSWORD` to the operator privately, then `unset ADMIN_PASSWORD`.
They should change it after signing in at `https://$HOST`, and turn on two-step sign-in
(Settings → Account) so the password alone isn't enough. maild logs a warning at startup for
as long as no active admin exists.

An admin who loses both their phone and their recovery codes gets back in with the password
only after this, run on the server (another admin can do the same from Settings → Accounts):

```bash
sudo -u mailservice /opt/mailservice/current/bin/create-admin -config /etc/mailservice/maild.yaml \
  -username admin -reset-two-factor
```

### 7. Add the mail domain

In the dashboard: **Settings → Domains → Add**. Or with the API:

```bash
read -rsp 'admin password: ' PW; echo
TOKEN=$(curl -fsS "https://$HOST/api/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"admin\",\"password\":\"$PW\"}" | sed -E 's/.*"token":"([^"]+)".*/\1/'); unset PW
curl -fsS "https://$HOST/api/domains" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d "{\"name\":\"$MAIL_DOMAIN\"}"
```

The response has the domain's `hmac_secret`. The Worker signs with it in Step 8. Don't save it
anywhere else. An admin can read it again under Settings → Domains.

### 8. Email Worker (one for all domains)

One Worker, `mailservice-inbound`, serves every mail domain in a Cloudflare account. Each domain's
signing secret is its own secret in it, `HMAC_KEY_` plus the domain in capitals with `-` as `__`
and `.` as `_` (`example.com` → `HMAC_KEY_EXAMPLE_COM`, `mail.my-co.com` → `HMAC_KEY_MAIL_MY__CO_COM`);
`INBOUND_API` is shared. For a second domain, skip the deploy and add its secret and catch-all.
This needs Cloudflare access: an operator runs `npx wrangler login`, or provides
`CLOUDFLARE_API_TOKEN` (with the Workers: Edit permission, formerly Workers Scripts) in the environment.

**Or let the dashboard do Steps 8 and 9.** Once maild is reachable at `https://$HOST`, the
operator opens Settings → Domains → Setup guide there, follows **Create the token in Cloudflare**
(it opens Cloudflare's token form with the name and permissions filled in), pastes the token under
**Connect automatically**, and maild deploys `mailservice-inbound` with the domain's secret (keeping
the other domains' secrets),
enables Email Routing, sets the catch-all to the Worker and points every enabled address rule at it
too (Cloudflare checks those before the catch-all; disabled rules are left alone). The token needs two permission
policies: an account policy with **Workers: Edit**, and a zone policy limited to the mail domains
with **Zone: Read**, **Zone Settings: Edit** and **Email Routing Rules: Edit**. Account permissions
with similar names (Email Routing Addresses, Email Routing Account Rules) don't cover the zone ones.
By default maild uses it for that one request. If `cloudflare.token_key` is set (the quick install
sets it), the operator can tick **Save this token** and later domains in the same Cloudflare account
connect in one click; saved tokens are encrypted with that key, never shown again, and listed (and
deleted) under Settings → Domains → Saved Cloudflare tokens. Tokens are never logged. The operator
creates and pastes the token; an agent never asks for it. Each step reports its
result, and the run is safe to repeat (for example after rotating the domain's secret). Then
skip to Step 10.

```bash
SECRET_NAME="HMAC_KEY_$(printf '%s' "$MAIL_DOMAIN" | tr '[:lower:]' '[:upper:]' | sed -e 's/-/__/g' -e 's/\./_/g')"
cp -r /opt/mailservice/current/worker /tmp/mailservice-worker && cd /tmp/mailservice-worker
# One catch-all entry per domain the Worker serves; deploy sets them (Step 9)
printf 'addresses = ["*@%s"]\n' "$MAIL_DOMAIN" >> wrangler.toml
npx wrangler deploy                     # needs Wrangler 4.113+ and Email Routing on (Step 9, first part)
npx wrangler secret put "$SECRET_NAME"  # paste the domain's hmac_secret from Step 7
printf '%s' "https://$HOST/api/inbound/email" | npx wrangler secret put INBOUND_API   # first domain only
```

**Backup address (recommended).** If maild is down or refuses a message, the Worker fails it and
Cloudflare bounces it to the sender after a few retries. Give the Worker a `FALLBACK_ADDRESS` and
it forwards such a message there instead, unchanged, with an `X-MailService-Fallback` header naming
the error. The address must be a verified destination address in Email Routing (Email Routing →
Destination addresses). Add it as a secret, not a plain variable: Connect automatically keeps the
Worker's secrets when it uploads the script again, but drops other variables.

```bash
printf '%s' "backup@example.org" | npx wrangler secret put FALLBACK_ADDRESS
```

To bring the messages into MailService later, save them from that mailbox as `.eml` files and
import them under Settings → Import mail. A message that also reached maild is skipped there as a
duplicate.

Older versions deployed one Worker per domain (`mailservice-inbound-<domain>`, secret `HMAC_KEY`).
Those keep working; running Connect automatically moves a domain to the shared Worker and says when
its old Worker can be deleted.

### 9. Route the domain's mail to the Worker

Done by the operator in the Cloudflare dashboard, before the `wrangler deploy` in Step 8:

1. **Compute → Email Service → Email Routing** (<https://dash.cloudflare.com/?to=/:account/email-service/routing>)
   → **Onboard Domain** → pick `$MAIL_DOMAIN` → **Done**. Cloudflare adds and locks the MX, SPF and
   DKIM (`cf2024-1._domainkey`) records. Error 2008 ("Non-Cloudflare MX records exist") means the
   old provider's MX records must be deleted under **DNS → Records** first; onboard again right
   after. If the domain already has an SPF record, add `include:_spf.mx.cloudflare.net` to it.
2. The catch-all: the `addresses` line in Step 8 sets it on deploy. To do it by hand instead, open
   the domain in Email Routing → **Routing Rules** → turn on **Catch-all rule** → action **Send to a
   Worker** → the Worker from Step 8 → **Save**.

Check: the domain's **Routing Rules** show the catch-all as Active, sending to
`mailservice-inbound`.

### 10. Sending: the operator's SMTP credentials

Cloudflare Email Routing only receives. To send to outside addresses, each domain needs SMTP
credentials from the operator's email provider (Resend, Brevo, Amazon SES, Mailgun, Postmark,
or any SMTP relay):

| Field | Notes |
|---|---|
| Host | the provider's relay, e.g. `smtp.resend.com`. Must be a public host |
| Port | `587` (STARTTLS) or `465` (TLS). `2525` if the server's host blocks 587. Port 25 is usually blocked on VPSes |
| Username, password | from the provider. Often an API key is the password |

Before saving them, the operator **verifies `$MAIL_DOMAIN` with the provider** and adds the DNS
records it asks for (DKIM, and SPF or a return-path record). A domain has only one SPF TXT record:
add the provider's `include:` to the one Email Routing created
(`v=spf1 include:_spf.mx.cloudflare.net include:<provider> ~all`), don't add a second record.

Set the credentials in the dashboard: **Settings → Domains → Sending → SMTP relay** (the domain's
setup guide links there). Or with the API, using the `TOKEN` from Step 7:

```bash
DOMAIN_ID=$(curl -fsS "https://$HOST/api/domains" -H "Authorization: Bearer $TOKEN" \
  | python3 -c "import json,sys; print(next(d['id'] for d in json.load(sys.stdin) if d['name']=='$MAIL_DOMAIN'))")
read -rp 'SMTP host: ' SMTP_HOST; read -rp 'SMTP port: ' SMTP_PORT
read -rp 'SMTP username: ' SMTP_USER; read -rsp 'SMTP password: ' SMTP_PASS; echo
python3 - "$SMTP_HOST" "$SMTP_PORT" "$SMTP_USER" "$SMTP_PASS" <<'PY' > /tmp/smtp.json
import json, sys
h, p, u, pw = sys.argv[1:]
print(json.dumps({"outbound_provider": "smtp",
                  "outbound_config": {"smtp_host": h, "smtp_port": int(p), "smtp_user": u, "smtp_pass": pw}}))
PY
curl -fsS -X PUT "https://$HOST/api/domains/$DOMAIN_ID" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' --data @/tmp/smtp.json -o /dev/null -w '%{http_code}\n'   # check: 200
rm -f /tmp/smtp.json; unset SMTP_PASS
```

Host and port are checked when mail is sent, not when saved, so **verify by sending**: compose a
message in the dashboard from an address on `$MAIL_DOMAIN` to an outside mailbox the operator can
read. If it fails, the dashboard shows the provider's error. Look at the Domains list too: the
domain shows **Sends via SMTP relay** instead of **Internal mail only**.

### 11. Verify end to end

1. Send a message from an outside mailbox to any address at `$MAIL_DOMAIN`.
2. `sudo grep 'inbound email received' /var/lib/mailservice/maild.log | tail -n 3` shows the
   message, and a new `.eml` file appears under `/var/lib/mailservice/mailstore/$MAIL_DOMAIN/`.
3. The admin sees it in the dashboard. Assign addresses to users under **Settings → Accounts** so they can read them.
4. If nothing arrives, run `npx wrangler tail mailservice-inbound` and follow
   [TROUBLESHOOTING.md, Mail isn't arriving](./TROUBLESHOOTING.md#mail-isnt-arriving).
5. Reply to it from the dashboard: the reply reaches the outside mailbox through the SMTP provider (Step 10).

## Upgrade

Releases are forward-only: maild applies new database migrations at startup. **Always back up first.**

On a server set up with the quick install (or with the layout above), one command does all of
this section:

```bash
sudo mailservice-update                                  # latest release
sudo MAILSERVICE_VERSION=$VERSION mailservice-update     # a specific version
```

It stops maild, copies `mail.db` (with its `-wal`/`-shm` files) and `maild.yaml` to
`/var/backups/mailservice/<stamp>/`, switches `current` to the new release and starts it. If the
new version doesn't answer `/health` within 30 seconds, it puts the previous release and database
back and exits with an error. Running it while already on that version does nothing.

Admins can do the same from the dashboard (**Settings → Updates**, with an optional
**Install new releases automatically**). maild only writes the chosen version into
`/var/lib/mailservice/update-request`; `mailservice-update.path` starts
`mailservice-update.service`, which runs `mailservice-update --from-dashboard` as root. It installs
only a release newer than the current one from the repository `install.sh` was given, checks the
signature of the release's `SHA256SUMS` with the release key it already has (`RELEASE_KEYS`, put
there by the installer that installed it; never a key that comes with the download), verifies the
installer and the build against it, and writes the outcome and output to
`/var/lib/mailservice-update/` (`status`, `last.log`). Check it with:

```bash
systemctl status mailservice-update.path                  # check: active (waiting)
sudo journalctl -u mailservice-update -n 50               # the last dashboard update
cat /var/lib/mailservice-update/status                    # what the dashboard shows
```

A server installed with v1.1.0 or older gets these units on its next `sudo mailservice-update`.
Releases from v1.3.0 are signed. The updater of v1.2.0 and older checks only `SHA256SUMS`, so the
step to v1.3.0 is the last one that isn't signature-checked; it installs the updater that refuses
unsigned releases from then on. `install.sh` and the updater need `ssh-keygen` (OpenSSH 8.1 or
later, in `openssh-client`) to check signatures.
Set `update.disabled: true` in `maild.yaml` to keep updates to SSH only.

To upgrade by hand instead:

```bash
stamp=$(date +%Y%m%d-%H%M%S); dest=/var/backups/mailservice/$stamp
sudo install -d -m 700 "$dest"
sudo sqlite3 /var/lib/mailservice/mail.db ".backup '$dest/mail.db'"
sudo cp /etc/mailservice/maild.yaml "$dest/"
readlink /opt/mailservice/current | sudo tee "$dest/previous-backend" >/dev/null
```

Then repeat [Step 2](#2-get-the-software) for the new `VERSION` (it swaps the `current` symlink) and restart:

```bash
sudo systemctl restart maild
/opt/mailservice/current/bin/maild -version               # check: new version
curl -fsS http://127.0.0.1:9876/health                    # check: {"status":"ok"}
sudo tail -n 30 /var/lib/mailservice/maild.log         # check: no "ERROR" lines after "mail service daemon starting"
```

The mailstore isn't copied: `.eml` files are only ever added, and the database can be rebuilt
from them. Back it up separately (for example nightly `rsync`) as part of normal operations.

### Upgrading from a release with a separate dashboard service

Older releases ran the dashboard as its own Node.js service (`mailservice-web` on port 9877, from a
`mailservice-web-<version>.tar.gz` archive), with nginx splitting traffic between the two ports.
maild now serves the dashboard itself. Once the new maild runs and
`curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:9876/login` prints `200`:

```bash
# Send everything to maild: replace the site config with the new example
sudo cp /etc/nginx/sites-available/mailservice "$dest/nginx-mailservice.conf"   # keep the old one
sudo cp /opt/mailservice/current/configs/nginx.conf.example /etc/nginx/sites-available/mailservice
sudo sed -i "s/mail\.example\.com/$HOST/g" /etc/nginx/sites-available/mailservice
```

Put back the `ssl_certificate` lines from the saved copy if they differ, then:

```bash
sudo nginx -t && sudo systemctl reload nginx
curl -s -o /dev/null -w '%{http_code}\n' "https://$HOST/login"     # check: 200
sudo systemctl disable --now mailservice-web
sudo mv /etc/systemd/system/mailservice-web.service "$dest/" && sudo systemctl daemon-reload
```

`/opt/mailservice/web/` is no longer used. Keep it until you no longer need to roll back past this
upgrade, then remove it. A dashboard `.env.production` with `NEXT_PUBLIC_API_URL` is no longer read.

## Rollback

```bash
dest=/var/backups/mailservice/<stamp>                       # the backup taken before the upgrade
sudo systemctl stop maild
sudo ln -sfn "$(cat "$dest/previous-backend")" /opt/mailservice/current
# Only if the new version ran migrations, i.e. the release notes mention a schema change:
sudo rm -f /var/lib/mailservice/mail.db-wal /var/lib/mailservice/mail.db-shm
sudo install -o mailservice -g mailservice -m 640 "$dest/mail.db" /var/lib/mailservice/mail.db
sudo systemctl start maild
```

Rolling back past the upgrade that merged the dashboard into maild also needs the old
`mailservice-web` service and nginx config back (both saved in `$dest`, see above).

Restoring the database loses metadata for mail received since the backup. The `.eml` files are
still on disk. Ask the operator before restoring.

## Backups and restore

maild copies the database once a day into `/var/lib/mailservice/backups/` (`backup.dir`,
`backup.keep` and `backup.disabled` in the config change that) and deletes mail that has been in
the trash or under Spam longer than the days set under Settings → Backups (30 by default, 0 keeps
it). The same page downloads one copy, or a full backup: a `.tar.gz` holding `mail.db` and
`mailstore/`. Neither holds `maild.yaml`, whose `cloudflare.token_key` decrypts the saved
Cloudflare tokens, relay passwords, domain secrets and two-step sign-in keys: keep a copy of it
apart from the backups. Copying the backups off the server (rsync, object storage) is the
operator's choice.

To restore on this or a new server (installed as above, same `maild.yaml`):

```bash
sudo systemctl stop maild
sudo rm -f /var/lib/mailservice/mail.db-wal /var/lib/mailservice/mail.db-shm
# From a daily copy:
sudo install -o mailservice -g mailservice -m 640 /var/lib/mailservice/backups/<mail-…>.db /var/lib/mailservice/mail.db
# Or from a full backup (it holds mail.db and mailstore/):
sudo tar -xzf mailservice-backup-<stamp>.tar.gz -C /var/lib/mailservice
sudo chown -R mailservice:mailservice /var/lib/mailservice
sudo systemctl start maild
curl -fsS http://127.0.0.1:9876/health
```

The version you restore with must be the same as, or newer than, the one that made the backup:
migrations only go forward. Ask the operator before restoring over a running server.

## Publishing a release (maintainers)

Releases are signed on the maintainer's computer, the only place the release key
(`~/.ssh/mailservice-release`, an OpenSSH ed25519 key) is kept. From there, one command does it all:

```bash
scripts/release.sh v1.2.3     # v1.3.0-rc.1 style tags become pre-releases
```

It tags `origin/main` and pushes the tag. `.github/workflows/release.yml` then runs the CI checks,
builds the dashboard once as static files, embeds it in static `maild` binaries for linux/amd64
and linux/arm64 (with `create-admin`), and attaches the archives and `SHA256SUMS` to a **draft**
GitHub Release with generated notes, together with `scripts/install.sh` as `install.sh`. A draft
is invisible to servers and to `releases/latest`. The script waits for it, checks that its
`install.sh` is byte for byte `scripts/install.sh` at the tag and that `SHA256SUMS` covers every
file, signs `SHA256SUMS` (`ssh-keygen -Y sign`, namespace `mailservice-release`), uploads
`SHA256SUMS.sig` and publishes the release, so `releases/latest/download/install.sh` is always the
newest installer. It needs `gh` signed in to GitHub. Run it again to finish a release it didn't.

Servers install only releases whose signature checks out with `RELEASE_KEYS` in their
`install.sh`, so someone with access to the GitHub account can't push an update to them: a
release they publish or change has no valid signature. They could still change the code on
`main`, so look over what is going into a release before signing it.

Changing the key: add the new public key as a second line of `RELEASE_KEYS`, release and sign with
the old key, then remove the old line in a later release. If the key is lost, servers can't take
updates from the dashboard any more; sign releases with a new key and update each server once by
hand with the newest `install.sh` (`curl ... | sudo sh`), which brings the new key.

When the repository has the Android signing secrets (`ANDROID_KEYSTORE_BASE64`,
`ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`; see `mobile/README.md`), the release also
builds the signed Android app, embeds it in `maild` and attaches it as
`MailService-<version>.apk`. Users then download it from the dashboard (Settings → Mobile app,
or *Get the Android app* on the sign-in page). Without the secrets the release has no APK and
the dashboard says so.
