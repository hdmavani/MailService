# Putting the iOS app on TestFlight

iPhones install apps only from the App Store or TestFlight, so maild can't hand out the
iOS app the way it hands out the Android APK. TestFlight is Apple's beta channel: you upload
a build once, and the people you invite install it with the TestFlight app.

These steps need things only you have: a paid Apple Developer Program membership, a Mac with
Xcode 16 or newer, and your Apple account. Nothing here is automated; the CI job only checks
that the app compiles.

## What you need

- **Apple Developer Program** membership (yearly fee), enrolled as an individual or an
  organization. Sign up at developer.apple.com/programs. Enrollment can take a day or two.
- **A Mac with Xcode 16+** signed in with that Apple account (Xcode → Settings → Accounts).
- **A maild server on HTTPS with a real certificate.** iOS refuses plain HTTP and
  self-signed certificates for anything but the local network (App Transport Security).
- For outside testers only: **a test account on a server Apple's reviewers can reach**,
  with some harmless mail in it (see [External testers](#external-testers-optional)).

## 1. One-time setup

### Make the app yours

1. Open `mobile/ios/MailService.xcodeproj` in Xcode.
2. Select the **MailService** target → **Signing & Capabilities**:
   - **Team**: your developer team.
   - Keep **Automatically manage signing** on.
   - **Bundle Identifier**: change `com.mailservice.app` to one under a domain you own,
     for example `com.example.mail`. Bundle IDs are unique across every Apple developer,
     and the placeholder may be taken. Xcode registers the new one for you.
3. Build and run on your own iPhone once (plug it in, pick it as the destination, ⌘R) to
   check signing works. The first time, the phone asks you to turn on Developer Mode.

The app icon (`MailService/Assets.xcassets/AppIcon.appiconset/AppIcon.png`, 1024×1024, no
transparency) is already in the project. Replace it if you want your own.

### Create the app in App Store Connect

1. Go to appstoreconnect.apple.com → **Apps** → **+** → **New App**.
2. Fill in:
   - **Platforms**: iOS
   - **Name**: what testers see. It must be unique on the App Store, so "MailService" alone
     may be refused; something like "MailService – Example Co" works. You can change it later.
   - **Primary language**, and **Bundle ID**: pick the one from step 2 above (it appears
     after Xcode registered it).
   - **SKU**: any private reference, for example `mailservice-ios`.
   - **User access**: Full access.
3. Create. You don't need screenshots, a description or pricing for TestFlight.

## 2. Upload a build

Do this for every version you want testers to get.

1. In Xcode, select the target → **General** → **Identity**:
   - **Version** (`MARKETING_VERSION`, now `1.0`): what testers see. Raise it for a new release.
   - **Build** (`CURRENT_PROJECT_VERSION`, now `1`): must be higher than any build already
     uploaded for that version. Raise it every time you upload.
2. Set the run destination to **Any iOS Device (arm64)**.
3. **Product → Archive**. When it finishes, the Organizer window opens with the archive.
4. Click **Distribute App** → **TestFlight & App Store** (or **TestFlight Internal Only** if
   it should never go to outside testers) → **Distribute**. Xcode signs and uploads it.
5. Wait for the email saying the build has finished processing (usually 5–30 minutes). The
   build then shows under **TestFlight** in App Store Connect.

Export compliance: the project's `Info.plist` already says the app uses only standard
encryption (`ITSAppUsesNonExemptEncryption` = NO; it only talks HTTPS), so App Store Connect
won't stop to ask.

## 3. Invite testers

Testers install **TestFlight** from the App Store on their iPhone or iPad (iOS 17 or later),
open your invitation, and tap **Install**. Updates arrive in TestFlight as you upload them.

### Internal testers (no review)

People on your App Store Connect team, up to 100.

1. App Store Connect → **Users and Access** → add each person (the **Developer** or
   **Marketing** role is enough) if they aren't on your team yet.
2. Your app → **TestFlight** → **Internal Testing** → **+** → create a group, add the people,
   and turn on **Automatic Distribution** so each new build reaches them.

They get every build as soon as it has processed.

### External testers (optional)

Anyone with an email address, up to 10,000, or through a public link. The first build you
give them goes through **TestFlight App Review** (often within a day); later builds usually
don't need a full review.

1. Your app → **TestFlight** → **Test Information**: a short beta description, a feedback
   email, and anything else it asks for (it may ask for a privacy policy URL).
2. **Beta App Review Information**: your contact details, and since the app needs a sign-in,
   a **demo account**:
   - Server: the URL of a maild Apple's reviewers can reach over HTTPS, written in the notes
     ("Enter https://mail.example.com as the server").
   - Username and password of an ordinary account (not an admin) with a few harmless test
     messages. Don't hand over a real mailbox: reviewers read what's in it.
   - Use an account without two-step sign-in, or reviewers can't get in.
3. **External Testing** → **+** → create a group → add the build → add testers by email, or
   turn on **Public Link** and share it.

## Things to know

- **A build works for 90 days**, then TestFlight stops opening it. Upload a newer build
  before then to keep testers going.
- **Every tester needs a maild account** on your server; TestFlight only installs the app.
  They sign in with your server's address, their username and password, as on Android.
- **No new-mail notifications on iOS**: the app checks for mail when it is opened or pulled
  to refresh (see `mobile/README.md`).

## When something goes wrong

| Message | What to do |
|---|---|
| "No profiles for '…' were found" / signing errors | Pick your **Team** in Signing & Capabilities and keep automatic signing on. |
| "The bundle identifier … is not available" | Someone already has it. Choose another under your own domain. |
| "The bundle version must be higher than the previously uploaded version" | Raise **Build** and archive again. |
| "Missing required icon" | The 1024×1024 `AppIcon.png` must be in the asset catalog, with no transparency. |
| Upload succeeds but no build appears | Processing can take a while; check your email for a rejection explaining why. |
| The app can't connect to your server | The server needs HTTPS with a certificate iOS trusts (Let's Encrypt is fine). |
