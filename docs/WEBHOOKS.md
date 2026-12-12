# Webhooks

A webhook tells a URL of yours when mail arrives, so a script, a chat bot or
an automation can act on it without checking the inbox. Set them up under
**Settings → Webhooks** in the dashboard.

- A webhook belongs to your account. It covers every inbox you read, or one
  you pick. An administrator's webhooks also cover inboxes no one holds.
- The URL must be `https://` on a public internet host. maild never calls an
  address on its own machine or private network, and does not follow
  redirects (a `3xx` answer counts as a failure).
- Up to 10 webhooks per account.

## What is sent

One `POST` per event, with a JSON body:

```json
{
  "id": "0b6c0f8e-3a4c-4c1e-9d55-6f2f1a1f7b9e",
  "type": "email.received",
  "created_at": "2026-12-12T15:40:30Z",
  "data": {
    "email_id": "7d573bea-e8bf-47f6-b6b4-69e12bd2b649",
    "message_id": "<abc@example.org>",
    "mailbox": "you@example.com",
    "from": "Ann <ann@example.org>",
    "to": ["you@example.com"],
    "subject": "Quarterly numbers",
    "received_at": "2026-12-12T15:40:29Z",
    "size_bytes": 18234,
    "folder": "inbox",
    "code": "482913"
  }
}
```

`folder` is where the message was filed when it arrived: `inbox`, `archive`,
`promotions`, `spam` or `trash` (your rules and spam filing have already run).

`code` is a sign-in or verification code found in the message, the same one the dashboard offers to
copy. It is left out when there is none.

The body of the message is never sent. To read it, call the API with an
[agent token](AGENT_ACCESS.md) that has `mail:read`:
`GET /api/emails/{email_id}/content`.

Events:

| `type` | When |
|---|---|
| `email.received` | Mail arrived from outside (through Cloudflare) or from another address on this server. Imported mail sends no events. |
| `ping` | You pressed **Send test**. It has no `data`. |

Headers on every request:

| Header | |
|---|---|
| `X-MailService-Event` | the `type` |
| `X-MailService-Delivery` | the `id`, the same on every retry of one event |
| `X-MailService-Timestamp` | Unix seconds when this attempt was sent |
| `X-MailService-Signature` | `sha256=` and the hex HMAC-SHA256 of the timestamp, a `.`, and the raw body, keyed with the webhook's secret |

## Answering, retries

Answer with any `2xx` within 15 seconds. Anything else, or no answer, is
retried after 1 minute, 5 minutes, 30 minutes, 2 hours and 6 hours, then
given up. The dashboard shows each webhook's latest events and why any failed.

Delivery is at least once: if maild restarts at the wrong moment an event can
arrive twice. Skip an `X-MailService-Delivery` you have already handled.

## Checking the signature

The secret (`whsec_...`) is shown once, when the webhook is created. Keep it
in your receiver's configuration. Check every request before trusting it, and
reject old timestamps so a recorded request can't be replayed:

```python
import hashlib, hmac, time

def verify(secret: str, headers, body: bytes) -> bool:
    ts = headers["X-MailService-Timestamp"]
    if abs(time.time() - int(ts)) > 300:
        return False
    expected = "sha256=" + hmac.new(secret.encode(), ts.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, headers["X-MailService-Signature"])
```

```js
import crypto from "node:crypto";

function verify(secret, headers, rawBody) {
  const ts = headers["x-mailservice-timestamp"];
  if (Math.abs(Date.now() / 1000 - Number(ts)) > 300) return false;
  const expected = "sha256=" + crypto.createHmac("sha256", secret).update(`${ts}.`).update(rawBody).digest("hex");
  const given = headers["x-mailservice-signature"] ?? "";
  return given.length === expected.length && crypto.timingSafeEqual(Buffer.from(given), Buffer.from(expected));
}
```

Use the raw body exactly as received, before any JSON parsing.

The secret is stored encrypted when `cloudflare.token_key` is set in
`maild.yaml`. If you lose it, delete the webhook and create it again.
