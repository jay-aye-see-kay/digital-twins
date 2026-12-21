#!/usr/bin/env bash
# Card 147 C: a pull_request workflow on an unmerged throwaway branch. The
# Actions API drives discovery, polling and rerun without recording those
# requests. The checks surfaces are read independently. The offline twin
# cannot run the workflow; its dry pass only exercises fixture setup/read/undo.
set -euo pipefail
here=$(dirname "$0")
CAPTURE_WRITE_GAP=${CAPTURE_WRITE_GAP:-6}
. "$here/lib.sh"
. "$here/checks-lib.sh"
. "$here/checks-actions-driver.sh"

BRANCH=capture/checks-actions-$RUN
WORKFLOW=.github/workflows/checks-capture.yml
POLL_COUNT=${POLL_COUNT:-45}
[[ $POLL_COUNT =~ ^[1-9][0-9]*$ ]]
checks_fields_init
capture_start "$RUN-checks-actions"

if [ -z "${CAPTURE_TWIN:-}" ]; then
  rest alpha GET /user
  expect 200
  if ! jq -e 'any(.response.headers[]; .[0] == "x-oauth-scopes" and (.[1] | split(",") | map(gsub(" "; "")) | index("workflow") != null))' "$CAPTURE_FILE" >/dev/null; then
    echo 'alpha needs the workflow OAuth scope; see docs/test-org.md' >&2
    exit 1
  fi
fi
note "setup: PR from $BRANCH; no workflow lands on main"
checks_branch
checks_new_pull "$WORKFLOW" "$(<"$here/checks-actions.yml")"
checks_snapshot alpha "$SHA" "$PR"

if [ -n "${CAPTURE_TWIN:-}" ]; then
  note 'dry run only: twin does not execute Actions or serve its rerun endpoint'
  for version in "${VERSIONS[@]}"; do API_VERSION=$version checks_empty_or_ref alpha "$SHA"; done
  checks_fields "$SHA" "$PR"
  exit 0
fi

wait_attempt() { # <attempt> [run ID]; discovers exact head and PR event
  local attempt=$1 run_id=${2:-} i state= previous=
  for ((i=0; i<POLL_COUNT; i++)); do
    if [ -z "$run_id" ]; then
      actions_driver GET "$R/actions/runs?event=pull_request&head_sha=$SHA&per_page=10"
      run_id=$(actions_run_id)
    fi
    if [ -n "$run_id" ]; then
      actions_driver GET "$R/actions/runs/$run_id"
      if jq -e --arg sha "$SHA" --argjson attempt "$attempt" '.head_sha == $sha and .run_attempt == $attempt' <<<"$ACTIONS_RESPONSE" >/dev/null; then
        state=$(jq -er '.status' <<<"$ACTIONS_RESPONSE")
        ACTIONS_RUN=$run_id
        SUITE=$(jq -er '.check_suite_id' <<<"$ACTIONS_RESPONSE")
        if [ "$state" = completed ]; then return 0; fi
        if [ "$state" != "$previous" ]; then
          note "Actions attempt $attempt: $state"
          rest alpha GET "$R/check-suites/$SUITE"
          rest alpha GET "$R/commits/$SHA/check-runs?filter=all"
          checks_snapshot alpha "$SHA" "$PR"
          previous=$state
        fi
      fi
    fi
    sleep 10
  done
  echo "Actions attempt $attempt did not complete for $SHA; inspect $CAPTURE_DIR" >&2
  exit 1
}

read_attempt() { # <attempt>
  local version p
  note "Actions attempt $1 complete: inspect latest/all, pages, filters, details and annotations"
  for version in "${VERSIONS[@]}"; do
    checks_actions_rest_attempt "$version"
  done
  for p in alpha bravo charlie reader-app; do
    [ "$p" != reader-app ] || [ "$READER_APP" = 1 ] || continue
    checks_snapshot "$p" "$SHA" "$PR"
  done
  HEADER='X-Github-Next-Global-ID: 1' checks_snapshot alpha "$SHA" "$PR"
  checks_fields "$SHA" "$PR"
}

wait_attempt 1
read_attempt 1
note 'add a status alongside the completed Actions checks; then request one workflow rerun'
rest alpha POST "$R/statuses/$SHA" "$(j --arg ctx "$CTX" '{context:$ctx,state:"pending",description:"Mixed rollup"}')"
expect 201
checks_snapshot alpha "$SHA" "$PR"
actions_driver POST "$R/actions/runs/$ACTIONS_RUN/rerun"
wait_attempt 2 "$ACTIONS_RUN"
read_attempt 2
if [ -n "${GH_DIFF_OUT:-}" ]; then
  GH_DIFF_CHECKS_ONLY=1 GH_DIFF_PERSONAS='alpha bravo charlie' PRS=$PR \
    "$here/../gh-differential.sh" github "$GH_DIFF_OUT"
fi
