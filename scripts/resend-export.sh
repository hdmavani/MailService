#!/bin/sh
# Downloads the mail Resend received for one address, as the original .eml
# files (attachments included), ready for import-eml.
#
#   RESEND_API_KEY=re_... scripts/resend-export.sh info@example.com ./resend-export
#
# Files land in <out-dir>/<address>/<resend-id>.eml. Files already there are
# skipped, so it can be run again to pick up the rest. Resend keeps received
# mail only for your plan's retention window; older mail can't be fetched.
#
# Needs curl and jq. The key is passed to curl on stdin, never on its
# command line, so it doesn't show in the process list.
set -eu

API=https://api.resend.com

if [ $# -ne 2 ]; then
	echo "usage: RESEND_API_KEY=re_... $0 <address> <out-dir>" >&2
	exit 2
fi
if [ -z "${RESEND_API_KEY:-}" ]; then
	echo "RESEND_API_KEY is not set" >&2
	exit 2
fi
for tool in curl jq; do
	command -v "$tool" >/dev/null 2>&1 || { echo "$tool is required" >&2; exit 2; }
done

address=$1
dir=$2/$address
mkdir -p "$dir"

# resend GET <path?query>: authenticated API call, JSON on stdout
resend() {
	printf 'header = "Authorization: Bearer %s"\n' "$RESEND_API_KEY" |
		curl -fsS --retry 3 --retry-delay 2 -K - "$API$1"
}

# Resend matches `to` exactly and case-sensitively, so give the address as
# it appears in the messages
query="to=$(printf %s "$address" | jq -sRr @uri)&limit=100"
after=""
fetched=0
skipped=0
missing=0

while :; do
	page=$(resend "/emails/receiving?$query${after:+&after=$after}")
	for id in $(printf %s "$page" | jq -r '.data[].id'); do
		out=$dir/$id.eml
		if [ -s "$out" ]; then
			skipped=$((skipped + 1))
			continue
		fi
		# The raw link is signed and short-lived: fetch it right before use
		url=$(resend "/emails/receiving/$id" | jq -r '.raw.download_url // empty')
		if [ -z "$url" ]; then
			echo "no raw file for $id" >&2
			missing=$((missing + 1))
			continue
		fi
		curl -fsS --retry 3 -o "$out.part" "$url"
		mv "$out.part" "$out"
		fetched=$((fetched + 1))
		echo "saved $out"
		sleep 0.3 # stay under Resend's rate limit
	done
	[ "$(printf %s "$page" | jq -r '.has_more')" = true ] || break
	after=$(printf %s "$page" | jq -r '.data[-1].id')
	[ -n "$after" ] && [ "$after" != null ] || break
done

echo "downloaded $fetched, already there $skipped, without raw file $missing → $dir"
