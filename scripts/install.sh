#!/bin/sh
# Installs or upgrades MailService (maild with the dashboard built in) from a
# GitHub Release, on Linux with systemd.
#
#   curl -fsSL https://github.com/hdmavani/MailService/releases/latest/download/install.sh | sudo sh
#
# Run it again, or run `sudo mailservice-update`, to upgrade to the latest
# release. Pick a version with MAILSERVICE_VERSION=v1.2.3 (or `-s -- --version
# v1.2.3` when piping into sh).
#
# A fresh install creates the mailservice user, the directories, a config with
# a new signing secret, the systemd service and the first admin (printed once).
# An upgrade stops maild, backs up mail.db and the config, switches to the new
# release and starts it again; if the new version doesn't come up healthy, it
# puts the previous version and database back.
#
# It never touches nginx, TLS, DNS or Cloudflare: see docs/DEPLOY.md.
set -eu

REPO="${MAILSERVICE_REPO:-hdmavani/MailService}"
VERSION="${MAILSERVICE_VERSION:-latest}"

OPT=/opt/mailservice
ETC=/etc/mailservice
DATA=/var/lib/mailservice
BACKUPS=/var/backups/mailservice
CONFIG="$ETC/maild.yaml"
UNIT=/etc/systemd/system/maild.service
UPDATER=/usr/local/sbin/mailservice-update
SERVICE_USER=mailservice

say() { printf '==> %s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) [ $# -ge 2 ] || die "--version needs a value, e.g. --version v0.2.0"; VERSION="$2"; shift 2 ;;
    --version=*) VERSION="${1#--version=}"; shift ;;
    -h|--help) sed -n '2,17p' "$0" 2>/dev/null || true; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done

# --- Checks -----------------------------------------------------------------

[ "$(uname -s)" = Linux ] || die "MailService runs on Linux; see docs/DEPLOY.md"
[ "$(id -u)" -eq 0 ] || die "run as root, e.g. curl -fsSL ... | sudo sh"
command -v systemctl >/dev/null 2>&1 || die "systemd is required"
for tool in curl tar sha256sum openssl; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is required (install it with your package manager)"
done

case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) die "no release for $(uname -m); build from source (docs/DEPLOY.md)" ;;
esac

# --- Which release ----------------------------------------------------------

if [ "$VERSION" = latest ]; then
  # GitHub redirects /releases/latest to /releases/tag/<tag>; no API token needed
  url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest") ||
    die "can't reach GitHub to find the latest release"
  VERSION="${url##*/}"
fi
case "$VERSION" in
  v[0-9]*.[0-9]*.[0-9]*) ;;
  *) die "not a release version: $VERSION" ;;
esac

current=""
if [ -L "$OPT/current" ]; then
  current=$(basename "$(readlink "$OPT/current")")
fi

if [ "$current" = "$VERSION" ]; then
  say "MailService $VERSION is already installed and current"
  exit 0
fi

# --- Download and verify ----------------------------------------------------

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
name="mailservice-$VERSION-linux-$ARCH"
base="https://github.com/$REPO/releases/download/$VERSION"

say "Downloading MailService $VERSION ($ARCH)"
curl -fsSL -o "$tmp/$name.tar.gz" "$base/$name.tar.gz" || die "no $name.tar.gz in release $VERSION"
curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" || die "no SHA256SUMS in release $VERSION"
(cd "$tmp" && grep " $name.tar.gz\$" SHA256SUMS | sha256sum --check --status) ||
  die "checksum mismatch for $name.tar.gz; not installing"

install -d -m 755 "$OPT/releases"
rm -rf "${OPT:?}/releases/$VERSION"
tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
mv "$tmp/$name" "$OPT/releases/$VERSION"
"$OPT/releases/$VERSION/bin/maild" -version >/dev/null 2>&1 || die "the downloaded maild doesn't run on this machine"

# --- Helpers ----------------------------------------------------------------

# The port maild listens on, from the config (server.port)
port() {
  p=$(awk '/^server:/ {s=1; next} /^[^ #]/ {s=0} s && /^[ \t]+port:/ {print $2; exit}' "$CONFIG" 2>/dev/null | tr -d '"')
  echo "${p:-9876}"
}

# Waits up to 30s for maild to answer /health
healthy() {
  i=0
  while [ $i -lt 30 ]; do
    if curl -fsS -o /dev/null "http://127.0.0.1:$(port)/health" 2>/dev/null; then
      return 0
    fi
    i=$((i + 1))
    sleep 1
  done
  return 1
}

install_updater() {
  cat >"$UPDATER" <<EOF
#!/bin/sh
# Upgrades MailService to the latest release (or MAILSERVICE_VERSION=vX.Y.Z)
set -eu
script=\$(mktemp)
trap 'rm -f "\$script"' EXIT
curl -fsSL -o "\$script" "https://github.com/$REPO/releases/latest/download/install.sh"
MAILSERVICE_REPO="$REPO" sh "\$script" "\$@"
EOF
  chmod 755 "$UPDATER"
}

# Gives the config a key for encrypting saved Cloudflare tokens when it has
# none yet. Older maild versions ignore the setting.
ensure_token_key() {
  if grep -q '^cloudflare:' "$CONFIG"; then
    return 0
  fi
  key=$(openssl rand -hex 32)
  printf '\n# Encrypts stored credentials: saved Cloudflare tokens, domain signing secrets\n# and SMTP passwords (added by install.sh). Don'"'"'t change or lose it.\ncloudflare:\n  token_key: "%s"\n' "$key" >>"$CONFIG"
  unset key
  say "Added cloudflare.token_key to $CONFIG"
}

# --- Upgrade ----------------------------------------------------------------

if [ -n "$current" ]; then
  say "Upgrading MailService $current -> $VERSION"
  stamp=$(date +%Y%m%d-%H%M%S)
  dest="$BACKUPS/$stamp"
  install -d -m 700 "$dest"

  # Stopped first, so the database copy is consistent without sqlite3
  systemctl stop maild
  for f in mail.db mail.db-wal mail.db-shm; do
    if [ -f "$DATA/$f" ]; then cp -p "$DATA/$f" "$dest/"; fi
  done
  cp -p "$CONFIG" "$dest/"
  readlink "$OPT/current" >"$dest/previous-backend"
  say "Backed up the database and config to $dest"
  ensure_token_key

  ln -sfn "$OPT/releases/$VERSION" "$OPT/current"
  systemctl start maild || true
  if healthy; then
    install_updater
    say "MailService $VERSION is running (backup: $dest)"
    exit 0
  fi

  warn "$VERSION didn't come up healthy; putting $current back"
  journalctl -u maild -n 20 --no-pager >&2 || true
  systemctl stop maild || true
  ln -sfn "$(cat "$dest/previous-backend")" "$OPT/current"
  rm -f "$DATA/mail.db-wal" "$DATA/mail.db-shm"
  for f in mail.db mail.db-wal mail.db-shm; do
    if [ -f "$dest/$f" ]; then cp -p "$dest/$f" "$DATA/"; fi
  done
  systemctl start maild
  healthy || die "the previous version didn't come back either; see journalctl -u maild"
  die "upgrade failed; still on $current (backup: $dest)"
fi

# --- Fresh install ----------------------------------------------------------

say "Installing MailService $VERSION"

if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  nologin=$(command -v nologin || echo /usr/sbin/nologin)
  useradd --system --home "$DATA" --shell "$nologin" "$SERVICE_USER"
fi
install -d -o "$SERVICE_USER" -g "$SERVICE_USER" -m 750 "$DATA" "$DATA/mailstore"
install -d -o root -g "$SERVICE_USER" -m 750 "$ETC"
install -d -m 700 "$BACKUPS"
ln -sfn "$OPT/releases/$VERSION" "$OPT/current"

if [ -f "$CONFIG" ]; then
  say "Keeping the existing $CONFIG"
else
  secret=$(openssl rand -hex 32)
  sed \
    -e "s|CHANGE_ME_RUN_openssl_rand_hex_32|$secret|" \
    -e "s|root: \"./mailstore\"|root: \"$DATA/mailstore\"|" \
    -e "s|dsn: \"file:./mail.db?mode=rwc\"|dsn: \"file:$DATA/mail.db?mode=rwc\"|" \
    "$OPT/current/configs/maild.example.yaml" >"$CONFIG.new"
  unset secret
  if grep -qE 'CHANGE_ME|"\./' "$CONFIG.new"; then
    rm -f "$CONFIG.new"
    die "couldn't fill in the config template; set it up by hand (docs/DEPLOY.md step 3)"
  fi
  chown root:"$SERVICE_USER" "$CONFIG.new"
  chmod 640 "$CONFIG.new"
  mv "$CONFIG.new" "$CONFIG"
  say "Wrote $CONFIG with a new signing secret"
fi

ensure_token_key

cat >"$UNIT" <<EOF
[Unit]
Description=MailService daemon (maild)
After=network-online.target
Wants=network-online.target

[Service]
User=$SERVICE_USER
Group=$SERVICE_USER
WorkingDirectory=$DATA
Environment=CONFIG_PATH=$CONFIG
ExecStart=$OPT/current/bin/maild
Restart=on-failure
RestartSec=5s
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$DATA
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable maild >/dev/null 2>&1
systemctl restart maild
healthy || { journalctl -u maild -n 30 --no-pager >&2 || true; die "maild didn't start; see journalctl -u maild"; }

# The first admin, only on a database that has no account by that name yet
password=$(openssl rand -hex 12)
admin_made=""
if su -s /bin/sh "$SERVICE_USER" -c \
  "'$OPT/current/bin/create-admin' -config '$CONFIG' -username admin -password '$password'" >/dev/null 2>&1; then
  admin_made=1
fi

install_updater

say "MailService $VERSION is running on http://127.0.0.1:$(port)"
if [ -n "$admin_made" ]; then
  cat <<EOF

  First admin (shown once; change it after signing in):
    username: admin
    password: $password
EOF
else
  say "An admin account already exists; keeping it"
fi
unset password
cat <<EOF

Next steps (docs/DEPLOY.md):
  1. Put nginx and TLS in front:   $OPT/current/configs/nginx.conf.example  (step 5)
  2. Sign in at https://<your mail host>, add your domain under Settings > Domains
  3. Connect it to Cloudflare from the domain's Setup guide (step 8)

Upgrade later with:  sudo mailservice-update
EOF
