# Configuration reference

maild reads one YAML file. The installer puts it at `/etc/mailservice/maild.yaml`; the service
finds it through the `CONFIG_PATH` environment variable (default `configs/maild.yaml`, relative to
the working directory). The annotated template is
[`backend/configs/maild.example.yaml`](../backend/configs/maild.example.yaml).

After changing the file, restart: `sudo systemctl restart maild`. maild checks the file at startup
and refuses to start with a clear message if something is wrong
(`sudo journalctl -u maild -n 20` shows it, or the end of maild's log for problems found after
the file was read).

Most settings live in the dashboard, not here: domains, accounts, addresses, sending (SMTP),
Cloudflare tokens and how long trash and spam are kept. This file holds only what the server needs
before anyone signs in.

**Keep this file private** (mode `640`, owner `root:mailservice`) and never commit it. It holds
`jwt_secret` and `cloudflare.token_key`.

## All settings

### `server`

| Key | Default | What it does |
|---|---|---|
| `host` | empty (all interfaces) | Address to listen on. Set `127.0.0.1`, as the example does: only nginx should be public |
| `port` | required | Port for the API and the dashboard. The nginx example expects `9876` |

### `storage`

| Key | Default | What it does |
|---|---|---|
| `root` | required | Folder for the `.eml` files. The installer uses `/var/lib/mailservice/mailstore` |
| `max_size_bytes` | `52428800` (50 MB) | Largest message accepted. Larger ones are refused with `413`. Keep nginx's `client_max_body_size` at least this big |

### `database`

| Key | Default | What it does |
|---|---|---|
| `type` | `sqlite` | The only supported value. maild refuses to start with anything else |
| `dsn` | required | The SQLite file, e.g. `file:/var/lib/mailservice/mail.db?mode=rwc`. maild turns on WAL mode and a busy timeout itself; don't add journal settings to the DSN |

Because of WAL mode you'll see `mail.db-wal` and `mail.db-shm` beside `mail.db` while maild runs.
They're part of the database: copy the database with maild's backups or `sqlite3 .backup`, not
`cp`.

### `security`

| Key | Default | What it does |
|---|---|---|
| `cloudflare_ips` | required | IP ranges inbound mail may come from. Copy them from <https://www.cloudflare.com/ips/>; the example file has the current list |
| `timestamp_skew_secs` | `300` | How far a signed message's timestamp may be from the server clock. Keep the server clock synced (NTP) |
| `trusted_proxies` | `127.0.0.1/32`, `::1/128` | Proxies whose `X-Forwarded-For` header is believed. Change it only if nginx runs on another machine |

### `auth`

| Key | Default | What it does |
|---|---|---|
| `jwt_secret` | required | Signs sign-in sessions. Generate with `openssl rand -hex 32`. Changing it signs everyone out |

### `cloudflare`

| Key | Default | What it does |
|---|---|---|
| `token_key` | empty | 64 hex characters (`openssl rand -hex 32`). Encrypts what maild stores: saved Cloudflare tokens, domain signing secrets, SMTP passwords, two-step sign-in keys and webhook secrets. The installer sets it |

Without `token_key`, those values sit in `mail.db` unencrypted and Cloudflare tokens can't be
saved; maild warns about it at startup. With it, **never lose or change it**: the stored values
can't be read without it. Keep a copy apart from your backups.

### `backup`

| Key | Default | What it does |
|---|---|---|
| `dir` | `backups` beside the database | Where the daily database copies go |
| `keep` | `7` | How many daily copies to keep |
| `disabled` | `false` | `true` turns daily copies off |

### `update`

| Key | Default | What it does |
|---|---|---|
| `state_dir` | `/var/lib/mailservice-update` | Where the root updater set up by `install.sh` reports what it did, and where maild finds its settings (`updater.conf`) |
| `disabled` | `false` | `true` keeps the version on show but turns off checking GitHub and installing from **Settings → Updates** |

### `web`

| Key | Default | What it does |
|---|---|---|
| `root` | empty | Serve the dashboard from this folder instead of the copy built into maild. Only for development |

### `logger`

| Key | Default | What it does |
|---|---|---|
| `level` | `INFO` | `DEBUG`, `INFO`, `WARN` or `ERROR` |

maild writes its log as JSON lines to `maild.log` in its working directory
(`/var/lib/mailservice/maild.log` with the installer). It doesn't rotate the file; see
[Admin guide: logs](./ADMIN_GUIDE.md#logs).

## Environment variables

Each of these overrides the file:

| Variable | Overrides |
|---|---|
| `CONFIG_PATH` | Where the config file is |
| `MAIL_HOST` | `server.host` |
| `MAIL_PORT` | `server.port` |
| `MAIL_STORAGE_ROOT` | `storage.root` |
| `MAIL_DB_DSN` | `database.dsn` |
| `MAIL_LOG_LEVEL` | `logger.level` |
| `MAIL_JWT_SECRET` | `auth.jwt_secret` |
| `MAIL_CLOUDFLARE_TOKEN_KEY` | `cloudflare.token_key` |
| `MAIL_WEB_ROOT` | `web.root` |

## What isn't here

- **Domains and their signing secrets:** Settings → Domains (admins).
- **SMTP for sending:** Settings → Domains → Sending, per domain.
- **Trash and spam retention:** Settings → Backups (30 days each by default; 0 keeps forever).
- **The Email Worker's settings:** they live in Cloudflare as Worker secrets:

| Worker secret | What it is |
|---|---|
| `INBOUND_API` | `https://<your host>/api/inbound/email` |
| `HMAC_KEY_<DOMAIN>` | One per domain: its signing secret. The name is the domain in capitals with `-` as `__` and `.` as `_` (`example.com` → `HMAC_KEY_EXAMPLE_COM`, `mail.my-co.com` → `HMAC_KEY_MAIL_MY__CO_COM`). Older one-domain Workers use `HMAC_KEY` |
| `FALLBACK_ADDRESS` | Optional. A verified Email Routing destination that gets mail maild can't take, instead of a bounce |

Connect automatically sets `INBOUND_API` and the `HMAC_KEY_*` secrets for you, and keeps your other
secrets (including `FALLBACK_ADDRESS`) when it updates the Worker.
