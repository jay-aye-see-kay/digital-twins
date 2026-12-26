#!/usr/bin/env bash
# Capture: what npm's public registry and its downloads API answer nobody
# (docs/public-npm.md). GETs with no credential, each saved after redact.jq and
# public-npm.jq, which takes people out. Like public.sh it is a tool, not a fixed
# list. npm's client is never run: it sends more than is counted here.
#
#   PUBLIC_NPM_GO=YES PUBLIC_RAW=<directory> scripts/capture/public-npm.sh <run> <step>...
#
# A step is a path of registry.npmjs.org ("/semver/latest"), one of
# api.npmjs.org ("api:/downloads/point/last-day/semver"), "note: words", or
# "accept: ..." or "header: Name: value", which are for the next request alone.
# "accept: none" can't be had: curl's */* is sent when nothing is said.
#
# <run> names the directory under captures/; a later call adds to it. It refuses
# more than 80 requests in a run, and stops at the first sign of a limit.
# PUBLIC_RAW, outside the repository, keeps the whole bodies and who is which
# number. Delete it afterwards.
set -euo pipefail
here=$(dirname "$0")
[ "${PUBLIC_NPM_GO:-}" = YES ] || {
  echo "this calls npm. To run it: PUBLIC_NPM_GO=YES $0 <run> <step>..." >&2
  exit 2
}
while IFS= read -r name; do unset "$name"; done < <(env | sed -n 's/=.*//p' | grep -iE '^npm_config_|^(npm|node|gh|github)_.*token$' || true)
. "$here/lib.sh"
curl() { command curl -q "$@"; } # no ~/.curlrc, which could hold a credential
export CAPTURE_REDACT_EMAILS=1
API_VERSION= # GitHub's header
MAX=80 PAUSE=${PUBLIC_PAUSE:-2}
REGISTRY=https://registry.npmjs.org DOWNLOADS_API=https://api.npmjs.org
[ -z "${CAPTURE_TWIN:-}" ] || REGISTRY=$CAPTURE_TWIN DOWNLOADS_API=$CAPTURE_TWIN

[[ ${1:-} =~ ^[0-9]{8}T[0-9]{6}Z-npm-public$ ]] || {
  echo "a run is named <UTC time>-npm-public, not ${1:-nothing}" >&2
  exit 2
}
CAPTURE_DIR=$CAPTURE_ROOT/$1
shift
mkdir -p "$CAPTURE_DIR" "${PUBLIC_RAW:?a directory outside the repository}"
exec 9>"$PUBLIC_RAW/lock" # two at once would share numbers, the count and the pace
flock -n 9 || {
  echo "another run is asking" >&2
  exit 2
}
CAPTURE_TMP=$(mktemp -d)
trap '_capture_cleanup' EXIT
# A number is taken only by a file that was written, so the files are the count.
CAPTURE_SEQ=$(find "$CAPTURE_DIR" -name '[0-9]*.json' | wc -l)
PEOPLE=$PUBLIC_RAW/people.json
[ -f "$PEOPLE" ] || echo '{}' >"$PEOPLE"

ask() { # <path, or api:path>
  local sent kept raw origin=$REGISTRY path=$1 status
  [[ $path != api:* ]] || origin=$DOWNLOADS_API path=${path#api:}
  kept=$(find "$CAPTURE_DIR" -name '[0-9]*-anon-GET*.json' | wc -l)
  sent=$(find "$PUBLIC_RAW" -name '[0-9]*-anon-GET*.json' | wc -l) # one that couldn't be reduced was sent too
  [ "$sent" -ge "$kept" ] || sent=$kept
  [ "$sent" -lt "$MAX" ] || {
    echo "$sent requests sent already: no more" >&2
    exit 1
  }
  [[ $path =~ ^/[A-Za-z0-9/._~%?=\&+:,@^-]*$ ]] || {
    echo "not a path: $path" >&2
    exit 2
  }
  sleep "$PAUSE"
  _next "anon-GET-$1"
  raw=$PUBLIC_RAW/$(basename "$CAPTURE_FILE")
  ACCEPT=${accept:-*/*} HEADER=$header _exchange "$raw" anon GET "$origin$path"
  accept='' header=''
  jq --slurpfile had "$PEOPLE" -L "$here" 'include "public-npm"; people($had[0])' "$raw" >"$PEOPLE.new"
  mv "$PEOPLE.new" "$PEOPLE"
  jq --slurpfile people "$PEOPLE" -L "$here" 'include "public-npm"; reduced($people[0])' "$raw" >"$CAPTURE_TMP/reduced"
  mv "$CAPTURE_TMP/reduced" "$CAPTURE_FILE"
  status=$(jq .response.status "$raw")
  echo "$status $(basename "$raw") (request $((sent + 1)), $(stat -c %s "$raw") bytes)"
  # 1015 is the code of Cloudflare's own refusal, which is in front of both.
  case $status in 429 | 503) limited "$status" ;; esac
  ! jq -e '(.response.headers | any(.[0] == "retry-after" or .[0] == "cf-mitigated"))
    or (.response.status == 403 and (.response.body | tostring | test("cloudflare|1015|rate.?limit|blocked"; "i")))' "$raw" >/dev/null ||
    limited "$status"
}

limited() {
  echo "a limit or a block ($1): stopping" >&2
  exit 1
}

accept='' header=''
for step in "$@"; do
  case $step in
  'note: '*) note "${step#note: }" ;;
  'accept: '*) accept=${step#accept: } ;;
  'header: '*)
    header=${step#header: }
    [[ $header =~ ^(If-None-Match|If-Modified-Since):\  ]] || {
      echo "only a condition is sent, not $header" >&2
      exit 2
    }
    ;;
  *) ask "$step" ;;
  esac
done
