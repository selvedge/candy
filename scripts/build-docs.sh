#!/usr/bin/env bash
# Renders docs/specification.md to docs/specification.pdf.
# Needs Node (for npx marked) and Google Chrome or Chromium.
set -euo pipefail
cd "$(dirname "$0")/.."

chrome="${CHROME:-}"
if [[ -z "$chrome" ]]; then
    for c in "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" google-chrome chromium chromium-browser; do
        if command -v "$c" >/dev/null 2>&1 || [[ -x "$c" ]]; then chrome="$c"; break; fi
    done
fi
[[ -n "$chrome" ]] || { echo "Chrome or Chromium not found; set CHROME=/path/to/chrome" >&2; exit 1; }

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
title="$(head -1 docs/specification.md | sed 's/^# //')"
npx -y marked@15 --gfm -i docs/specification.md -o "$tmp/body.html"
{
    printf '<!doctype html><html><head><meta charset="utf-8"><title>%s</title><style>\n' "$title"
    cat docs/build/spec.css
    printf '</style></head><body>\n'
    cat "$tmp/body.html"
    printf '</body></html>\n'
} > "$tmp/spec.html"
"$chrome" --headless=new --disable-gpu --no-pdf-header-footer \
    --print-to-pdf="$PWD/docs/specification.pdf" "file://$tmp/spec.html" 2>/dev/null
echo "wrote docs/specification.pdf"
