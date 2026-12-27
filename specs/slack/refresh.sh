#!/usr/bin/env bash
# Check or refresh what the Slack twin's shape is generated from, reproducibly.
#
#   refresh.sh           verify the committed copies and indexes (offline), and the SDK's
#                        samples of the Web API's answers if they have been fetched
#   refresh.sh samples   fetch those samples (46 MB, not committed) at the pinned commit,
#                        into sdk/api/
#   refresh.sh diff      say what Slack's reference pages state otherwise than the indexes
#                        do, and change nothing: exit 0 if nothing, 1 if something
#   refresh.sh update    read the pages again, copy the SDK's files at its newest commit and
#                        move the pins: review the diff, then bring docs/slack.md in line
#
# Three sources (docs/slack.md#where-the-shape-comes-from):
#   - docs.slack.dev's reference pages, as Markdown. All rights reserved, so no page is
#     copied: methods.json, events.json and scopes.json are indexes of the facts in them,
#     made by pages.awk.
#   - github.com/slackapi/java-slack-sdk, MIT (LICENSE.java-slack-sdk): sdk/.
#   - github.com/slackapi/slack-api-specs, MIT (LICENSE.slack-api-specs), archived and
#     of 2021: archive/. Never refreshed: it has stopped changing.
#
# Public, unauthenticated downloads only. No tokens, and nothing from Slack's API.
set -euo pipefail
cd "$(dirname "$0")"
. ./pins.env

DOCS=https://docs.slack.dev
SDK=https://github.com/slackapi/java-slack-sdk.git
ARCHIVE=https://github.com/slackapi/slack-api-specs.git

sha() { shasum -a 256 "$1" | cut -d' ' -f1; }

# The names and contents of a directory's files, in one checksum.
tree_sha() {
  (cd "$1" && find . -type f | LC_ALL=C sort | while read -r f; do echo "$(sha "$f") $f"; done) | shasum -a 256 | cut -d' ' -f1
}

check() { # what got want
  [ "$2" = "$3" ] || {
    echo "checksum mismatch: specs/slack/$1" >&2
    exit 1
  }
}

# One line for each thing, keyed and sorted, so that a diff of an index reads by method.
lines() { # the member that names a thing
  jq -rs --arg key "$1" 'map(select(has($key))) | sort_by(.[$key]) | map("  " + (.[$key] | tojson) + ": " + (del(.[$key], .subtype) | tojson)) | "{\n" + join(",\n") + "\n}"'
}

# pages DIR OUT: the three indexes, from the reference pages saved under DIR.
index() {
  local dir=$1 out=$2 all
  all=$(mktemp)
  find "$dir" -type f -name '*.md' | LC_ALL=C sort | while read -r f; do awk -f pages.awk "$f"; done >"$all"
  # A subtype of a message has a page and no name in it: its name is the page's.
  jq -c 'if .subtype == "event" and (has("event_name") | not) and (.page | test("/events/message/"))
         then . + {message_subtype: (.page | sub(".*/"; ""))} else . end' "$all" >"$all.named"
  lines method_name <"$all.named" >"$out/methods.json"
  lines event_name <"$all.named" >"$out/events.json"
  lines message_subtype <"$all.named" >"$out/message-subtypes.json"
  lines scope_name <"$all.named" >"$out/scopes.json"
  rm -f "$all" "$all.named"
}

# fetch_pages DIR: every page of methods, events and scopes that the site's own index lists.
fetch_pages() {
  curl -fsS --proto '=https' -o "$1/sitemap.md" "$DOCS/llms-sitemap.md"
  grep -o "$DOCS/reference/\(methods\|events\|scopes\)/[^ )]*\.md" "$1/sitemap.md" | LC_ALL=C sort -u >"$1/urls"
  while read -r url; do
    f="$1/pages/${url#"$DOCS"/reference/}"
    mkdir -p "$(dirname "$f")"
    curl -fsS --proto '=https' --retry 3 -o "$f" "$url"
  done <"$1/urls"
}

sdk_at() { # DIR COMMIT PATHS...
  local dir=$1 commit=$2
  shift 2
  git init --quiet "$dir"
  git -C "$dir" remote add origin "$SDK"
  git -C "$dir" sparse-checkout set --no-cone "$@"
  git -C "$dir" fetch --quiet --depth 1 --filter=blob:none origin "$commit"
  git -C "$dir" checkout --quiet FETCH_HEAD
}

verify_committed() {
  check methods.json "$(sha methods.json)" "$METHODS_SHA256"
  check events.json "$(sha events.json)" "$EVENTS_SHA256"
  check message-subtypes.json "$(sha message-subtypes.json)" "$MESSAGE_SUBTYPES_SHA256"
  check scopes.json "$(sha scopes.json)" "$SCOPES_SHA256"
  check sdk/rate_limit_tiers.json "$(sha sdk/rate_limit_tiers.json)" "$SDK_TIERS_SHA256"
  check sdk/events "$(tree_sha sdk/events)" "$SDK_EVENTS_SHA256"
  check sdk/app-backend "$(tree_sha sdk/app-backend)" "$SDK_APP_BACKEND_SHA256"
  check archive "$(tree_sha archive)" "$ARCHIVE_SHA256"
}

case "${1:-verify}" in
verify)
  verify_committed
  if [ -d sdk/api ]; then check sdk/api "$(tree_sha sdk/api)" "$SDK_API_SHA256"; fi
  echo "ok: Slack's indexes of $DOCS_READ, its SDK's samples at $SDK_COMMIT and its archived descriptions verified"
  ;;
samples)
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  sdk_at "$tmp/sdk" "$SDK_COMMIT" /json-logs/samples/api/
  check "the samples fetched" "$(tree_sha "$tmp/sdk/json-logs/samples/api")" "$SDK_API_SHA256"
  rm -rf sdk/api
  cp -R "$tmp/sdk/json-logs/samples/api" sdk/api
  echo "fetched: sdk/api at $SDK_COMMIT"
  ;;
diff | update)
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  mkdir -p "$tmp/pages" "$tmp/index"
  fetch_pages "$tmp"
  index "$tmp/pages" "$tmp/index"
  changed=0
  for f in methods.json events.json message-subtypes.json scopes.json; do
    diff "$f" "$tmp/index/$f" | sed -n "s/^</$f was/p; s/^>/$f is /p" || true
    cmp -s "$f" "$tmp/index/$f" || changed=1
  done
  if [ "$1" = diff ]; then
    [ "$changed" = 0 ] && echo "the pages state what the indexes do"
    exit "$changed"
  fi
  cp "$tmp"/index/*.json .
  git clone --quiet --depth 1 --filter=blob:none --sparse "$SDK" "$tmp/sdk"
  git -C "$tmp/sdk" sparse-checkout set --no-cone /LICENSE /metadata/web-api/ /json-logs/samples/api/ /json-logs/samples/events/ /json-logs/samples/app-backend/
  rm -rf sdk
  mkdir -p sdk
  cp "$tmp/sdk/metadata/web-api/rate_limit_tiers.json" sdk/
  cp -R "$tmp/sdk/json-logs/samples/events" "$tmp/sdk/json-logs/samples/app-backend" sdk/
  cp "$tmp/sdk/LICENSE" LICENSE.java-slack-sdk
  sed -i.bak \
    -e "s/^# Pinned [0-9-]*\./# Pinned $(date -u +%F)./" \
    -e "s/^DOCS_READ=.*/DOCS_READ=$(date -u +%F)/" \
    -e "s/^METHODS_SHA256=.*/METHODS_SHA256=$(sha methods.json)/" \
    -e "s/^EVENTS_SHA256=.*/EVENTS_SHA256=$(sha events.json)/" \
    -e "s/^MESSAGE_SUBTYPES_SHA256=.*/MESSAGE_SUBTYPES_SHA256=$(sha message-subtypes.json)/" \
    -e "s/^SCOPES_SHA256=.*/SCOPES_SHA256=$(sha scopes.json)/" \
    -e "s/^SDK_COMMIT=.*/SDK_COMMIT=$(git -C "$tmp/sdk" rev-parse HEAD)/" \
    -e "s/^SDK_TIERS_SHA256=.*/SDK_TIERS_SHA256=$(sha sdk/rate_limit_tiers.json)/" \
    -e "s/^SDK_EVENTS_SHA256=.*/SDK_EVENTS_SHA256=$(tree_sha sdk/events)/" \
    -e "s/^SDK_APP_BACKEND_SHA256=.*/SDK_APP_BACKEND_SHA256=$(tree_sha sdk/app-backend)/" \
    -e "s/^SDK_API_SHA256=.*/SDK_API_SHA256=$(tree_sha "$tmp/sdk/json-logs/samples/api")/" pins.env
  rm -f pins.env.bak
  echo "updated: the indexes as read today, and slackapi/java-slack-sdk at $(sed -n 's/^SDK_COMMIT=//p' pins.env)"
  ;;
archive)
  # Once: the archived repository doesn't change, and `update` leaves it alone.
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  git clone --quiet --depth 1 "$ARCHIVE" "$tmp/specs"
  [ "$(git -C "$tmp/specs" rev-parse HEAD)" = "$ARCHIVE_COMMIT" ] || {
    echo "slackapi/slack-api-specs has moved from $ARCHIVE_COMMIT: read what changed, and its licence" >&2
    exit 2
  }
  rm -rf archive
  mkdir -p archive
  cp "$tmp/specs/web-api/slack_web_openapi_v2.json" "$tmp/specs/events-api/slack_events_api_async_v1.json" "$tmp/specs/events-api/slack_common_event_wrapper_schema.json" archive/
  cp "$tmp/specs/LICENSE" LICENSE.slack-api-specs
  check archive "$(tree_sha archive)" "$ARCHIVE_SHA256"
  echo "copied: slackapi/slack-api-specs at $ARCHIVE_COMMIT"
  ;;
*)
  echo "usage: $0 [verify|samples|diff|update|archive]" >&2
  exit 2
  ;;
esac
