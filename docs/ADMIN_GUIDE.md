# Admin guide

For the people who run a MailService server: domains, accounts, sending, backups, upgrades and
keeping an eye on it. Admin screens are under **Settings** in the dashboard, in the section below
your own settings. To set up a new server, start with the [Install guide](./INSTALL.md).

## Domains

**Settings → Domains** lists every domain the server receives mail for, and how each one sends.

### Adding a domain

- **From Cloudflare** (easiest): pick a saved Cloudflare token or paste a new one, pick the domain,
  check what MailService will change, and choose **Add and connect**. See
  [Install guide, Step 5](./INSTALL.md#step-5-add-your-domain-and-connect-cloudflare) for the token's
  permissions.
- **By hand**: choose **Add a domain by hand**, then follow its **Setup guide**. It shows the DNS
  records, the Worker code, the secrets to set and the routing rule, or offers
  **Connect automatically** at any point.

Every domain has its own **signing secret**. The Email Worker uses it to sign each message, and
maild refuses messages with a wrong signature. One Worker, `mailservice-inbound`, serves all the
domains in a Cloudflare account and holds one secret per domain.

### Rotating a domain's secret

**Settings → Domains → Rotate secret** creates a new secret. The old one stops working at once, so
mail for that domain fails until the Worker has the new one. Run **Connect automatically** from the
domain's Setup guide right after, or update the domain's `HMAC_KEY_<DOMAIN>` secret in the Worker
yourself. If a backup address is set, mail that arrives in between goes there instead of bouncing.

### Saved Cloudflare tokens

With **Save this token** ticked, a token is stored encrypted (it needs `cloudflare.token_key`, which
the installer sets) so the next domain in that Cloudflare account connects in one click. It's never
shown again. Saved tokens are listed under **Settings → Domains → Saved Cloudflare tokens**. A saved
token is a standing key to your Cloudflare account: limit it to your mail domains, give it an
expiry, and delete it when you're done adding domains.

### Sending

Each domain sends through its own SMTP provider: **Settings → Domains → Sending → SMTP relay**.
Until a domain has one, it shows **Internal mail only**: its addresses can mail anyone on this
server, and mail to outside addresses is refused before anything is stored.

The provider's details and DNS records are covered in
[Install guide, Step 8](./INSTALL.md#step-8-set-up-sending-optional). A few more things to know:

- The SMTP password is never shown again after saving. Leaving the field empty keeps the saved one.
  Changing the host, port or username needs the password again.
- Connections to the provider always use TLS (implicit TLS on 465, STARTTLS on other ports).
- Settings are checked when mail is sent, not when saved. Test by sending to an outside mailbox.

## Accounts and addresses

**Settings → Accounts** is where people are added.

- **Roles.** An **admin** manages domains, accounts and addresses, reads every mailbox and can send
  as any address on a configured domain. A **user** reads and sends only as the addresses given to
  them.
- **Addresses.** Give an account one or more addresses (`alice@example.com`, `sales@example.com`).
  Several people can each have addresses on the same domain. In the sidebar, **New inbox** under a
  domain creates an address for someone or for no one.
- **Addresses no one holds** still receive mail. Admins read it and can send as it. When the address
  is given to someone, the mail it received in the meantime moves to them.
- **Taking an address away** leaves the mail it already received with its previous holder. Mail
  never moves from one person to another.
- **Suspend** blocks sign-in at once, including the phone apps and agent tokens. **Reactivate**
  undoes it.
- **Delete account** removes the account with its contacts, tags, rules, signatures and webhooks.
  Its mail stays on disk and only admins can read it; a later holder of the same address doesn't get
  it.

### When someone is locked out

- **Forgotten password:** an admin sets a new one under Settings → Accounts. Changing a password
  signs the account out everywhere and revokes its agent tokens.
- **Lost the phone with the authenticator app, and the recovery codes:** an admin chooses
  **Turn off two-step sign-in** for that account. If the only admin is locked out, run on the
  server:

  ```bash
  sudo -u mailservice /opt/mailservice/current/bin/create-admin \
    -config /etc/mailservice/maild.yaml -username admin -reset-two-factor
  ```

- **No admin account at all** (or all suspended): create one on the server. maild logs a warning at
  every start while there is none.

  ```bash
  sudo -u mailservice /opt/mailservice/current/bin/create-admin \
    -config /etc/mailservice/maild.yaml -username newadmin -password "$(openssl rand -base64 18)"
  ```

## Statistics

**Settings → Statistics** shows how many accounts, domains, addresses and messages the server has,
mail received and sent on each of the last 30 days (UTC), each domain's mail and size, and disk use:
the mail files, the database, and the space left on the disk that holds the mailstore. Above 90% the
bar turns orange. It shows numbers only, never anyone's senders or subjects.

## Server block list

**Settings → Server block list** files mail under Spam for everyone on the server when its sender,
subject or text contains something you enter (at least 3 characters, ignoring case). It applies to
mail that arrives after you add it, before anyone's rules, which can't move it back out. Nothing is
bounced or deleted: people can still find the mail under Spam. Each person also has their own
**Blocked senders** list.

## Branding

**Settings → Branding** sets:

- **The service's name**, shown in the sidebar, the tab title, notifications and on the sign-in page.
  Empty uses the built-in name (or `NEXT_PUBLIC_APP_NAME` when the dashboard was built with one).
- **An announcement** above everyone's mail, as information or a warning, for example before
  maintenance. Each person can close it; a changed announcement shows again.
- **A sign-in picture** behind the sign-in form: PNG, JPEG or WebP, up to 2 MB.

The phone apps don't show these yet.

## Importing old mail

**Settings → Import mail** brings in mail from Resend, or from `.eml` files you drop on the page,
into any inbox or a whole domain. Messages already there are skipped, so it's safe to run again. For
large imports there's a command-line tool. See [Importing mail](./IMPORT_MAIL.md).

## Backups

What you need to be able to restore:

| What | Where | How it's backed up |
|---|---|---|
| Your mail | `/var/lib/mailservice/mailstore/` | **By you** (or the full backup download below) |
| The database | `/var/lib/mailservice/mail.db` | Copied by maild every day |
| The config | `/etc/mailservice/maild.yaml` | **By you, once, kept apart** |

- **Daily database copies.** maild copies the database once a day into
  `/var/lib/mailservice/backups/` and keeps the newest 7. Change that with the `backup` settings
  ([Configuration](./CONFIGURATION.md#backup)).
- **Full backup.** **Settings → Backups** downloads a `.tar.gz` of the database and the whole
  mailstore, or any of the daily copies.
- **Off the server.** Copy the mailstore and the backups folder somewhere else on a schedule, for
  example with `rsync` or `restic`. A backup on the same disk doesn't survive the disk.
- **The config.** Neither backup includes `maild.yaml`. Its `cloudflare.token_key` decrypts the
  saved passwords and secrets in the database. Keep a copy of the file somewhere safe and separate:
  someone with both could read those secrets, and without it a restored database can't use them.

Restoring is in [DEPLOY.md, Backups and restore](./DEPLOY.md#backups-and-restore).

### Trash and spam

Mail that has been in the trash, or under Spam, for longer than the days set under
**Settings → Backups** is deleted for good (30 days for each by default; 0 keeps it forever). The
check runs every hour. Scheduled mail is never deleted this way.

## Upgrading

Everyone signed in sees the installed version at the bottom of the Settings list. Admins update
from **Settings → Updates**: it shows the latest release on GitHub with its notes, and
**Update to vX.Y.Z** installs it. The server backs up the database and config, installs the new
version and restarts; the page reconnects by itself, and if the new version doesn't start the old
one is put back and the page shows why, with the updater's output.

**Install new releases automatically** has the server look for a release every 6 hours and install
it once it has been out for a day. A release that fails to install isn't tried again on its own.

maild itself never installs anything: it runs as an unprivileged user. It writes the version an
admin picked into `/var/lib/mailservice/update-request`, and `mailservice-update.path` (a systemd
unit `install.sh` sets up) runs `mailservice-update --from-dashboard` as root. That only accepts a
release number newer than the installed one and checks that the release is signed with the
MailService release key, which is kept off GitHub: a release that isn't signed, or was changed
after signing, is refused, so a stolen GitHub account can't push an update to your server. It
then checks the release's installer against the signed `SHA256SUMS`, and the installer checks the
build the same way before anything is replaced. The result goes to `/var/lib/mailservice-update/`
for the page to show. Releases from v1.3.0 are signed; servers on v1.2.0 or older start checking
signatures once they are on v1.3.0.

Servers installed before dashboard updates existed (v1.1.0 and older) need one update over SSH
first; after that the Updates page can install new releases:

```bash
sudo mailservice-update                                  # to the latest release
sudo MAILSERVICE_VERSION=v1.2.3 mailservice-update       # to a specific one
```

Over SSH it does the same thing. It stops maild, saves the database and config in `/var/backups/mailservice/<date>/`, switches to the
new version and starts it. If the new version doesn't answer within 30 seconds, it puts the old
version and database back. Upgrades only go forward: new versions change the database at startup,
and an older version can't read it afterwards. Release notes are on the
[Releases page](https://github.com/hdmavani/MailService/releases).

Manual upgrades and rolling back by hand are in [DEPLOY.md](./DEPLOY.md#upgrade).

## Logs

maild writes one JSON line per event to `/var/lib/mailservice/maild.log`. Messages that stop maild
before it can open that file (a bad config, for example) go to `sudo journalctl -u maild`.

```bash
sudo tail -f /var/lib/mailservice/maild.log                                  # follow it
sudo grep '"inbound email received"' /var/lib/mailservice/maild.log | tail   # mail that arrived
sudo grep -E '"level":"(WARN|ERROR)"' /var/lib/mailservice/maild.log | tail  # problems
```

maild doesn't rotate the file. Add `/etc/logrotate.d/maild`:

```
/var/lib/mailservice/maild.log {
    weekly
    rotate 8
    compress
    missingok
    notifempty
    copytruncate
}
```

## Monitoring

Worth watching, with whatever you already use:

- `https://<your host>/health` answers `{"status":"ok"}`.
- Disk space under `/var/lib/mailservice`. Mail only grows until trash and spam are purged.
- `"security violation"` lines in the log. A few are normal internet noise; many with
  `hmac_failure` usually mean a domain's secret and the Worker's are out of step.
- Mail in your backup address. Anything there means maild couldn't take it.

## Security checklist

- [ ] maild listens on `127.0.0.1` only; the firewall allows 22, 80 and 443 and nothing else.
- [ ] HTTPS is on, with a certificate that renews (certbot does this) or a Cloudflare Origin
      Certificate.
- [ ] `cloudflare.token_key` is set, and `maild.yaml` is mode `640` and backed up apart from the data.
- [ ] Every admin uses two-step sign-in.
- [ ] Saved Cloudflare tokens are limited to your domains and have an expiry, or are deleted.
- [ ] The server's clock is synced (`timedatectl` shows `System clock synchronized: yes`).
- [ ] Backups leave the server, and you've tried a restore once.
- [ ] The disk is encrypted (your provider's encrypted volumes, or LUKS). maild doesn't encrypt the
      `.eml` files themselves.

Reporting a vulnerability: see [SECURITY.md](../SECURITY.md).
