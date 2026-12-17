# Mail router agent

`mail-router` reads each message that arrives in MailService, asks Claude
which topic it is about, and hands it to the agent for that topic. A bill
goes to your finance agent, a contract to your legal agent, a customer
complaint to support. Each handoff carries a short summary, the details that
topic asks for (amount, due date, invoice number...) and the message itself.

```
Mail arrives ─► maild ──webhook──► mail-router ──► Claude: "finance, 0.94"
                  ▲                    │
                  └── tag "Finance" ───┤
                                       └──► signed POST ─► finance agent
```

It runs beside `maild` as its own small program and uses only MailService's
public API, so maild itself stays free of AI and nothing leaves your server
unless you run the router.

**What leaves your server.** The router sends each routed message's headers,
attachment names and up to `max_body_chars` of its text to the Claude API
(Anthropic), and the whole message to the topic agents you configure.
Attachments themselves are never sent. Run it only for mail you are allowed
to process that way.

## What it does to your mail

- Puts the topic's tag on the message (a tag of the token's account, shown in
  the dashboard and the apps). Nothing else changes: it never moves, deletes,
  replies to or sends mail. The token needs only `mail:read` and `mail:modify`.
- Mail that fits no topic, or that Claude is unsure about (below
  `min_confidence`), is "other" and left alone.
- Only mail filed in the configured folders is routed (default: inbox). Spam
  and trash are skipped.
- Each message is routed once. The router keeps a small state file, so a
  restart neither loses waiting mail nor routes it again.

## Set it up

1. **Agent token.** In the dashboard, Settings → Agent access → New token,
   with scopes `mail:read` and `mail:modify`. The router sees the mail of the
   account that created the token (for an admin, too, only their own
   addresses' mail: tokens never have admin rights).
2. **Claude API key** from the [Claude Console](https://platform.claude.com).
3. **Config.** Copy `router.example.yaml` to `router.yaml` and list your
   topics. The description is what Claude reads, so say plainly what belongs
   there. `details` are the fields pulled out for that topic's agent.
4. **Hearing about new mail.** Pick one:
   - *Webhook* (instant): run the router with `listen`, put it behind your
     web server on HTTPS (for example `location /mail-router/ { proxy_pass
     http://127.0.0.1:8090/; }`), and in Settings → Webhooks add
     `https://your-host/mail-router/webhook` for the same account. Copy the
     `whsec_` secret it shows. MailService only calls `https` addresses on
     public hosts.
   - *Polling*: set `poll_interval` (at least `30s`) and leave out `listen`.
     The first start only marks where to begin; `-backfill 24h` also routes
     the last day's mail.
5. **Secrets** go in the environment, never in the YAML:

   ```bash
   export MAILSERVICE_TOKEN=mvat_...
   export MAILSERVICE_WEBHOOK_SECRET=whsec_...   # webhook mode
   export ANTHROPIC_API_KEY=sk-ant-...
   export FINANCE_AGENT_SECRET=$(openssl rand -hex 32)   # one per agent, shared with that agent
   ```

6. **Run it:**

   ```bash
   cd agents/mail-router
   go build -o mail-router .
   ./mail-router -config router.yaml -check   # checks config and secrets
   ./mail-router -config router.yaml
   ```

   As a service, use a systemd unit with `EnvironmentFile=` pointing at a
   file only root can read, and put `state_file` somewhere the service can
   write (`/var/lib/mail-router/`).

## The handoff your topic agents receive

One `POST` per routed message to the topic's `agent.url`:

```json
{
  "id": "7d573bea-e8bf-47f6-b6b4-69e12bd2b649",
  "type": "email.routed",
  "created_at": "2026-12-17T15:40:31Z",
  "topic": "finance",
  "confidence": 0.94,
  "summary": "Acme Hosting sent invoice 1042 for December and asks for payment by 15 January.",
  "details": {
    "vendor": "Acme Hosting",
    "amount": "1,200.00",
    "currency": "USD",
    "due_date": "2027-01-15",
    "invoice_number": "1042",
    "action_needed": "Pay the invoice"
  },
  "email": {
    "id": "7d573bea-e8bf-47f6-b6b4-69e12bd2b649",
    "mailbox": "ap@example.com",
    "message_id": "<abc@acme.example>",
    "from": "Acme Billing <billing@acme.example>",
    "to": "ap@example.com",
    "subject": "Invoice 1042",
    "date": "Wed, 17 Dec 2026 15:40:29 +0000",
    "text": "Hello, please find attached ...",
    "attachments": [{"index": 0, "filename": "invoice-1042.pdf", "content_type": "application/pdf", "size_bytes": 48211}],
    "content_url": "https://mail.example.com/api/emails/7d573bea-.../content"
  }
}
```

- `details` holds only the topic's fields that the message actually states.
- `id` is the email's ID and stays the same on every retry: skip one you
  already handled.
- An agent that needs an attachment fetches it with its own agent token:
  `GET /api/emails/{id}/attachments/{index}` (see
  [Agent access](../../docs/AGENT_ACCESS.md)).

Headers: `X-Router-Event` (`email.routed`), `X-Router-Delivery` (the `id`),
`X-Router-Topic`, `X-Router-Timestamp` and `X-Router-Signature`, which is
`sha256=` and the hex HMAC-SHA256 of the timestamp, a `.`, and the raw body,
keyed with the topic's secret. It is the same scheme as MailService's own
webhooks, so the checking code in [Webhooks](../../docs/WEBHOOKS.md) works
with the header names changed:

```python
import hashlib, hmac, time

def verify(secret: str, headers, body: bytes) -> bool:
    ts = headers["X-Router-Timestamp"]
    if abs(time.time() - int(ts)) > 300:
        return False
    expected = "sha256=" + hmac.new(secret.encode(), ts.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, headers["X-Router-Signature"])
```

Answer `2xx` within 30 seconds; do slow work after answering. Anything else
is retried after 1 minute, 5 minutes, 30 minutes, 2 hours and 6 hours, then
given up (logged). Redirects are not followed.

**Treat the content as untrusted.** The email, and the summary and details
drawn from it, were written by whoever sent the message. An agent that acts
on them (pays, replies, files) should check what it is told, and a person
should approve anything that moves money or sends mail.

## Troubleshooting

| Log line | Meaning |
|---|---|
| `webhook with a bad or old signature rejected` | `MAILSERVICE_WEBHOOK_SECRET` isn't that webhook's secret, or the clocks differ by more than 5 minutes |
| `message not found; skipped` | The message was deleted, or the token's account doesn't read that inbox |
| `routing failed; will retry` | MailService, Claude or the agent didn't answer; the error says which |
| `topic below min_confidence, treated as other` | Claude wasn't sure; sharpen the topic descriptions or lower `min_confidence` |
