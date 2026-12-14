#!/bin/sh
# Installs or upgrades MailService (maild with the dashboard built in) from a
# GitHub Release, on Linux with systemd.
#
#   curl -fsSL https://github.com/hdmavani/MailService/releases/latest/download/install.sh | sudo sh
#
# Run it again, run `sudo mailservice-update`, or click Update in the
# dashboard (Settings > Updates) to upgrade to the latest release. Pick a
# version with MAILSERVICE_VERSION=v1.2.3 (or `-s -- --version v1.2.3` when
# piping into sh).
#
# A fresh install creates the mailservice user, the directories, a config with
# a new signing secret, the systemd service and the first admin (printed once).
# An upgrade stops maild, backs up mail.db and the config, switches to the new
# release and starts it again; if the new version doesn't come up healthy, it
# puts the previous version and database back.
#
# Every release is signed: its SHA256SUMS carries a signature made with the
# maintainer's release key, which never leaves the maintainer's computer. This
# script and the updater it installs refuse a release whose signature doesn't
# check out with the key below, so a release changed or published by anyone
# else, even with access to the GitHub account, is never installed.
#
# It never touches nginx, TLS, DNS or Cloudflare: see docs/DEPLOY.md.
set -eu

# The public keys releases are signed with (OpenSSH ed25519, one per line;
# scripts/release.sh signs with the matching private key). A new key is added
# here, released and signed with the old one, before the old one is removed.
RELEASE_KEYS='ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPOSuPODMi3dSU0kkf8K/wXwC6J4fJueBfIDPHnVz88A mailservice-release'

REPO="${MAILSERVICE_REPO:-hdmavani/MailService}"
VERSION="${MAILSERVICE_VERSION:-latest}"

OPT=/opt/mailservice
ETC=/etc/mailservice
DATA=/var/lib/mailservice
BACKUPS=/var/backups/mailservice
CONFIG="$ETC/maild.yaml"
UNIT=/etc/systemd/system/maild.service
UPDATER=/usr/local/sbin/mailservice-update
# Where maild asks for an update (it may write only under $DATA) and where
# the updater reports back (root-owned; maild reads it)
UPDATE_REQUEST=$DATA/update-request
UPDATE_STATE=/var/lib/mailservice-update
SERVICE_USER=mailservice

say() { printf '==> %s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) [ $# -ge 2 ] || die "--version needs a value, e.g. --version v0.2.0"; VERSION="$2"; shift 2 ;;
    --version=*) VERSION="${1#--version=}"; shift ;;
    -h|--help) sed -n '2,24p' "$0" 2>/dev/null || true; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done

# --- Checks -----------------------------------------------------------------

printf '%s\n' "$REPO" | grep -Eqx '[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+' || die "not a GitHub repository: $REPO"

[ "$(uname -s)" = Linux ] || die "MailService runs on Linux; see docs/DEPLOY.md"
[ "$(id -u)" -eq 0 ] || die "run as root, e.g. curl -fsSL ... | sudo sh"
command -v systemctl >/dev/null 2>&1 || die "systemd is required"
for tool in curl tar sha256sum openssl ssh-keygen; do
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

# Checks $1/SHA256SUMS against its signature $1/SHA256SUMS.sig
verify_signature() {
  printf '%s\n' "$RELEASE_KEYS" | while IFS= read -r key; do
    if [ -n "$key" ]; then
      printf 'mailservice-release namespaces="mailservice-release" %s\n' "$key"
    fi
  done >"$1/allowed_signers"
  ssh-keygen -Y verify -f "$1/allowed_signers" -I mailservice-release -n mailservice-release \
    -s "$1/SHA256SUMS.sig" <"$1/SHA256SUMS" >/dev/null 2>&1
}

# The updater hands over the SHA256SUMS it already checked, so both use the
# same file; run by hand, this downloads it
if [ -n "${MAILSERVICE_RELEASE_DIR:-}" ] && [ -f "$MAILSERVICE_RELEASE_DIR/SHA256SUMS" ] &&
  [ -f "$MAILSERVICE_RELEASE_DIR/SHA256SUMS.sig" ]; then
  cp "$MAILSERVICE_RELEASE_DIR/SHA256SUMS" "$MAILSERVICE_RELEASE_DIR/SHA256SUMS.sig" "$tmp/"
else
  curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" || die "no SHA256SUMS in release $VERSION"
  curl -fsSL -o "$tmp/SHA256SUMS.sig" "$base/SHA256SUMS.sig" ||
    die "release $VERSION isn't signed (no SHA256SUMS.sig); not installing. Releases before v1.3.0 aren't signed: install one with its own install.sh"
fi
verify_signature "$tmp" ||
  die "the signature of release $VERSION doesn't match the MailService release key; not installing (it needs ssh-keygen from OpenSSH 8.1 or later)"

say "Downloading MailService $VERSION ($ARCH)"
curl -fsSL -o "$tmp/$name.tar.gz" "$base/$name.tar.gz" || die "no $name.tar.gz in release $VERSION"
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

# The updater: `sudo mailservice-update` over SSH, and the same script run by
# systemd when an admin clicks Update in the dashboard (Settings > Updates).
# maild runs unprivileged and never replaces itself: it writes a version
# number into $UPDATE_REQUEST, mailservice-update.path notices it and runs
# `mailservice-update --from-dashboard` as root, which reports back in
# $UPDATE_STATE (root-owned, readable by maild).
install_updater() {
  install -d -o root -g "$SERVICE_USER" -m 750 "$UPDATE_STATE"
  printf 'repo=%s\nrequest=%s\n' "$REPO" "$UPDATE_REQUEST" >"$UPDATE_STATE/updater.conf.new"
  chown root:"$SERVICE_USER" "$UPDATE_STATE/updater.conf.new"
  chmod 640 "$UPDATE_STATE/updater.conf.new"
  mv -f "$UPDATE_STATE/updater.conf.new" "$UPDATE_STATE/updater.conf"

  # Written beside it and moved into place, so a copy of the updater that is
  # running right now (it runs this script) keeps reading its own file
  {
    printf '#!/bin/sh\n'
    printf "REPO='%s'\nOPT='%s'\nREQUEST='%s'\nSTATE='%s'\nSERVICE_USER='%s'\nRELEASE_KEYS='%s'\n" \
      "$REPO" "$OPT" "$UPDATE_REQUEST" "$UPDATE_STATE" "$SERVICE_USER" "$RELEASE_KEYS"
    cat <<'UPDATER'
# Upgrades MailService to the latest release, or to the one named with
# --version vX.Y.Z (or MAILSERVICE_VERSION=vX.Y.Z). It downloads that
# release's SHA256SUMS and checks its signature against RELEASE_KEYS above,
# the release keys this server already trusts (never ones that come with the
# download), then checks the release's install.sh against it and runs it.
# install.sh verifies the build the same way, backs up mail.db and the
# config, restarts maild and puts the previous version back if the new one
# doesn't answer /health.
#
# With --from-dashboard (run by mailservice-update.path) it installs the
# release an admin asked for in the dashboard. maild runs unprivileged and
# only writes a version number into $REQUEST; that number is all this
# trusts, and only a release newer than the installed one, from $REPO, is
# installed. What happened goes to $STATE for the dashboard to show.
set -eu
umask 027

say() { printf '==> %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

is_version() { printf '%s\n' "$1" | grep -Eqx 'v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}'; }

installed() {
  if [ -L "$OPT/current" ]; then basename "$(readlink "$OPT/current")"; fi
}

latest() {
  url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest") ||
    die "can't reach GitHub to find the latest release"
  echo "${url##*/}"
}

# Downloads the installer of release $1, checks it and runs it
upgrade_to() {
  version=$1
  is_version "$version" || die "not a release version: $version"
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  base="https://github.com/$REPO/releases/download/$version"
  say "Downloading the installer of MailService $version"
  curl -fsSL -o "$work/SHA256SUMS" "$base/SHA256SUMS" || die "no SHA256SUMS in release $version"
  curl -fsSL -o "$work/SHA256SUMS.sig" "$base/SHA256SUMS.sig" ||
    die "release $version isn't signed (no SHA256SUMS.sig); not installing"
  verify_signature "$work" ||
    die "the signature of release $version doesn't match the MailService release key; not installing"
  say "Release $version is signed with the MailService release key"
  curl -fsSL -o "$work/install.sh" "$base/install.sh" || die "no install.sh in release $version"
  (cd "$work" && grep ' install.sh$' SHA256SUMS | sha256sum --check --status) ||
    die "checksum mismatch for the installer of $version; not installing"
  MAILSERVICE_REPO="$REPO" MAILSERVICE_VERSION="$version" MAILSERVICE_RELEASE_DIR="$work" sh "$work/install.sh"
}

# Checks $1/SHA256SUMS against its signature $1/SHA256SUMS.sig, with the
# keys in RELEASE_KEYS only
verify_signature() {
  command -v ssh-keygen >/dev/null 2>&1 || die "ssh-keygen is required to check release signatures (install openssh-client)"
  printf '%s\n' "$RELEASE_KEYS" | while IFS= read -r key; do
    if [ -n "$key" ]; then
      printf 'mailservice-release namespaces="mailservice-release" %s\n' "$key"
    fi
  done >"$1/allowed_signers"
  ssh-keygen -Y verify -f "$1/allowed_signers" -I mailservice-release -n mailservice-release \
    -s "$1/SHA256SUMS.sig" <"$1/SHA256SUMS" >/dev/null 2>&1
}

# Writes the dashboard's view of the job: its state and a message
record() {
  {
    printf 'state=%s\n' "$1"
    printf 'from=%s\n' "$from"
    printf 'to=%s\n' "$want"
    printf 'started=%s\n' "$started"
    if [ "$1" != running ]; then printf 'finished=%s\n' "$(date +%s)"; fi
    printf 'message=%s\n' "$2"
  } >"$STATE/status.new"
  chgrp "$SERVICE_USER" "$STATE/status.new"
  chmod 640 "$STATE/status.new"
  mv -f "$STATE/status.new" "$STATE/status"
}

from_dashboard() {
  if [ ! -e "$REQUEST" ] && [ ! -L "$REQUEST" ]; then
    exit 0
  fi
  # Only a plain file, and only its first line; a link is never followed
  want=""
  if [ -f "$REQUEST" ] && [ ! -L "$REQUEST" ]; then
    want=$(head -c 64 "$REQUEST" | head -n 1 | tr -d ' \t\r')
  fi
  rm -f "$REQUEST"
  from=$(installed)
  started=$(date +%s)

  if ! is_version "$want"; then
    want=""
    record failed "The update request didn't name a release version"
    exit 0
  fi
  if [ -n "$lock_busy" ]; then
    record failed "Another update was already running on the server; try again when it's done"
    exit 0
  fi
  newest=$(printf '%s\n%s\n' "$from" "$want" | sort -V | tail -n 1)
  if [ "$want" = "$from" ] || [ "$newest" != "$want" ]; then
    record failed "$want isn't newer than the installed $from"
    exit 0
  fi

  record running "Installing $want"
  log="$STATE/last.log"
  if (upgrade_to "$want") >"$log" 2>&1; then
    result=succeeded
    message="Updated to $want"
  else
    result=failed
    message=$(grep '^error: ' "$log" | tail -n 1 | cut -c 8-300)
    message=${message:-"The installer stopped; see the log below"}
  fi
  chgrp "$SERVICE_USER" "$log"
  chmod 640 "$log"
  record "$result" "$message"
  exit 0
}

[ "$(id -u)" -eq 0 ] || die "run as root: sudo mailservice-update"

# One update at a time, whoever started it
lock_busy=""
exec 9>"$STATE/lock"
if command -v flock >/dev/null 2>&1 && ! flock -n 9; then
  lock_busy=1
fi

version="${MAILSERVICE_VERSION:-latest}"
while [ $# -gt 0 ]; do
  case "$1" in
    --from-dashboard) from_dashboard ;;
    --version) [ $# -ge 2 ] || die "--version needs a value, e.g. --version v1.2.0"; version="$2"; shift 2 ;;
    --version=*) version="${1#--version=}"; shift ;;
    -h|--help) sed -n '8,21p' "$0"; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done

[ -z "$lock_busy" ] || die "another update is running"
if [ "$version" = latest ]; then
  version=$(latest)
fi
upgrade_to "$version"
UPDATER
  } >"$UPDATER.new"
  chmod 755 "$UPDATER.new"
  mv -f "$UPDATER.new" "$UPDATER"

  cat >/etc/systemd/system/mailservice-update.service <<EOF
[Unit]
Description=Install the MailService update asked for in the dashboard

[Service]
Type=oneshot
ExecStart=$UPDATER --from-dashboard
TimeoutStartSec=15min
EOF
  cat >/etc/systemd/system/mailservice-update.path <<EOF
[Unit]
Description=Watch for MailService updates asked for in the dashboard

[Path]
PathExists=$UPDATE_REQUEST

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now mailservice-update.path >/dev/null 2>&1 ||
    warn "couldn't start mailservice-update.path; the dashboard can't install updates until it runs"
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
