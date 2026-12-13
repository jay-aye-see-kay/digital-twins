#!/usr/bin/env bash
# Fetch or refresh GitHub's published specs, reproducibly.
#
#   refresh.sh          fetch the pinned REST descriptions (one per API version) and verify all specs
#   refresh.sh update   move the pins to the latest published versions (review the diff)
#
# Public, unauthenticated downloads only. No tokens.
set -euo pipefail
cd "$(dirname "$0")"
. ./pins.env

# REST API versions served by the twin (docs/domain.md, "REST API versions").
REST_VERSIONS="2022-11-28 2026-03-10"
GRAPHQL_FILE=schema.docs.graphql
GRAPHQL_URL=https://docs.github.com/public/fpt/schema.docs.graphql
GEMOJI_FILE=../../internal/emoji/gemoji.json

gemoji() { # commit: gemoji's table cut down to each emoji and its aliases
  curl -fsSL "https://raw.githubusercontent.com/github/gemoji/$1/db/emoji.json" |
    jq -c '[.[] | {emoji, aliases}]' >"$GEMOJI_FILE.tmp"
  mv "$GEMOJI_FILE.tmp" "$GEMOJI_FILE"
}

sha() { shasum -a 256 "$1" | cut -d' ' -f1; }

rest_file() { echo "api.github.com.$1.json"; }

rest_url() { # commit version
  echo "https://raw.githubusercontent.com/github/rest-api-description/$1/descriptions/api.github.com/$(rest_file "$2")"
}

pin_var() { echo "REST_SHA256_$(echo "$1" | tr - _)"; }

fetch() { # url file
  curl -fsSL -o "$2.tmp" "$1"
  mv "$2.tmp" "$2"
}

check() { # file expected
  [ "$(sha "$1")" = "$2" ] || {
    echo "checksum mismatch: $1" >&2
    exit 1
  }
}

case "${1:-fetch}" in
fetch)
  for v in $REST_VERSIONS; do
    f=$(rest_file "$v")
    want=$(eval echo "\$$(pin_var "$v")")
    if [ ! -f "$f" ] || [ "$(sha "$f")" != "$want" ]; then
      fetch "$(rest_url "$REST_COMMIT" "$v")" "$f"
    fi
    check "$f" "$want"
  done
  check "$GRAPHQL_FILE" "$GRAPHQL_SHA256"
  check "$GEMOJI_FILE" "$GEMOJI_SHA256"
  echo "ok: REST ($REST_VERSIONS) at $REST_COMMIT, GraphQL schema and gemoji ($GEMOJI_COMMIT) verified"
  ;;
update)
  commit=$(curl -fsSL "https://api.github.com/repos/github/rest-api-description/commits?per_page=1" |
    sed -n 's/^    "sha": "\([0-9a-f]\{40\}\)".*/\1/p' | head -n1)
  [ -n "$commit" ] || {
    echo "could not read the latest commit" >&2
    exit 1
  }
  edits=(-e "s/^REST_COMMIT=.*/REST_COMMIT=$commit/")
  for v in $REST_VERSIONS; do
    f=$(rest_file "$v")
    fetch "$(rest_url "$commit" "$v")" "$f"
    edits+=(-e "s/^$(pin_var "$v")=.*/$(pin_var "$v")=$(sha "$f")/")
  done
  fetch "$GRAPHQL_URL" "$GRAPHQL_FILE"
  gemoji_commit=$(git ls-remote https://github.com/github/gemoji refs/heads/master | cut -f1)
  [ -n "$gemoji_commit" ] || {
    echo "could not read gemoji's latest commit" >&2
    exit 1
  }
  gemoji "$gemoji_commit"
  edits+=(-e "s/^GEMOJI_COMMIT=.*/GEMOJI_COMMIT=$gemoji_commit/" -e "s/^GEMOJI_SHA256=.*/GEMOJI_SHA256=$(sha "$GEMOJI_FILE")/")
  today=$(date -u +%F)
  sed -i.bak "${edits[@]}" \
    -e "s/^GRAPHQL_SHA256=.*/GRAPHQL_SHA256=$(sha "$GRAPHQL_FILE")/" \
    -e "s/^# Pinned [0-9-]*\./# Pinned $today./" pins.env
  rm -f pins.env.bak
  echo "updated pins.env: REST at $commit"
  ;;
*)
  echo "usage: $0 [fetch|update]" >&2
  exit 2
  ;;
esac
