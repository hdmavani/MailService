# Troubleshooting

Find your symptom below. Most fixes take a minute once you know where to look.

**Where to look**

| What | How |
|---|---|
| maild's log | `sudo tail -n 50 /var/lib/mailservice/maild.log` (JSON, one line per event) |
| Why maild won't start | `sudo journalctl -u maild -n 30` |
| The Email Worker's log | Cloudflare → **Workers & Pages → mailservice-inbound → Logs**, or `npx wrangler tail mailservice-inbound` |
| Email Routing's activity | Cloudflare → your domain → **Email Routing → Activity log** |
| A quick check of the server, nginx and API | `scripts/diagnose-api.sh https://mail.example.com` (from a clone of the repository) |

## Mail isn't arriving

Work along the path a message takes: Cloudflare, the Worker, then maild.

**1. Did Cloudflare get it?** Open your domain's **Email Routing → Activity log**.

- *Nothing there:* the domain's MX records don't point at Cloudflare. Check **Email Routing →
  Settings** shows the domain as enabled with Cloudflare's MX records. Remove any old provider's MX
  records under **DNS → Records** (that's what Cloudflare error 2008 means).
- *Dropped, or delivered somewhere else:* a routing rule doesn't send it to the Worker. Under
  **Routing Rules**, the catch-all and every enabled address rule must say **Send to a Worker →
  mailservice-inbound**. **Connect automatically** in the domain's Setup guide fixes them all.
- *Worker error:* go to step 2.

**2. What did the Worker say?** Open the Worker's logs and send another test message.

| Worker log | Means | Fix |
|---|---|---|
| `Email forwarded successfully` | maild stored it | It's in the dashboard. Look at the inbox of the address it was sent to, or ask an admin: mail for an address no one holds is visible only to admins |
| `No signing secret for example.com` | The Worker has no `HMAC_KEY_<DOMAIN>` secret for that domain | Run **Connect automatically**, or add the secret ([Configuration](./CONFIGURATION.md#what-isnt-here)) |
| `Backend returned 403: Invalid signature` | The Worker's secret for the domain differs from maild's, or the clocks disagree | See [Invalid signature](#invalid-signature) |
| `Backend returned 403: Forbidden: Request not from Cloudflare IP` | maild didn't see the request come from Cloudflare | See [Not from Cloudflare IP](#not-from-cloudflare-ip) |
| `Backend returned 403: Domain not configured` | The domain isn't in MailService | Add it under Settings → Domains |
| `Backend returned 413` | The message is bigger than `storage.max_size_bytes`, or nginx's `client_max_body_size` | Raise both if you want larger mail |
| `Backend returned 400` | A header the Worker sends is missing, or the address isn't on the domain | Redeploy the Worker from this release (`Connect automatically`) |
| `Backend returned 500` | maild couldn't store it: disk full or not writable | Check `df -h /var/lib/mailservice` and the `ERROR` lines in maild's log |
| `Backend returned 502` / `504`, a timeout, or `fetch failed` | The Worker can't reach maild through nginx | See [The server can't be reached](#the-server-cant-be-reached) |
| `Email sent to fallback address` | maild couldn't take it, so it went to your backup address | Fix the cause above, then import it (below) |

**3. What did maild say?** Look for the message in maild's log:

```bash
sudo grep -E 'inbound email received|duplicate inbound|rejected:|failed to' /var/lib/mailservice/maild.log | tail
```

- `inbound email received`: stored. The line names the address and the email ID.
- `duplicate inbound message skipped`: this message was already stored (the Worker retried). Nothing
  is lost; look for the first copy.
- `rejected: ...` or `failed to ...`: the reason follows. The table above explains each.

### Getting back mail that went to the backup address

Messages that couldn't be delivered while maild was down are in your `FALLBACK_ADDRESS` mailbox,
each with an `X-MailService-Fallback` header saying why. Save them as `.eml` files (most webmail has
*Download message* or *Show original*), then import them under **Settings → Import mail**. Any that
reached MailService after all are skipped.

### Invalid signature

maild's log shows `rejected: HMAC verification failed` with an `error`:

- **`invalid HMAC signature`**: the Worker's secret for the domain isn't the one maild has.
  This happens after **Rotate secret**, or when the Worker's secret was set by hand with a typo.
  Run **Connect automatically** from the domain's Setup guide, which writes the current secret into
  the Worker. To do it by hand, copy the secret from Settings → Domains into the Worker's
  `HMAC_KEY_<DOMAIN>` secret.
- **`timestamp outside allowed skew`**: the server clock is more than 5 minutes off. Check with
  `timedatectl`, and turn on time sync: `sudo timedatectl set-ntp true`.
- **`signature already used`**: the same signed request came twice. A retry within seconds is
  normal and harmless; many of them from an address that isn't Cloudflare's are worth a look.

### Not from Cloudflare IP

maild checks the address that connected to nginx, so this means the request reached your server
some way other than straight from Cloudflare.

- **The Cloudflare IP list is out of date.** Compare `security.cloudflare_ips` in `maild.yaml` with
  <https://www.cloudflare.com/ips/>, add what's missing and restart maild.
- **nginx isn't on the same machine as maild,** or another proxy sits in between. List that proxy in
  `security.trusted_proxies`.
- **nginx doesn't pass the client address.** Its config needs
  `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` (the example config has it).

## The server can't be reached

From your own computer:

```bash
curl -i https://mail.example.com/health     # should print {"status":"ok"}
```

- **No answer or a connection error:** check the hostname's DNS record, that the firewall allows
  443, and that nginx is running: `sudo systemctl status nginx`, `sudo journalctl -u nginx -n 30`.
- **Certificate error:** renew it (`sudo certbot renew`) or, behind the Cloudflare proxy, check
  SSL/TLS mode is **Full (strict)** with a valid Origin Certificate.
- **502 Bad Gateway:** nginx is up but maild isn't. See below.
- **Works from your computer but the Worker can't reach it:** the Worker's `INBOUND_API` secret must
  be exactly `https://mail.example.com/api/inbound/email`. If a Cloudflare WAF or bot rule protects
  the hostname, let `/api/inbound/email` through.

## maild won't start

```bash
sudo systemctl status maild
sudo journalctl -u maild -n 30                       # problems reading the config
sudo tail -n 30 /var/lib/mailservice/maild.log       # problems after that (database, keys, dashboard)
```

maild stops with a clear reason in one of those two places. The usual ones:

| Message | Fix |
|---|---|
| `auth.jwt_secret is still the example placeholder` | Set it: `openssl rand -hex 32` ([Configuration](./CONFIGURATION.md#auth)) |
| `unsupported database type` | Set `database.type: "sqlite"`. Postgres isn't supported |
| `cloudflare.token_key must be 64 hex characters` | Use the output of `openssl rand -hex 32` |
| `failed to initialize database` | Check the `dsn` path exists and is writable by the `mailservice` user |
| `Failed to load config` | The YAML has a typo, or `CONFIG_PATH` points at a missing file |

If maild starts but all inbound mail fails with `500` and its log says `failed to decrypt domain
... (was cloudflare.token_key changed?)`, the key in the config isn't the one the database was
encrypted with, usually after the config was edited or restored. Put the original key back and
restart.

## The dashboard doesn't load or misbehaves

- **"The dashboard is not included in this build of maild":** maild was built with plain
  `go build`. Install a release, or build with `scripts/build.sh`.
- **The page loads but every action fails with 404 or 502:** nginx isn't sending `/api` to maild. Use
  the single `location /` block from
  [`nginx.conf.example`](../backend/configs/nginx.conf.example): everything goes to `127.0.0.1:9876`.
- **An old dashboard after upgrading from an older release:** an old nginx config still sends pages
  to the retired dashboard service on port 9877. See
  [DEPLOY.md](./DEPLOY.md#upgrading-from-a-release-with-a-separate-dashboard-service).
- **Signed out on every action:** the browser is blocking the session cookie, or the site is reached
  over plain HTTP on one page and HTTPS on another. Always use the `https://` address.
- **New mail only shows up every 30 seconds, not at once:** something between the browser and maild
  holds back the live connection (`/api/events`). With nginx, use the `location /` block from
  [`nginx.conf.example`](../backend/configs/nginx.conf.example) (`proxy_buffering off`). Mail still
  arrives; the dashboard just finds it on its regular check.
- **The API answers from another web address:** it won't. MailService sends no CORS headers, by
  design; only the dashboard maild serves can use the API from a browser. Scripts use
  [agent tokens](./AGENT_ACCESS.md).

## Sending fails

- **"… has no SMTP relay set up, so it can only send to addresses on this server":** add the
  domain's SMTP details under Settings → Domains → Sending.
- **Authentication failed:** wrong username or password at the provider. Many providers use a fixed
  username (`resend`, `apikey`) and an API key as the password.
- **Connection timed out:** your hosting provider blocks that port. Try `587`, then `2525` if the
  provider offers it. Port 25 is almost always blocked on servers.
- **Mail is sent but lands in the recipient's spam:** the domain isn't verified with the provider,
  or its DNS records are missing. Check DKIM, and that there's exactly one SPF record that
  includes both Cloudflare and the provider. Adding a DMARC record (`_dmarc` TXT,
  `v=DMARC1; p=none`) helps too.

## Signing in

- **Locked out after several wrong passwords:** wait 15 minutes, or ask an admin to set a new password.
- **Lost the authenticator app:** use a recovery code. Without one, an admin turns off two-step
  sign-in for your account. See [Admin guide](./ADMIN_GUIDE.md#when-someone-is-locked-out).

## Updating from the dashboard

**Settings → Updates** says why it can't install when it can't:

- *The updater isn't set up on this server*: the server was installed before dashboard updates
  existed. Run `sudo mailservice-update` once over SSH.
- *The updater hasn't picked up the request*: `mailservice-update.path` isn't running. Check
  `systemctl status mailservice-update.path`, then `sudo systemctl enable --now mailservice-update.path`.
- *Couldn't reach GitHub*: the server must be able to open `https://api.github.com` (checks) and
  `https://github.com` (downloads).
- *The update didn't go through*: the message and the updater's output are on the page, and in
  `sudo journalctl -u mailservice-update`. A failed update leaves the previous version running with
  its database; the backup it took is in `/var/backups/mailservice/`.

## Still stuck?

Search or open an issue at <https://github.com/hdmavani/MailService/issues>. Include the version
(`/opt/mailservice/current/bin/maild -version`), what you expected, and the relevant log lines with
addresses and secrets removed. Security problems go privately: see [SECURITY.md](../SECURITY.md).
