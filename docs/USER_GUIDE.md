# User guide

How to read, write and organize mail in the MailService dashboard. Open your server's address (for
example `https://mail.example.com`) and sign in with the username and password your admin gave you.

## Your mailboxes

You read and send as the addresses your admin gave you. They're listed in the sidebar under their
domain, each with its unread count; pick one to see only its mail, or **Inbox** for all of them.
Admins see every address on the server.

The folders:

| Folder | What's in it |
|---|---|
| **Inbox** | Mail you've received |
| **Favorites** | Messages you've starred, from any folder |
| **Sent** | Mail you've sent |
| **Scheduled** | Mail waiting to go out at a time you picked |
| **Drafts** | Messages you've started and saved |
| **Archive** | Mail you've filed away, out of the inbox |
| **Promotions** | Newsletters and marketing mail, filed here automatically |
| **Spam** | Mail that failed the sender's checks, or comes from someone you blocked |
| **Trash** | Deleted mail. It's removed for good after 30 days (your admin may set another time) |

New mail shows up on its own the moment it arrives (within about 30 seconds if your network or
proxy holds the live connection back), and the tab's title shows how many unread messages you have.

**Conversations.** Inbox, Sent, Archive, Spam and Promotions group a message with its replies into
one row. Opening it shows the whole conversation, and archiving, deleting or moving it acts on
every message of it in that folder.

## Reading mail

MailService protects you from senders who track when you open their mail:

- **Images from the web stay hidden** until you choose **Show images**. Loading them tells the
  sender you opened the message, so the dashboard asks first.
- **Every link asks before it opens.** You see where it really goes, and can open a clean version
  without the tracking parameters.

**Sign-in codes.** When a message carries a verification or sign-in code (for example "Your code is
482913"), the code shows beside it in the list and above the message. Click it to copy it. Desktop
notifications start with it too. The server finds codes by looking for words like *code*,
*verification* or *OTP* next to a short number; nothing is sent anywhere to do this. Mail that
arrived before this feature has no code shown.

Attachments that are pictures, PDFs or text files open in a preview: click one, and use the arrow
keys to move between them. Anything else downloads.

## Writing mail

Choose **Compose**, or **Reply**, **Reply all** or **Forward** on a message.

- **From:** pick which of your addresses it comes from.
- **To, Cc, Bcc:** start typing a name or address and pick from your contacts. Separate several
  addresses with commas.
- **Attachments:** up to 25 MB in total per message.
- **Templates:** insert a saved reply (make them under Settings → Templates).
- **Signature:** added on its own for the From address, and swapped if you change From (write them
  under Settings → Signatures).

**Undo send.** After you press Send there's a short window to take it back: **Undo** reopens the
message, attachments and all. It's 10 seconds by default; change it (or turn it off) under
Settings → Account. This setting is per browser.

**Schedule send.** Next to Send, pick **Tomorrow morning**, **Tomorrow afternoon**, **Monday
morning**, or a date and time. Scheduled mail waits in **Scheduled**, where **Cancel send** turns it
back into a draft. It's sent by the server, so your browser doesn't need to stay open.

**Mail to colleagues** on the same server is delivered straight to their inbox. Mail to outside
addresses goes through your domain's sending provider. If your domain has none, the dashboard says
so and nothing is sent; ask your admin.

## Finding mail

The search box matches words anywhere in a message: subject, sender, recipients, the text, and
attachment names. Case and accents don't matter, and each word you type matches the start of a word
(`invo` finds "invoice"). Search only covers your own mail. Messages that just arrived take a few
seconds to become searchable.

## Organizing mail

- **Star** a message to find it under **Favorites**.
- **Tags** are your own labels, in nine colors. Put them on a message from the reader; each tag has
  its own list in the sidebar. Rename or delete them under Settings → Tags.
- **Spam and Promotions:** move a message with **Spam**, **Promotions** or **Move to inbox**.
- **Block a sender** (Settings → Blocked senders) to send all their mail, past and future, to Spam.

Stars and tags are yours alone. Even an admin reading the same message has their own.

### Rules

Rules file arriving mail for you. Under **Settings → Rules**, make a rule with up to 10 conditions on
**From**, **To or Cc** or **Subject** (*contains*, *doesn't contain*, *is*, *ends with*), or on the
**Message text** (*contains*, *doesn't contain*: the words anywhere in the message, ignoring case),
matching all or any of them. A rule can:

- move the message to Inbox, Archive, Promotions, Spam or Trash;
- mark it read, star it, or tag it;
- stop later rules from running.

Rules run top to bottom; use the arrows to reorder them. A rule only acts on mail that arrives after it's made,
unless you choose **Run now** to apply it to the mail already in your inbox. A blocked sender, and mail
caught by your admin's server block list, always goes to Spam, whatever a rule says. Rules never delete mail.

## Contacts

**Settings → Contacts** is your own address book, which no one else can see. Add people there, or
save a message's sender from the reader. Compose suggests contacts as you type, and **Write** on a
contact starts a message to them. You never need a contact to send.

## Your account

Everything here is under **Settings → Account**.

- **Password:** at least 8 characters. Changing it signs you out on your other devices and cancels
  your agent tokens.
- **Two-step sign-in:** after your password, sign-in also asks for a code from an authenticator app
  (Google Authenticator, 1Password, Authy and others). Turn it on, scan the code with the app, and
  **save the ten recovery codes**: each one gets you in once if you lose your phone. If you lose both,
  ask an admin.
- **Notifications:** turn on desktop notifications to get a notification for new inbox mail while the
  dashboard's tab is in the background. Per browser.
- **Undo send:** how long the Undo window lasts.

Sessions don't time out: you stay signed in on a device until you sign out or change your password.

## On your phone

The Android app downloads from **Settings → Mobile app** (or *Get the Android app* on the sign-in
page). An iPhone app exists but is installed through TestFlight by whoever runs your server. Sign in
with your server's address, username and password. See [Mobile apps](../mobile/README.md).

The apps do almost everything the dashboard does. Undo send, scheduled send, rules, templates and
most of Settings stay in the dashboard.

## Letting an agent or a script use your mail

- **Agent access** (Settings → Agent access): give an AI agent such as Claude a token that lets it
  read, draft or send your mail, with only the permissions you pick. See
  [Agent access](./AGENT_ACCESS.md).
- **Webhooks** (Settings → Webhooks): have MailService tell a URL of yours when mail arrives. See
  [Webhooks](./WEBHOOKS.md).
