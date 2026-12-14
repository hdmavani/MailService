#!/usr/bin/env bash
# Publishes a signed MailService release. Run it on the maintainer's computer,
# the only place the release key is kept:
#
#   scripts/release.sh v1.3.0
#
# 1. Tags origin/main as the version and pushes the tag (skipped when the tag
#    is already on GitHub). .github/workflows/release.yml then builds the
#    release and leaves it as a draft, which no server sees.
# 2. Waits for that draft, checks that its install.sh is exactly
#    scripts/install.sh at the tag and that SHA256SUMS covers every file.
# 3. Signs SHA256SUMS with the release key (ssh-keygen -Y sign), checks the
#    signature with the public keys in the tag's install.sh, uploads
#    SHA256SUMS.sig and publishes the release.
#
# Servers install only releases whose SHA256SUMS.sig checks out with the keys
# in their install.sh, so a release nobody signed here is never installed.
# Running it again for the same version picks up where it stopped.
#
# Needs git, gh (signed in to GitHub), ssh-keygen and shasum, all on macOS
# except gh. The key is ~/.ssh/mailservice-release, or MAILSERVICE_RELEASE_KEY.
# Make one once with:
#   ssh-keygen -t ed25519 -C mailservice-release -f ~/.ssh/mailservice-release
# and put its .pub line into RELEASE_KEYS in scripts/install.sh.
set -euo pipefail

REPO="${MAILSERVICE_REPO:-hdmavani/MailService}"
KEY="${MAILSERVICE_RELEASE_KEY:-$HOME/.ssh/mailservice-release}"
NAMESPACE=mailservice-release
WAIT_MINUTES="${MAILSERVICE_RELEASE_WAIT:-60}"

say() { printf '==> %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

[ $# -eq 1 ] || die "usage: scripts/release.sh vX.Y.Z"
TAG=$1
[[ "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || die "not a release version: $TAG"

for tool in git gh ssh-keygen shasum; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done
[ -f "$KEY" ] || die "no release key at $KEY (see the top of this script)"
gh auth status >/dev/null 2>&1 || die "gh isn't signed in to GitHub: run gh auth login"

cd "$(git rev-parse --show-toplevel)"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The public keys a release's install.sh trusts, as an allowed-signers file
signers_at() {
  git show "$1:scripts/install.sh" |
    awk "/^RELEASE_KEYS='/,/'\$/" | sed -e "s/^RELEASE_KEYS='//" -e "s/'\$//" |
    while IFS= read -r k; do
      if [ -n "$k" ]; then printf '%s namespaces="%s" %s\n' "$NAMESPACE" "$NAMESPACE" "$k"; fi
    done
}

# --- 1. Tag ------------------------------------------------------------------

git fetch -q origin main
git fetch -q origin "refs/tags/$TAG:refs/tags/$TAG" 2>/dev/null || true
if git ls-remote --exit-code --tags origin "refs/tags/$TAG" >/dev/null 2>&1; then
  say "Tag $TAG is already on GitHub ($(git rev-parse --short "$TAG^{commit}"))"
else
  git rev-parse -q --verify "refs/tags/$TAG" >/dev/null && die "tag $TAG exists here but not on GitHub; delete it (git tag -d $TAG) or push it"
  say "Tagging origin/main ($(git rev-parse --short origin/main)) as $TAG"
  git tag -a "$TAG" -m "MailService $TAG" origin/main
  git push -q origin "refs/tags/$TAG"
fi

# The key must be one this release's install.sh trusts, or servers refuse it
signers_at "$TAG" >"$work/allowed_signers"
[ -s "$work/allowed_signers" ] || die "scripts/install.sh at $TAG has no RELEASE_KEYS"
pub=$(ssh-keygen -y -f "$KEY" | awk '{print $1" "$2}')
grep -qF "$pub" "$work/allowed_signers" ||
  die "the key $KEY isn't in RELEASE_KEYS of scripts/install.sh at $TAG; servers would refuse the release"

# --- 2. Wait for the build and check it ---------------------------------------

say "Waiting for the release build (Actions: https://github.com/$REPO/actions)"
deadline=$(( $(date +%s) + WAIT_MINUTES * 60 ))
while :; do
  assets=$(gh release view "$TAG" -R "$REPO" --json assets --jq '.assets[].name' 2>/dev/null || true)
  ready=1
  for need in SHA256SUMS install.sh "mailservice-$TAG-linux-amd64.tar.gz" "mailservice-$TAG-linux-arm64.tar.gz"; do
    printf '%s\n' "$assets" | grep -qxF "$need" || ready=""
  done
  if [ -n "$ready" ]; then break; fi
  [ "$(date +%s)" -lt "$deadline" ] || die "release $TAG isn't complete after $WAIT_MINUTES minutes; check the Release workflow"
  sleep 30
done
# Let uploads still under way finish, then take the final list
sleep 20
assets=$(gh release view "$TAG" -R "$REPO" --json assets --jq '.assets[].name')

gh release download "$TAG" -R "$REPO" -D "$work" -p SHA256SUMS -p install.sh
say "SHA256SUMS of $TAG:"
sed 's/^/    /' "$work/SHA256SUMS"

# The installer root runs on every server must be the one in git at the tag
want=$(git show "$TAG:scripts/install.sh" | shasum -a 256 | awk '{print $1}')
got=$(shasum -a 256 "$work/install.sh" | awk '{print $1}')
[ "$want" = "$got" ] || die "the release's install.sh isn't scripts/install.sh at $TAG; not signing"
grep -qx "$want  install.sh" "$work/SHA256SUMS" || die "SHA256SUMS doesn't list this install.sh; not signing"

# Every file of the release must be covered, and the builds servers fetch there
while IFS= read -r a; do
  case "$a" in SHA256SUMS|SHA256SUMS.sig|"") continue ;; esac
  awk '{print $2}' "$work/SHA256SUMS" | grep -qxF "$a" || die "$a is in the release but not in SHA256SUMS; not signing"
done <<<"$assets"
for arch in amd64 arm64; do
  grep -q "  mailservice-$TAG-linux-$arch.tar.gz\$" "$work/SHA256SUMS" || die "SHA256SUMS lists no linux-$arch build; not signing"
done

# --- 3. Sign and publish ----------------------------------------------------------

say "Signing SHA256SUMS with $KEY"
ssh-keygen -q -Y sign -f "$KEY" -n "$NAMESPACE" "$work/SHA256SUMS"
ssh-keygen -Y verify -f "$work/allowed_signers" -I "$NAMESPACE" -n "$NAMESPACE" \
  -s "$work/SHA256SUMS.sig" <"$work/SHA256SUMS" >/dev/null ||
  die "the new signature doesn't verify; not uploading"

gh release upload "$TAG" -R "$REPO" --clobber "$work/SHA256SUMS.sig"
if [ "$(gh release view "$TAG" -R "$REPO" --json isDraft --jq .isDraft)" = true ]; then
  gh release edit "$TAG" -R "$REPO" --draft=false >/dev/null
fi
say "Published $TAG, signed: https://github.com/$REPO/releases/tag/$TAG"
