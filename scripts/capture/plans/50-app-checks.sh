#!/usr/bin/env bash
# What an App's own webhook is told of checks, and of what the App did.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "An App's webhook: checks, comments, its own work"
needs owner author writer-app writer-app-jwt
wants "the writer App has Checks, Contents, Issues, Pull requests: write, no Members, and its webhook is on, takes issue_comment, pull_request, push, create and points at an address that refuses"
budget 122 34
creates "3 branches, 2 pull requests, check runs and suites, a comment"
leaves "closed pull requests, and checks on their commits"
start
run() { # <body>: sets RUN_ID, SUITE_ID
  ask writer-app POST "$R/check-runs" "$1"
  must 201 || return 1
  RUN_ID=$(last .id) SUITE_ID=$(last .check_suite.id)
}
settle_run() { ask writer-app PATCH "$R/check-runs/$RUN_ID" "{\"status\": \"completed\", \"conclusion\": \"$1\"}"; }

step a "W1 W2 W11" "a pull request opened: the headers of a delivery, how long it takes, and whether the payload has merge_commit_sha"
branch owner app || exit 0
BASE=$BRANCH
open_pull author app-one "$BASE" || exit 0
ask writer-app GET "$R/pulls/$PR"
app_heard pull_request push create
ask author GET "$R/commits/$SHA/check-suites"

step b "W6 W12 W13 W37" "a run created already complete, one with no external_id, and a suite asked for on a commit that has none"
run "$(j --arg s "$SHA" '{name: "cap/complete", head_sha: $s, status: "completed", conclusion: "success"}')" || exit 0
run "$(j --arg s "$SHA" '{name: "cap/run", head_sha: $s, status: "in_progress"}')" || exit 0
ask author GET "$R/check-runs/$RUN_ID"
app_heard check_run check_suite

step c "W35" "that run completed, then given another conclusion"
settle_run failure
settle_run success
app_heard check_run check_suite

step d "W34" "the run and its suite rerequested, each beside a GET"
ask writer-app POST "$R/check-runs/$RUN_ID/rerequest"
ask writer-app GET "$R/check-suites/$SUITE_ID"
settle_run success
ask writer-app POST "$R/check-suites/$SUITE_ID/rerequest"
ask writer-app GET "$R/check-suites/$SUITE_ID"
app_heard check_run check_suite

step e "W36 W121" "a branch the App makes through the API at a commit nobody pushed; and a pull request reverted"
ask author GET "$R/git/commits/$SHA"
ask author POST "$R/git/commits" "$(j --arg t "$(last -r .tree.sha)" --arg p "$SHA" '{message: "On no branch yet", tree: $t, parents: [$p]}')"
if must 201; then
  NEW=$(last -r .sha)
  ask writer-app POST "$R/git/refs" "$(j --arg r "refs/heads/$TAG-app-made" --arg s "$NEW" '{ref: $r, sha: $s}')"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/$TAG-app-made"
  ask writer-app GET "$R/commits/$NEW/check-suites"
fi
merge_pull author "$PR"
askq author 'mutation Revert($id: ID!) { revertPullRequest(input: {pullRequestId: $id}) { revertPullRequest { number headRefName headRefOid } } }' "$(j --arg id "$PR_ID" '{id: $id}')"
if pick '.data.revertPullRequest.revertPullRequest.number'; then
  undo owner DELETE "$R/git/refs/heads/$(last -r '.data.revertPullRequest.revertPullRequest.headRefName')"
  undo author PATCH "$R/pulls/$PICK" '{"state":"closed"}'
fi
app_heard check_suite create push

step f "W12 W8" "the App comments on the pull request, and so does its author"
ask writer-app POST "$R/issues/$PR/comments" '{"body": "By the App"}'
ask author POST "$R/issues/$PR/comments" '{"body": "By a person"}'
app_heard issue_comment
note "W8 needs a second run of this step with an App that has Pull requests and not Issues"

step g "W27" "a team asked for a review, as an App without Members: read is told"
if by_hand "W27" "ask a team of the organisation for a review of pull request #$PR, on the website"; then
  ask writer-app GET "$R/pulls/$PR"
  ask writer-app GET "$R/issues/$PR/events"
  ask writer-app GET "$R/issues/$PR/timeline"
  app_heard pull_request
fi
