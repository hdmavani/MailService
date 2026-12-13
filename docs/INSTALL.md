# Install guide

This guide takes you from an empty server to a working mailbox. Plan on about an hour, most of it
waiting for DNS and certificates. If you'd rather have an AI agent do the server part, give it
[AGENT_INSTALL.md](./AGENT_INSTALL.md) and come back here at [Step 4](#step-4-sign-in).

New to MailService? Read [How MailService works](./HOW_IT_WORKS.md) first. It's short.

## What you need

- **A Linux server** with systemd (Ubuntu, Debian, Rocky, Alma and the like), x86_64 or arm64, and
  root or sudo. 1 GB of RAM is plenty. Disk is what grows: give it room for your mail.
- **A domain on Cloudflare.** The free plan works. Its nameservers must point at Cloudflare.
- **A hostname for the dashboard**, such as `mail.example.com`, with a DNS record pointing at the
  server.
- **For sending to outside addresses** (optional, can be added later): an account with an email
  sending provider such as Resend, Brevo, Amazon SES, Mailgun or Postmark.

You don't need Docker, Node.js, Go or a database server. MailService is one program.

Open ports **80 and 443** in the server's firewall. Nothing else needs to be open. In particular,
never open the mail ports 25, 465 or 587.

## Step 1. Install MailService

Run this on the server:

```bash
curl -fsSL https://github.com/hdmavani/MailService/releases/latest/download/install.sh | sudo sh
```

The installer downloads the latest release, checks its checksum, and then:

- creates a `mailservice` system user and its folders;
- writes the configuration to `/etc/mailservice/maild.yaml`, with new random keys;
- installs and starts the `maild` service;
- creates the first admin account and **prints its password once**. Copy it now.

Check that it's running:

```bash
curl http://127.0.0.1:9876/health        # prints {"status":"ok"}
```

> Want a specific version? Put `MAILSERVICE_VERSION=v1.2.3` before `sh`:
> `... | sudo MAILSERVICE_VERSION=v1.2.3 sh`

## Step 2. Put nginx in front

maild only listens on the server itself. nginx makes it reachable over HTTPS. Install nginx with
your package manager if it isn't there, then (replace the hostname):

```bash
HOST=mail.example.com
sudo cp /opt/mailservice/current/configs/nginx.conf.example /etc/nginx/sites-available/mailservice
sudo sed -i "s/mail\.example\.com/$HOST/g" /etc/nginx/sites-available/mailservice
sudo ln -sfn /etc/nginx/sites-available/mailservice /etc/nginx/sites-enabled/mailservice
```

On Rocky, Alma and other RHEL-family systems, copy the file to `/etc/nginx/conf.d/mailservice.conf`
instead.

## Step 3. Get a certificate

Pick one:

- **Let's Encrypt** (the hostname's DNS record points straight at the server, not proxied):
  `sudo certbot --nginx -d "$HOST"`
- **Cloudflare proxy** (orange cloud on the hostname's DNS record): in Cloudflare, create an
  **Origin Certificate** (SSL/TLS → Origin Server), save the certificate and key on the server,
  point the two `ssl_certificate` lines in the nginx file at them, and set SSL/TLS mode to
  **Full (strict)**.

Then reload nginx and check from anywhere:

```bash
sudo nginx -t && sudo systemctl reload nginx
curl https://$HOST/health                 # prints {"status":"ok"}
```

## Step 4. Sign in

Open `https://mail.example.com` and sign in as **admin** with the password from Step 1. Then, under
**Settings → Account**:

1. Change the password.
2. Turn on **two-step sign-in** and save the recovery codes somewhere safe.

## Step 5. Add your domain and connect Cloudflare

This is the step that makes mail arrive. MailService does the Cloudflare work for you with an API
token that you create.

1. Go to **Settings → Domains → Add domain**.
2. Choose **Add a domain from Cloudflare**. The page offers a link that opens Cloudflare's
   **Create Token** form already filled in. Check it has two permission policies:
   - **Account:** Workers: Edit
   - **Zone** (limited to your mail domains): Zone: Read, Zone Settings: Edit, Email Routing Rules: Edit
3. Create the token in Cloudflare, copy it, and paste it into MailService. Tick **Save this token**
   if you'll add more domains from the same Cloudflare account later. It's stored encrypted and
   never shown again.
4. Pick your domain from the list. MailService shows how its mail is set up today and what it will
   change. Choose **Add and connect**.

MailService then deploys the Email Worker with the domain's secret, turns on Email Routing (which adds
the MX and SPF records), and sends the catch-all and every address rule to the Worker. Each step
shows a check mark.

**If Cloudflare refuses with error 2008** ("Non-Cloudflare MX records exist"): delete the old mail
provider's MX records under **DNS → Records** in Cloudflare, then run **Connect automatically** again
from the domain's **Setup guide**.

Prefer to do it by hand, or can't create a token? Choose **Add a domain by hand** and follow the
domain's **Setup guide**, or [DEPLOY.md Steps 7 to 9](./DEPLOY.md#7-add-the-mail-domain).

## Step 6. Add a backup address (recommended)

If your server is ever down, Cloudflare bounces incoming mail back to the sender after a few
retries. A backup address catches it instead.

1. In Cloudflare, go to **Email Routing → Destination addresses**, add an address you own at
   another provider (a Gmail address, for example), and confirm the email Cloudflare sends it.
2. Go to **Workers & Pages → mailservice-inbound → Settings → Variables and Secrets**, add a
   variable named `FALLBACK_ADDRESS` with that address, and choose type **Secret**. It must be a
   secret: a plain variable is removed the next time MailService updates the Worker.

Mail that lands there carries an `X-MailService-Fallback` header that says what went wrong. Save
those messages as `.eml` files and import them under **Settings → Import mail** once the server is
back; messages that also reached MailService are skipped.

## Step 7. Send a test message

From any outside mailbox, send a message to any address at your domain, such as
`test@example.com`. Within a few seconds it shows in your dashboard inbox. Admins see mail for
every address, even ones no one has been given yet.

Nothing after a minute? See [Troubleshooting: mail isn't arriving](./TROUBLESHOOTING.md#mail-isnt-arriving).

## Step 8. Set up sending (optional)

Without this, people on your server can mail each other, but mail to outside addresses is refused
with a clear error.

1. **At your sending provider:** add and verify your domain. The provider gives you DNS records
   (DKIM, and SPF or a return-path). Add them in Cloudflare DNS.
   - Keep **one** SPF record. Email Routing already created
     `v=spf1 include:_spf.mx.cloudflare.net ~all`. Add the provider's `include:` to it, for example
     `v=spf1 include:_spf.mx.cloudflare.net include:amazonses.com ~all`. Don't add a second one.
2. **In MailService:** **Settings → Domains → Sending → SMTP relay**, and enter the provider's SMTP
   details:

   | Field | Usually |
   |---|---|
   | Host | e.g. `smtp.resend.com`, `smtp-relay.brevo.com`, `email-smtp.<region>.amazonaws.com` |
   | Port | `587`. Use `465` if the provider asks, or `2525` if your host blocks 587 |
   | Username and password | From the provider. Often the password is an API key |

3. **Test it:** write to an outside mailbox you can read. If sending fails, the dashboard shows the
   provider's error message.

## Step 9. Add people

Go to **Settings → Accounts** to create accounts, and give each one the addresses it reads and
sends from (`alice@example.com`, `sales@example.com`). You can also create an address from the
sidebar (**New inbox** under the domain), for someone or for no one.

See the [Admin guide](./ADMIN_GUIDE.md#accounts-and-addresses) for how addresses and ownership work.

## You're done

- Everyday use: [User guide](./USER_GUIDE.md)
- Phones: the Android app downloads from **Settings → Mobile app**. See [Mobile apps](../mobile/README.md)
- Upgrades: **Settings → Updates** in the dashboard, or `sudo mailservice-update`. See [Admin guide: upgrades](./ADMIN_GUIDE.md#upgrading)
- Backups: maild copies the database daily. Read [Admin guide: backups](./ADMIN_GUIDE.md#backups)
  and keep a copy of `/etc/mailservice/maild.yaml` somewhere safe

## Where things are

| What | Where |
|---|---|
| Configuration | `/etc/mailservice/maild.yaml` |
| Mail (`.eml` files) | `/var/lib/mailservice/mailstore/` |
| Database | `/var/lib/mailservice/mail.db` |
| Log | `/var/lib/mailservice/maild.log` (startup failures: `sudo journalctl -u maild`) |
| Daily database copies | `/var/lib/mailservice/backups/` |
| Backups from upgrades | `/var/backups/mailservice/` |
| Program | `/opt/mailservice/current/bin/` |
