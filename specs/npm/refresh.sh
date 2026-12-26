#!/usr/bin/env bash
# Check or refresh the copy of npm's description of its registry's API, reproducibly.
#
#   refresh.sh               verify the committed npm.json (offline)
#   refresh.sh diff [PAGE]   say what npm's page has changed since the pin, and change nothing:
#                            exit 0 if nothing, 1 if something
#   refresh.sh update [PAGE] the same, and copy it and move the pins: then bring ours.yaml in
#                            line (the tests of internal/npm/spec name what is behind)
#
# The description is only to be had inside the page, as the state its viewer (Redoc) starts
# from. PAGE is a page saved before, to use in place of the one there is now.
#
# One public page is downloaded, with no credential. Nothing is asked of npm's registry.
set -euo pipefail
cd "$(dirname "$0")"
. ./pins.env

PAGE=https://api-docs.npmjs.com/

sha() { shasum -a 256 "$1" | cut -d' ' -f1; }

# The description in a page, but for npm's logo: that is a trademark, and no part of an API.
extract() {
  sed -n 's/^ *const __redoc_state = //p' "$1" | sed 's/; *$//' | jq '.spec.data | del(.info["x-logo"])'
}

# A line for each value and where it is, so a diff says what changed and not only that
# something did.
flat() {
  jq -r 'paths(scalars, (arrays, objects | select(length == 0))) as $p | ($p | map(tostring) | join(" > ")) + " = " + (getpath($p) | tojson)' "$1" | LC_ALL=C sort
}

operations() {
  jq -r '.paths | to_entries[] | .key as $p | .value | to_entries[] | select(.key != "parameters") | (.key | ascii_upcase) + " " + $p' "$1" | LC_ALL=C sort
}

# changes OLD NEW: what is in one and not in the other. Nothing printed is no change.
changes() {
  diff <(operations "$1") <(operations "$2") | sed -n 's/^</operation gone:/p; s/^>/operation new: /p' || true
  diff <(flat "$1") <(flat "$2") | sed -n 's/^</  was/p; s/^>/  is /p' || true
}

case "${1:-verify}" in
verify)
  [ "$(sha npm.json)" = "$NPM_JSON_SHA256" ] || {
    echo "checksum mismatch: specs/npm/npm.json" >&2
    exit 1
  }
  echo "ok: npm's description of its registry's API, of the page $PAGE_SHA256, verified"
  ;;
diff | update)
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  if [ -n "${2:-}" ]; then
    cp "$2" "$tmp/page.html"
  else
    curl -fsS --proto '=https' -o "$tmp/page.html" "$PAGE"
  fi
  extract "$tmp/page.html" >"$tmp/npm.json"
  jq -e '.openapi and .paths' "$tmp/npm.json" >/dev/null || {
    echo "no description found in the page: its viewer may have changed (extract, in this script)" >&2
    exit 2
  }
  license=$(jq -r '.info.license | "\(.name) \(.url)"' "$tmp/npm.json")
  [ "$license" = "$LICENSE_SAID" ] || {
    echo "the description's license is now \"$license\", and was \"$LICENSE_SAID\": read it before copying anything" >&2
    exit 2
  }
  changes npm.json "$tmp/npm.json" >"$tmp/changes"
  if [ -s "$tmp/changes" ]; then cat "$tmp/changes"; else echo "the description is as pinned"; fi
  if [ "$1" = update ]; then
    cp "$tmp/npm.json" npm.json
    sed -i.bak \
      -e "s/^# Pinned [0-9-]*\./# Pinned $(date -u +%F)./" \
      -e "s/^PAGE_SHA256=.*/PAGE_SHA256=$(sha "$tmp/page.html")/" \
      -e "s/^NPM_JSON_SHA256=.*/NPM_JSON_SHA256=$(sha npm.json)/" pins.env
    rm -f pins.env.bak
    echo "updated: npm.json and pins.env"
  elif [ -s "$tmp/changes" ]; then
    exit 1
  fi
  ;;
*)
  echo "usage: $0 [verify|diff [PAGE]|update [PAGE]]" >&2
  exit 2
  ;;
esac
