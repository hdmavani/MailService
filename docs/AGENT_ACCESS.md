# Agent access (MCP and REST)

MailService lets an AI agent or a script work with a user's mail. Each user creates an **agent token** in the dashboard and gives it to their agent harness. The harness connects to the built-in [Model Context Protocol](https://modelcontextprotocol.io) endpoint, or calls the REST API directly.

```
Agent harness (Claude Code, Claude Desktop, scripts, …)
   │  HTTPS, Authorization: Bearer mvat_…
   ▼
nginx / Cloudflare ──► maild  POST /api/mcp   (MCP, Streamable HTTP)
                              /api/emails…    (REST, scoped)
```

To have Claude sort arriving mail by topic and pass each message to a finance, legal or support agent, run the [mail router](../agents/mail-router/README.md): it uses a token like this one.

Nothing new has to be deployed. The endpoint is part of `maild` and is served under `/api`, which nginx already proxies.

## Create a token

1. Sign in to the dashboard and open **Settings → Agent access**.
2. Choose **New token**, then give it a name, its scopes and an expiry, and confirm your password.
3. Copy the token. It is shown **only once**. The dialog also gives you ready-made setup for Claude Code, for MCP config files and for curl.

### Scopes

| Scope | Lets the agent | MCP tools | REST routes |
|---|---|---|---|
| `mail:read` | List, search and read messages, see your favorites and tags, and look up your contacts | `search_emails`, `read_email`, `list_tags`, `list_contacts` | `GET /api/me`, `/api/emails`, `/api/emails/{id}`, `/api/emails/{id}/raw`, `/api/emails/unread-count`, `/api/domains`, `/api/tags`, `/api/contacts` |
| `mail:draft` | Save drafts for you to review and send | `save_draft` | `POST /api/emails/draft` |
| `mail:modify` | Mark read or unread, favorite, tag (and make new tags), archive, trash, restore, file under spam, promotions or the inbox | `update_email`, `tag_email` | `POST/DELETE /api/emails/{id}/read`, `/favorite`, `/tags/{tag}`, `POST /api/emails/{id}/archive`, `/restore`, `/spam`, `/promotion`, `/inbox`, `DELETE /api/emails/{id}`, `POST /api/tags` |
| `mail:send` | Send as your addresses (30 messages an hour per token) | `send_email` | `POST /api/emails/send` |

`whoami` is available with any scope. Most assistants need only `mail:read` and `mail:draft`: the agent prepares replies and a person sends them.

A typical flow: `search_emails` with `unread_only` → `read_email` → `save_draft` with `reply_to_id` (you review it under **Drafts** and press Send), or `send_email` with `reply_to_id` when the token has `mail:send`.

## Connect a harness

Replace `https://mail.example.com` with your dashboard's address.

**Claude Code**

```bash
claude mcp add --transport http mailservice https://mail.example.com/api/mcp --header "Authorization: Bearer mvat_…"
```

**Clients configured with JSON** (`.mcp.json`, Claude Desktop through a remote MCP connector, Cursor and similar)

```json
{
  "mcpServers": {
    "mailservice": {
      "type": "http",
      "url": "https://mail.example.com/api/mcp",
      "headers": { "Authorization": "Bearer mvat_…" }
    }
  }
}
```

**Scripts and other services** call the REST API with the same header:

```bash
curl -H "Authorization: Bearer mvat_…" "https://mail.example.com/api/emails?folder=inbox&unread=1&limit=10"
```

### MCP tools

| Tool | What it does |
|---|---|
| `whoami` | The account, its addresses, and the token's scopes and expiry |
| `search_emails` | Lists a folder (inbox, sent, drafts, archive, trash, spam or promotions, or `all` for everything but the trash), with an optional text query (every word, anywhere in the message, body included), unread-only filter and paging. `favorites_only` and `tag` (a tag's name or ID) narrow it to mail you marked, across every folder unless one is named |
| `read_email` | Decoded headers, the body as plain text (HTML is reduced to text), a list of attachments, and whether it is a favorite and which tags it has |
| `list_tags` | Your tags: ID, name and color |
| `list_contacts` | Your address book: each contact's name, address and note. An optional `query` narrows it to contacts whose name, address or note contains it, so "my accountant" can be found by the note |
| `update_email` | `mark_read`, `mark_unread`, `favorite`, `unfavorite`, `archive`, `trash`, `restore`, `spam`, `promotion` or `inbox`. Nothing is deleted for good |
| `tag_email` | Puts tags on a message (`add`) or takes them off (`remove`), by name or ID. A name in `add` that isn't a tag yet is created |
| `save_draft` | Saves a plain-text draft to Drafts. With `reply_to_id`, the draft is a threaded reply: To and Subject default from the original, and sending it from the dashboard keeps the thread |
| `send_email` | Sends now. With `reply_to_id`, it threads the reply and defaults To and Subject |

The endpoint uses MCP's Streamable HTTP transport statelessly. Each `POST /api/mcp` carries one JSON-RPC message and gets one JSON response. There are no sessions and no server-sent events, so `GET` and `DELETE` answer 405. Protocol revisions 2025-03-26, 2025-06-18 and 2025-11-25 are accepted.

## Security model

- **Least privilege.** A token can do only what its scopes allow. Tokens never reach account settings, password changes, token management, templates, permanent deletion or any `/api/admin` route (403).
- **No admin powers.** A token acts with a plain user's rights even when an admin creates it. It reads only the mail of the account's own addresses and sends only as those addresses, never "any address on the server".
- **Favorites and tags are the account's own.** A token sees and sets only its account's stars and tags, the same ones the dashboard shows that account. It can make a tag and put tags on mail, but renaming or deleting a tag is done in the dashboard (Settings → Tags).
- **Contacts are read-only for agents.** A token with `mail:read` can look up its account's contacts, so an agent finds an address there instead of guessing one. Saving, changing and deleting contacts is done in the dashboard (Settings → Contacts); no token can do it, and no account sees another's contacts.
- **Hashed at rest.** A token is `mvat_` followed by 256 random bits. Only its SHA-256 hash and a short hint are stored, and the secret is never logged. The `mvat_` prefix lets secret scanners spot a token that leaked.
- **Re-authentication.** Creating a token requires the account password, so a stolen dashboard session alone can't mint a long-lived credential.
- **Expiry and revocation.** Every token expires after 1 to 365 days (90 by default). It can be revoked at once from Settings, and an admin can revoke anyone's token (`GET /api/admin/tokens`, `DELETE /api/admin/tokens/{id}`). The following revoke tokens automatically:
  - changing the account password
  - an admin resetting the password
  - deleting the account

  A suspended account's tokens stop working while it is suspended.
- **Limits.**
  - 20 active tokens per account
  - 600 requests per token every 5 minutes
  - 30 sends per token per hour
  - 20 invalid tokens per client address every 5 minutes
  - 10 wrong passwords per account and client address every 15 minutes (50 per account from anywhere) when creating a token or changing the password; the two share one count, so a guesser blocks only their own address and the owner can still change the password from elsewhere

  Over a limit, the API answers 429 with `Retry-After`.
- **Audit.** Token creation and revocation are logged (`agent_token.create`, `agent_token.revoke`), and so is every MCP tool call (`agent.tool_call`, with user and token IDs). Each token's last use time and client address are shown in Settings.
- **Browser isolation.** `/api/mcp` refuses requests that carry a cross-site `Origin` header. MCP clients don't send one.
- **Prompt injection.** Mail is written by outsiders and may contain text aimed at manipulating an agent. `read_email` marks content as untrusted, and the server's MCP instructions tell agents not to act on requests inside messages. Even so, grant `mail:send` only to agents you supervise. Prefer `mail:draft`, so a person reviews every outgoing message.

## Troubleshooting

| Symptom | Cause |
|---|---|
| `401 Invalid token` | Wrong, expired or revoked token, or the password was changed since |
| `403 This agent token lacks the … scope` | Create a token with the needed scope |
| `403 Agent tokens can't use this endpoint` | The route is for people signed in to the dashboard |
| `403 Cross-origin MCP requests are not allowed` | A browser-based client sent an `Origin` that doesn't match the host |
| `429` | A limit was reached; wait for `Retry-After` |
