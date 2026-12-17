# MailService documentation

Pick the guide that matches what you want to do. Each one stands on its own.

## Setting it up

| Guide | Read it when |
|---|---|
| [How MailService works](./HOW_IT_WORKS.md) | You want the big picture first: what runs where, and why no mail ports are open |
| [Install guide](./INSTALL.md) | You're setting up a new server. Start here |
| [Install with an AI agent](./AGENT_INSTALL.md) | You want Claude Code, Codex or another agent to do the server part for you |
| [Deploy runbook](./DEPLOY.md) | You need every command spelled out: manual install, upgrades, rollback, restore |
| [Configuration reference](./CONFIGURATION.md) | You want to know what a setting in `maild.yaml` does |

## Running it

| Guide | Read it when |
|---|---|
| [Admin guide](./ADMIN_GUIDE.md) | You manage domains, accounts, sending, backups and upgrades |
| [Troubleshooting](./TROUBLESHOOTING.md) | Mail isn't arriving, the dashboard doesn't load, or sending fails |
| [Importing mail](./IMPORT_MAIL.md) | You're moving old mail in from Resend or `.eml` files |

## Using it

| Guide | Read it when |
|---|---|
| [User guide](./USER_GUIDE.md) | You read and send mail in the dashboard |
| [Mobile apps](../mobile/README.md) | You want MailService on Android or iOS |
| [Agent access](./AGENT_ACCESS.md) | You want an AI agent or a script to read, draft or send your mail |
| [Webhooks](./WEBHOOKS.md) | You want your own service told when mail arrives |
| [Mail router agent](../agents/mail-router/README.md) | You want Claude to sort arriving mail by topic (finance, legal, support...) and hand each message to that topic's agent |

## Working on the code

| Guide | Read it when |
|---|---|
| [Development guide](./DEVELOPMENT.md) | You build, test or change MailService, or publish a release |
| [Architecture spec](../cloudflare_based_mail_service_full_stack_project_overview.md) | You change how mail flows or where the security boundaries are |
| [Security policy](../SECURITY.md) | You found a vulnerability, or want to know how data is protected |
