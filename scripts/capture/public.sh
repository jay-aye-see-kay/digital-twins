#!/usr/bin/env bash
# Capture: what public repositories show of CI (docs/public-ci.md), as nobody.
# GETs of api.github.com with no credential, each saved after redact.jq and
# public.jq, which takes people out. It is a tool, not a fixed list: what is
# worth asking next depends on the last answer.
#
#   PUBLIC_GO=YES scripts/capture/public.sh <run> <"note: words" or path>...
#
# <run> names the directory under captures/; a later call adds to it. It refuses
# more than 60 requests in a run, and stops when a limit is near or is named.
# PUBLIC_RAW=<a directory outside the repository> keeps the whole bodies there
# while the answers are read. Delete it afterwards.
set -euo pipefail
here=$(dirname "$0")
[ "${PUBLIC_GO:-}" = YES ] || {
  echo "this calls GitHub. To run it: PUBLIC_GO=YES $0 <run> <path>..." >&2
  exit 2
}
unset GITHUB_TOKEN GH_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN
. "$here/lib.sh"
export CAPTURE_REDACT_EMAILS=1
MAX=60 PAUSE=${PUBLIC_PAUSE:-2} FLOOR=3

[[ ${1:-} =~ ^[0-9]{8}T[0-9]{6}Z-public-[a-z0-9-]+$ ]] || {
  echo "a run is named <UTC time>-public-<words>, not ${1:-nothing}" >&2
  exit 2
}
CAPTURE_DIR=$CAPTURE_ROOT/$1
shift
mkdir -p "$CAPTURE_DIR"
CAPTURE_TMP=$(mktemp -d)
trap '_capture_cleanup' EXIT
# A number is taken only by a file that was written, so the files are the count.
CAPTURE_SEQ=$(find "$CAPTURE_DIR" -name '[0-9]*.json' | wc -l)
PEOPLE=${PUBLIC_RAW:?a directory outside the repository}/people.json
mkdir -p "$PUBLIC_RAW"
[ -f "$PEOPLE" ] || echo '{}' >"$PEOPLE"

ask() { # <path>
  local sent raw left
  sent=$(find "$CAPTURE_DIR" -name '[0-9]*-anon-GET-*.json' | wc -l)
  [ "$sent" -lt "$MAX" ] || {
    echo "$sent requests sent already: no more" >&2
    exit 1
  }
  [[ $1 =~ ^/[A-Za-z0-9/._~%?=\&+:\<\>-]+$ ]] || {
    echo "not a path: $1" >&2
    exit 2
  }
  sleep "$PAUSE"
  _next "anon-GET-$1"
  raw=$PUBLIC_RAW/$(basename "$CAPTURE_FILE")
  _exchange "$raw" anon GET "$API$1"
  # Every account but an App's or an organisation's gets the next number.
  jq --slurpfile had "$PEOPLE" '
    [.. | objects | select(has("login") and has("type")) | select(.type == "User") | .login] | unique
    | reduce .[] as $l ($had[0]; if has($l) then . else .[$l] = (length + 1) end)' "$raw" >"$PEOPLE.new"
  mv "$PEOPLE.new" "$PEOPLE"
  jq --slurpfile people "$PEOPLE" '$people[0] as $users | '"$(cat "$here/public.jq")" "$raw" >"$CAPTURE_TMP/reduced"
  mv "$CAPTURE_TMP/reduced" "$CAPTURE_FILE"
  left=$(jq -r '[.response.headers[] | select(.[0] == "x-ratelimit-remaining") | .[1]][0] // "0"' "$raw")
  echo "$(jq .response.status "$raw") $(basename "$raw") (request $((sent + 1)), $left left)"
  case $(jq .response.status "$raw") in 403 | 429)
    echo "refused: stopping" >&2
    exit 1
    ;;
  esac
  [ "$left" -gt "$FLOOR" ] || {
    echo "near the limit: stopping" >&2
    exit 1
  }
}

for step in "$@"; do
  case $step in
  'note: '*) note "${step#note: }" ;;
  *) ask "$step" ;;
  esac
done
