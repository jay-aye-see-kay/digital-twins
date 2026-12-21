#!/usr/bin/env bash
# Card 147 B: status transitions, pagination, ref spellings and refusals.
# Run once per API_VERSION (fresh branch and commit each time). TIES=1 opts
# into one pair of concurrent writes, the only exception to write pacing.
set -euo pipefail
here=$(dirname "$0")
CAPTURE_WRITE_GAP=${CAPTURE_WRITE_GAP:-6}
. "$here/lib.sh"
. "$here/checks-lib.sh"

BRANCH=capture/checks-statuses-$RUN
checks_fields_init
capture_start "$RUN-checks-statuses-$API_VERSION"
note "setup: isolated status fixture ($BRANCH)"
checks_branch
checks_new_pull "capture/checks-statuses-$RUN.txt" 'Commit statuses capture fixture'

observe() {
  rest alpha GET "$R/commits/$SHA/statuses"
  rest alpha GET "$R/commits/$SHA/status"
  rest alpha GET "$R/pulls/$PR"
  checks_snapshot alpha "$SHA" "$PR"
}
status_body() { # <state> [context]; without context, the API's default
  j --arg state "$1" --arg ctx "${2:-}" '{state:$state,description:"Checks capture",target_url:"https://example.com/ci"} +
    if $ctx != "" then {context:$ctx} else {} end'
}
post_status() {
  note "$1 posts $2 on $3"
  rest "$1" POST "$R/statuses/$SHA" "$(status_body "$2" "$3")"
  expect 201
  observe
}

note "baseline before any status writes"
observe
post_status alpha pending "$CTX"
post_status alpha success "$CTX"
post_status alpha failure cap/lint
post_status alpha error "$CTX"
post_status bravo success "$CTX"

note 'both page bodies and Link headers; public readers on a populated commit'
for suffix in status statuses; do
  for page in 1 2; do
    rest alpha GET "$R/commits/$SHA/$suffix?per_page=1&page=$page"
  done
  for p in charlie anon reader-app; do
    [ "$p" != reader-app ] || [ "$READER_APP" = 1 ] || continue
    rest "$p" GET "$R/commits/$SHA/$suffix"
  done
done
HEADER='X-Github-Next-Global-ID: 1' checks_snapshot alpha "$SHA" "$PR"
checks_snapshot bravo "$SHA" "$PR"
checks_snapshot charlie "$SHA" "$PR"
if [ "$READER_APP" = 1 ]; then checks_snapshot reader-app "$SHA" "$PR"; fi
checks_fields "$SHA" "$PR"

note 'unknown, abbreviated and branch-form SHA (any success changes only the throwaway head)'
checks_refusal alpha POST "$R/statuses/0000000000000000000000000000000000000000" "$(status_body success cap/ref)"
rest alpha POST "$R/statuses/${SHA:0:12}" "$(status_body success cap/abbrev)"
rest alpha POST "$R/statuses/${BRANCH//\//%2F}" "$(status_body success cap/branch)"
checks_empty_or_ref alpha "${BRANCH//\//%2F}"
checks_empty_or_ref alpha "${SHA:0:12}"
note 'no context field (default context)'
rest alpha POST "$R/statuses/$SHA" "$(status_body success)"
expect 201
observe

note 'valid status/check creation attempted as callers without write'
rest alpha GET "$R"
expect 200
RID=$(last -er '.node_id')
checks_refusal charlie POST "$R/statuses/$SHA" "$(status_body success cap/refused)"
if [ "$READER_APP" = 1 ]; then
  checks_refusal reader-app POST "$R/statuses/$SHA" "$(status_body success cap/refused)"
fi
for p in alpha reader-app; do
  [ "$p" != reader-app ] || [ "$READER_APP" = 1 ] || continue
  checks_refusal "$p" POST "$R/check-runs" "$(j --arg sha "$SHA" '{name:"cap/refused",head_sha:$sha,status:"queued"}')"
  checks_refusal "$p" POST "$R/check-suites" "$(j --arg sha "$SHA" '{head_sha:$sha}')"
  gql "$p" "$(<"$here/check-create-refusal.graphql")" \
    "$(j --arg sha "$SHA" --arg rid "$RID" '{i:{name:"cap/refused",headSha:$sha,repositoryId:$rid,status:"QUEUED"}}')"
  if last -e 'try (.data.createCheckRun.checkRun.id != null) catch false' >/dev/null; then
    echo "unexpected createCheckRun success at $CAPTURE_FILE; review before continuing" >&2
    exit 1
  fi
done

if [ "${TIES:-0}" = 1 ]; then
  note 'one attempt at same-second statuses; verify the observed timestamps before treating it as a tie'
  sleep "$CAPTURE_WRITE_GAP"
  rest_bg alpha POST "$R/statuses/$SHA" "$(status_body success cap/tie-a)"
  one=$!
  rest_bg bravo POST "$R/statuses/$SHA" "$(status_body failure cap/tie-b)"
  two=$!
  failed=0
  wait "$one" || failed=1
  wait "$two" || failed=1
  _CAPTURE_LAST_WRITE=$(date +%s)
  CAPTURE_WRITES=$((CAPTURE_WRITES + 2))
  if [ "$failed" = 1 ]; then
    echo "tie request failed: inspect $CAPTURE_DIR" >&2
    exit 1
  fi
  for suffix in 1 0; do
    prefix=$(printf '%03d' "$((CAPTURE_SEQ - suffix))")
    if ! jq -e '.response.status == 201' "$CAPTURE_DIR/$prefix-"*.json >/dev/null; then
      echo "tie write failed: inspect $CAPTURE_DIR/$prefix-*" >&2
      exit 1
    fi
  done
  observe
fi
