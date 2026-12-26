#!/usr/bin/env bash
# Check or refresh the copies of Buildkite's documentation, reproducibly.
#
#   refresh.sh          verify the committed pages and GraphQL schema (offline)
#   refresh.sh update   copy the latest ones and move the pins: review the diff of pages/,
#                       then bring rest.yaml in line with it (its tests name what is behind)
#
# Public, unauthenticated downloads only. No tokens, and nothing from Buildkite's API.
set -euo pipefail
cd "$(dirname "$0")"
. ./pins.env

REPO=https://github.com/buildkite/docs.git

sha() { shasum -a 256 "$1" | cut -d' ' -f1; }

# The pages' names and contents, in one checksum.
pages_sha() {
  find pages -type f | LC_ALL=C sort | while read -r f; do echo "$(sha "$f") $f"; done | shasum -a 256 | cut -d' ' -f1
}

check() { # what got want
  [ "$2" = "$3" ] || {
    echo "checksum mismatch: specs/buildkite/$1" >&2
    exit 1
  }
}

case "${1:-verify}" in
verify)
  check pages "$(pages_sha)" "$PAGES_SHA256"
  check schema.graphql "$(sha schema.graphql)" "$GRAPHQL_SHA256"
  echo "ok: Buildkite's REST pages and GraphQL schema at $DOCS_COMMIT verified"
  ;;
update)
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  git clone --quiet --depth 1 --filter=blob:none --sparse "$REPO" "$tmp"
  git -C "$tmp" sparse-checkout set --no-cone /LICENSE.md /pages/apis/rest_api.md /pages/apis/rest_api/ /data/graphql/schema.graphql
  rm -rf pages
  mkdir -p pages/apis
  cp -R "$tmp/pages/apis/rest_api.md" "$tmp/pages/apis/rest_api" pages/apis/
  cp "$tmp/data/graphql/schema.graphql" schema.graphql
  cp "$tmp/LICENSE.md" LICENSE
  sed -i.bak \
    -e "s/^# Pinned [0-9-]*\./# Pinned $(date -u +%F)./" \
    -e "s/^DOCS_COMMIT=.*/DOCS_COMMIT=$(git -C "$tmp" rev-parse HEAD)/" \
    -e "s/^PAGES_SHA256=.*/PAGES_SHA256=$(pages_sha)/" \
    -e "s/^GRAPHQL_SHA256=.*/GRAPHQL_SHA256=$(sha schema.graphql)/" pins.env
  rm -f pins.env.bak
  echo "updated: buildkite/docs at $(sed -n 's/^DOCS_COMMIT=//p' pins.env)"
  ;;
*)
  echo "usage: $0 [verify|update]" >&2
  exit 2
  ;;
esac
