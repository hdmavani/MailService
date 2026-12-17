# Development guide

How to build, run and test MailService from source, and how a release is made. Before changing how
mail flows or where security checks happen, read the
[architecture spec](../cloudflare_based_mail_service_full_stack_project_overview.md) and
[CLAUDE.md](../CLAUDE.md), which hold the rules the code follows.

## What you need

- **Go**, the version in [`backend/go.mod`](../backend/go.mod)
- **Node.js 20.9 or newer**, with npm, for the dashboard
- For the phone apps: JDK 17 and the Android SDK, or Xcode on a Mac. See [mobile/README.md](../mobile/README.md)

SQLite is built in (pure Go, no CGO), so there's no database to install.

## The repository

```
backend/            Go: maild, create-admin, import-eml
  cmd/              the three programs (keep main.go small)
  internal/         everything else: http, inbound, mailstore, email, outbound, security, ...
  pkg/              small utilities that never import internal/
  configs/          maild.example.yaml, nginx.conf.example
frontend/           Next.js dashboard, built as static files and embedded in maild
mobile/             android/ (Kotlin, Compose) and ios/ (Swift, SwiftUI)
worker/             the Cloudflare Email Worker
scripts/            build.sh, install.sh and helper scripts
docs/               these guides
```

## Run it locally

```bash
# 1. A config for development
cd backend
cp configs/maild.example.yaml configs/maild.yaml
sed -i "s/CHANGE_ME_RUN_openssl_rand_hex_32/$(openssl rand -hex 32)/" configs/maild.yaml

# 2. Build everything (dashboard embedded) and start maild
cd .. && scripts/build.sh
cd backend && ./bin/maild                      # http://localhost:9876

# 3. An admin to sign in with
./bin/create-admin -config configs/maild.yaml -username admin -password 'dev-password-123'
```

`configs/maild.yaml`, `mail.db`, `mailstore/` and `maild.log` stay in `backend/` and are ignored by
git. The log is JSON: `tail -f maild.log`.

### Working on the dashboard

Run maild as above, then in another terminal:

```bash
cd frontend
npm install
npm run dev               # http://localhost:3000, sends /api to maild on :9876
```

Set `MAILD_URL` if maild runs elsewhere. The dashboard must stay a static export: client components
only, no server actions, API routes, middleware or dynamic `[param]` routes.

A plain `go build ./cmd/maild` works for backend work too, but serves only the API (the dashboard
page says so).

### Working on the Worker

[`worker/index.js`](../worker/index.js) is the code Cloudflare runs. maild carries a copy in
`backend/internal/cloudflare/worker.js` for **Connect automatically**, and a test fails if the two
differ, so copy your change over:

```bash
cp worker/index.js backend/internal/cloudflare/worker.js
```

Keep the Worker small: it signs and forwards, nothing else. No parsing, storage or business logic.

## Tests and checks

These are what CI runs ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) on every push and
pull request:

```bash
cd backend
gofmt -l .                       # must print nothing
go vet ./...
go test ./...
go test ./internal/inbound/...   # one package

cd ../frontend
npm ci
npx tsc --noEmit -p .
npm run build

cd ..
node --check worker/index.js
shellcheck -s sh scripts/install.sh    # install.sh must stay POSIX sh

cd agents/mail-router            # the optional topic router, its own Go module
gofmt -l . && go vet ./... && go test ./...
```

Changes under `mobile/` also run [`mobile.yml`](../.github/workflows/mobile.yml): Android unit tests
and a debug APK, and an iOS simulator build.

## Rules worth knowing before you change things

- **Disk before database.** A message is written to disk and synced before its row is added. The
  database can be rebuilt from the `.eml` files.
- **Every authenticated API route picks one guard:** `auth.RequireScope(...)` (usable by agent
  tokens) or `auth.SessionOnly` (dashboard and apps only).
- **Every mail read goes through `email.Viewer`,** so a user never sees another account's mail.
- **Client addresses come from `security.ClientIP`.** Never read `X-Forwarded-For` yourself.
- **Database changes are new numbered migrations** in `backend/internal/db/migrations`. They only
  go forward.
- **The phone apps use the same API.** A change to an endpoint they call must keep them working.
- **Docs:** update the guide a change affects. Operators read [INSTALL.md](./INSTALL.md),
  [DEPLOY.md](./DEPLOY.md) and [CONFIGURATION.md](./CONFIGURATION.md); users read
  [USER_GUIDE.md](./USER_GUIDE.md).

## Releases (maintainers)

On the computer that holds the release key (`~/.ssh/mailservice-release`):

```bash
scripts/release.sh v1.2.3     # v1.3.0-rc.1 style tags become pre-releases
```

It tags `origin/main` and pushes the tag; [`release.yml`](../.github/workflows/release.yml) runs
the CI checks, builds the dashboard once, embeds it in static `maild` binaries for linux/amd64 and
linux/arm64, and creates a draft GitHub Release; the script then signs its `SHA256SUMS` and
publishes it (see [DEPLOY.md](./DEPLOY.md#publishing-a-release-maintainers)). The release has:

- `mailservice-<version>-linux-<arch>.tar.gz`: `bin/` (maild, create-admin, import-eml), the example
  configs, the Worker, `DEPLOY.md` and `AGENT_INSTALL.md`;
- `SHA256SUMS` and `SHA256SUMS.sig`, its signature with the release key; servers install nothing
  whose signature doesn't check out with `RELEASE_KEYS` in `scripts/install.sh`;
- `install.sh`, so `releases/latest/download/install.sh` is always the newest installer;
- `MailService-<version>.apk`, when the repository has the Android signing secrets
  (`ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`; see
  [mobile/README.md](../mobile/README.md)). maild embeds it and offers it in the dashboard.

`maild -version` prints the tag the binary was built from.
