#!/usr/bin/env bash
# Draws the favicon's PNG and ICO copies in frontend/public from the SVG mark
# in frontend/lib/brand.ts (faviconSVG). Run it after changing the mark or
# NEXT_PUBLIC_APP_NAME's initial. Needs Node, rsvg-convert and ImageMagick.
#
#   scripts/favicons.sh            # initial from NEXT_PUBLIC_APP_NAME, else M
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="$root/frontend/public"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

initial="$(printf '%s' "${NEXT_PUBLIC_APP_NAME:-MailService}" | cut -c1 | tr '[:lower:]' '[:upper:]')"

# Same mark as faviconSVG in frontend/lib/brand.ts, in its light-mode colours:
# a PNG or ICO can't switch with the theme, and the dark square reads on both
# light and dark tab bars
cat >"$tmp/mark.svg" <<EOF
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">
<rect fill="#171717" width="32" height="32" rx="7"/>
<text fill="#fafafa" x="16" y="16.5" text-anchor="middle" dominant-baseline="central"
 font-family="Helvetica,Arial,sans-serif" font-size="19" font-weight="700">${initial}</text>
</svg>
EOF

mkdir -p "$out"
for size in 16 32 48 180; do
  rsvg-convert -w "$size" -h "$size" "$tmp/mark.svg" -o "$tmp/$size.png"
done

cp "$tmp/180.png" "$out/apple-touch-icon.png"
magick "$tmp/16.png" "$tmp/32.png" "$tmp/48.png" "$out/favicon.ico"
echo "==> Wrote favicon.ico and apple-touch-icon.png to $out"
