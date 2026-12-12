# Mobile apps (Android and iOS)

Two native apps for reading and sending MailService mail on a phone:

| | Path | Stack | Minimum OS |
|---|---|---|---|
| Android | [`android/`](android/) | Kotlin, Jetpack Compose, Material 3. No third-party libraries beyond AndroidX and kotlinx (serialization, coroutines) | Android 8.0 (API 26) |
| iOS | [`ios/`](ios/) | Swift, SwiftUI. No third-party libraries | iOS 17 |

Both talk to the same `maild` the dashboard uses, over its REST API. Nothing extra is
deployed: a person enters their server's address (the dashboard's URL) and signs in with
their dashboard username and password.

The Android app is handed out by `maild` itself: release builds embed the signed APK, and the
dashboard offers it under Settings → Mobile app and on the sign-in page (*Get the Android
app*). See [Download from the server](#download-from-the-server). iOS installs apps only from
the App Store or TestFlight, so the iOS app has no download; [`ios/TESTFLIGHT.md`](ios/TESTFLIGHT.md)
walks through TestFlight.

## What the apps do

- **Sign in** with the server address, username and password, and the code from an
  authenticator app (or a recovery code) when the account uses two-step sign-in. HTTPS only
  (plain HTTP is accepted for `localhost`, `127.0.0.1` and the Android emulator's `10.0.2.2`,
  for development).
- **New-mail notifications** (Android; a switch in the side menu): with no push service,
  WorkManager wakes the app about every 15 minutes (later when the phone saves battery) and it
  asks for unread inbox mail newer than the newest it already announced. Nothing is announced
  while the app is on screen, and the lock screen shows only "New mail". iOS doesn't have this:
  Apple gives background checks no schedule an app can rely on.
- **Folders**: Inbox, Favorites, Sent, Drafts, Archive, Promotions, Spam, Trash; each inbox
  (address) the account reads, with unread counts; and the account's tags.
- **Lists**: newest first, 50 at a time with more loaded on scroll, pull to refresh, search
  (`q`), unread shown in bold, a star to favorite.
- **Reader**: decoded headers, the HTML body in a locked-down web view (see *Privacy*) or the
  plain text, attachments to open or share, and the actions Reply, Reply all, Forward,
  Favorite, Mark unread, Archive, Move to inbox, Spam / Not spam, Trash, Restore,
  Delete forever (from Trash), Tags and Save sender to contacts.
- **Tags**: put the account's tags on a message or take them off, and make a new tag
  (name and one of the nine colors). Renaming and deleting tags stays in the dashboard.
- **Contacts**: To, Cc and Bcc suggest contacts as you type and insert them as
  `Name <address>, `. The reader saves a message's sender as a contact.
- **Compose**: From (the addresses the account can send as), To, Cc, Bcc, Subject, a
  plain-text body (sent as HTML: escaped, line breaks kept), attachments (25 MB in all),
  Send and Save draft. Replies quote the original and keep the thread (`in_reply_to`,
  `references`). Opening a draft continues it; sending or re-saving it moves the old copy
  to Trash, as the dashboard does.
- **Undo and scheduled send** are dashboard features: the apps send at once and don't list
  the Scheduled folder (`folder=scheduled`); Sent shows only mail that has gone out.
- **Signatures**: a new message, reply or forward gets the account's signature for the
  From address (written in the dashboard, Settings → Signatures), as plain text after a
  blank line and `-- `, above any quoted text. Picking another From swaps it, unless it was
  edited. A continued draft keeps what it has. A server without signatures has none.

Admin screens (accounts, domains, Cloudflare, import), agent tokens, templates, blocked
senders and the rest of Settings stay in the web dashboard.

## API used

Every request after sign-in carries `Authorization: Bearer <token>`, the token
`POST /api/login` returns. It is a login session, like the dashboard's cookie: it reaches
the session-only routes and lasts 400 days. `POST /api/logout` ends it on the server.
A `401` from any route means the session ended (signed out elsewhere, password changed,
account suspended): the app forgets the token and shows sign-in. Errors are plain text
meant for people; the apps show them as they are. A `429` carries `Retry-After`.

| Purpose | Request |
|---|---|
| Sign in / out | `POST /api/login` `{username, password, code?}` → `{token, user}`; a 401 with `X-Two-Factor: required` asks for the code from the authenticator app (or a recovery code), sent again with the password; `POST /api/logout` |
| Account and its addresses | `GET /api/me` → `{user, mailboxes: [{address, user_id, created_at}]}` |
| Inboxes with unread counts | `GET /api/inboxes` → `[{address, domain, user_id, username?, unread}]` (every address, for admins) |
| List | `GET /api/emails?folder=&favorite=1&tag=&address=&q=&limit=&offset=` → `{emails, total, limit, offset}`; `folder` is `inbox`, `sent`, `drafts`, `archive`, `trash`, `spam`, `promotions` or `all` (everything but the trash, for Favorites and tags) |
| Unread count | `GET /api/emails/unread-count` → `{inbox}` |
| Message, decoded | `GET /api/emails/{id}/content` → `{message_id, in_reply_to?, references?, from, reply_to?, to?, cc?, subject, date?, text, text_from_html?, html?, attachments: [{index, filename, content_type, size_bytes, content_id?}]}` |
| Attachment | `GET /api/emails/{id}/attachments/{index}` → the decoded bytes, always `application/octet-stream` |
| Read / unread | `POST` / `DELETE /api/emails/{id}/read` |
| Favorite | `POST` / `DELETE /api/emails/{id}/favorite` |
| Move | `POST /api/emails/{id}/archive`, `/restore`, `/spam`, `/promotion`, `/inbox`; `DELETE /api/emails/{id}` (to Trash); `DELETE /api/emails/{id}/permanent` (from Trash, for good) |
| Tags | `GET /api/tags` → `[{id, name, color, created_at}]`; `POST /api/tags` `{name, color}`; `POST` / `DELETE /api/emails/{id}/tags/{tag}` |
| Contacts | `GET /api/contacts` → `[{id, name, email, note, …}]`; `POST /api/contacts` `{name, email, note}` |
| Signatures | `GET /api/signatures` → `[{address, html, text, updated_at}]` (the apps use `text`; 404 on servers from before signatures) |
| Send | `POST /api/emails/send`, multipart: `from`, `to`, `cc`, `bcc`, `subject`, `body` (HTML), `in_reply_to`, `references` (a JSON array), `attachments` (files) |
| Save draft | `POST /api/emails/draft`, the same fields without attachments |

An email in a list (`Email`) has `id`, `sender`, `recipients`, `subject`, `received_at`,
`mailbox` (the address, or `sent` / `drafts`), `flags` (`read`, `archived`, `deleted`, `spam`,
`promotion`, `sending`, `sent`, `failed`), and the caller's own `favorite` and `tags` (tag IDs).
Which folder a message is in follows the dashboard's `folderOf` (`frontend/lib/api.ts`):
deleted → Trash, `sent` → Sent, `drafts` → Drafts, spam → Spam, archived → Archive,
promotion → Promotions, else Inbox.

`/content` and `/attachments/{index}` exist for the apps: `maild` parses the MIME once, with
the same parser as the MCP `read_email` tool, so neither app carries a MIME parser.

## Security and privacy

- **The token** is kept in the platform's protected store: the iOS Keychain
  (`kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly`, never backed up or synced), and on
  Android encrypted with an AES-256-GCM key in the Android Keystore, with app backup turned off.
  The password is never stored. Signing out calls `/api/logout` and deletes the token.
- **HTTPS only**, except the development hosts above. Android's network security config
  forbids cleartext everywhere else; iOS keeps App Transport Security on, allowing only
  local networking.
- **Reading mail never tells the sender.** HTML renders in a web view with JavaScript off,
  network loads blocked and a CSP of `default-src 'none'; img-src data:; style-src 'unsafe-inline'`.
  `<script>`, `<link>`, `<meta>`, `<base>`, `<iframe>`, `<object>`, `<embed>`, forms and `ping=` are
  stripped first. Inline images (`cid:`) are fetched through the API and embedded as `data:`
  URIs. **Show images** asks first, since it tells the sender the message was opened, and
  then allows `https:` images for that message only.
- **Links are confirmed.** Tapping a link shows where it really goes and offers a version
  without redirects and tracking parameters, the same rules as the dashboard's
  `frontend/lib/tracking.ts`. Only `http`, `https` and `mailto` links are offered;
  `mailto` opens Compose.
- **Attachments** are saved to the app's cache and handed to the system's viewer or share
  sheet; the app never renders them itself.
- **Screens**: Android sets no special flags; nothing on screen is more sensitive than the
  mail itself. Add `FLAG_SECURE` in `MainActivity` if your policy requires it.

## Build and run

### Android

Needs JDK 17 or newer and the Android SDK (platform 36). From `mobile/android`:

```bash
./gradlew assembleDebug
```

The APK is `app/build/outputs/apk/debug/app-debug.apk`. Install it on a phone or emulator
with `adb install`, or open the folder in Android Studio. Against a local `maild` in the
emulator, use `http://10.0.2.2:9876` as the server address. Change `applicationId` in
`app/build.gradle.kts` to your own before publishing.

A signed release build reads its key from the environment, never from the repository:

```bash
ANDROID_KEYSTORE=/path/to/release.jks ANDROID_KEYSTORE_PASSWORD=... ANDROID_KEY_ALIAS=mailservice \
  ./gradlew assembleRelease -PappVersionName=1.4.0 -PappVersionCode=10400
```

(`ANDROID_KEY_PASSWORD` defaults to the keystore password.) Without `ANDROID_KEYSTORE`,
`assembleRelease` makes an unsigned APK, which Android won't install.

#### Download from the server

`maild` serves the APK built into it at `GET /download/MailService.apk`. `GET /api/apps` reports
its version, size and SHA-256 (or `"android": null`). Both are public, so the sign-in page can
link the app. Embed an APK when building maild:

```bash
ANDROID_APK=mobile/android/app/build/outputs/apk/release/app-release.apk scripts/build.sh
```

Releases do this on their own once the repository has the signing key. Create the key once,
keep it backed up, and never commit it: Android installs an update only when it is signed
with the same key, so a lost key means every user has to uninstall and reinstall.

```bash
keytool -genkeypair -keystore mailservice-release.jks -alias mailservice \
  -keyalg RSA -keysize 4096 -validity 10000 -dname "CN=MailService"
```

Then add the repository secrets. With the GitHub CLI (works on macOS and Linux; nothing is
printed, and the password is typed at a prompt):

```bash
base64 < mailservice-release.jks | tr -d '\n' | gh secret set ANDROID_KEYSTORE_BASE64
gh secret set ANDROID_KEYSTORE_PASSWORD
gh secret set ANDROID_KEY_ALIAS -b mailservice
```

Or on GitHub under Settings → Secrets and variables → Actions: `ANDROID_KEYSTORE_BASE64` (the
output of `base64 < mailservice-release.jks | tr -d '\n'`), `ANDROID_KEYSTORE_PASSWORD` and
`ANDROID_KEY_ALIAS` (`mailservice`). Add `ANDROID_KEY_PASSWORD` only if the key has a password
of its own; `keytool` gives it the keystore's by default. The next `v*.*.*` tag builds the
APK with that version (`v1.4.2` → versionName `1.4.2`, versionCode `10402`), embeds it in
`maild` and attaches it to the GitHub Release. Users update by downloading it again after the
server is upgraded.

Unit tests run with `./gradlew :app:testDebugUnitTest`. Set `MAILD_TEST_URL`,
`MAILD_TEST_USER` and `MAILD_TEST_PASSWORD` (an admin with mail in its inbox) and the same
command also runs `ApiIntegrationTest`, which takes the app's API client through sign-in,
reading, attachments, flags, tags, contacts, drafts, sending and sign-out against that server.

### iOS

Needs a Mac with Xcode 16 or newer. Open `mobile/ios/MailService.xcodeproj`, choose your
team under *Signing & Capabilities*, change the bundle identifier to your own, and run on a
simulator or a device. Against a local `maild` in the simulator, use `http://localhost:9876`.
To give the app to others, upload it to TestFlight: [`ios/TESTFLIGHT.md`](ios/TESTFLIGHT.md).

## Layout

```
mobile/
├── android/                 Gradle project, one module
│   └── app/src/main/java/com/mailservice/app/
│       ├── data/            API client, models, token store
│       ├── ui/              Compose screens (sign in, mailbox, reader, compose)
│       └── util/            HTML hardening, link checks, quoting
└── ios/
    └── MailService/
        ├── API/             API client, models, Keychain store
        ├── Views/           SwiftUI screens
        └── Support/         HTML hardening, link checks, quoting
```
