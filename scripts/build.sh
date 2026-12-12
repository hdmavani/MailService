#!/usr/bin/env bash
# Builds maild with the dashboard inside it: one binary that serves the API
# and the dashboard on one port.
#
#   scripts/build.sh                    # → backend/bin/maild, create-admin, import-eml
#   VERSION=v1.2.3 OUT=dist/bin scripts/build.sh
#   GOOS=linux GOARCH=arm64 scripts/build.sh
#
# Needs Go and Node.js 20.9+ (npm). SKIP_WEB=1 reuses the dashboard already
# in backend/internal/webui/dist instead of building it again.
#
# ANDROID_APK=path/to/signed.apk embeds the Android app too, so the dashboard
# offers it for download (ANDROID_VERSION names it; default: VERSION). Without
# it, an app already in backend/internal/mobileapp/dist stays; NO_ANDROID=1
# removes it.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
dist="$root/backend/internal/webui/dist"
out="${OUT:-$root/backend/bin}"
case "$out" in /*) ;; *) out="$root/$out" ;; esac
version="${VERSION:-$(git -C "$root" describe --tags --always --dirty 2>/dev/null || echo dev)}"

if [ "${SKIP_WEB:-}" != "1" ]; then
  echo "==> Building the dashboard"
  (
    cd "$root/frontend"
    if [ ! -d node_modules ] || [ package-lock.json -nt node_modules ]; then
      npm ci --no-audit --no-fund
    fi
    rm -rf out
    npm run build
  )

  echo "==> Embedding it in maild"
  # Keep the README that holds the directory in git; replace everything else
  find "$dist" -mindepth 1 ! -name README.md -exec rm -rf {} +
  cp -a "$root/frontend/out/." "$dist/"
fi

if [ ! -f "$dist/index.html" ]; then
  echo "error: no dashboard in $dist (run without SKIP_WEB=1)" >&2
  exit 1
fi

apk_dir="$root/backend/internal/mobileapp/dist"
if [ -n "${ANDROID_APK:-}" ] || [ "${NO_ANDROID:-}" = "1" ]; then
  find "$apk_dir" -mindepth 1 ! -name README.md -exec rm -rf {} +
fi
if [ -n "${ANDROID_APK:-}" ]; then
  if [ "$(head -c 4 "$ANDROID_APK" | od -An -c | tr -d ' ')" != 'PK003004' ]; then
    echo "error: ANDROID_APK=$ANDROID_APK is not an APK" >&2
    exit 1
  fi
  echo "==> Embedding the Android app"
  cp "$ANDROID_APK" "$apk_dir/MailService.apk"
  printf '{"version":"%s"}\n' "${ANDROID_VERSION:-$version}" > "$apk_dir/android.json"
fi

echo "==> Building maild $version"
mkdir -p "$out"
cd "$root/backend"
export CGO_ENABLED="${CGO_ENABLED:-0}" # SQLite is pure Go, so static binaries work
go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out/maild" ./cmd/maild
go build -trimpath -ldflags "-s -w" -o "$out/create-admin" ./cmd/create-admin
go build -trimpath -ldflags "-s -w" -o "$out/import-eml" ./cmd/import-eml

echo "==> Done: $out/maild (API and dashboard on one port)"
