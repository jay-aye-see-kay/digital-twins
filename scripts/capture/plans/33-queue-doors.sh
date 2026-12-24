#!/usr/bin/env bash
# Getting into a merge queue and out of it, and the words when that is refused.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Into a queue and out of it"
needs owner author reviewer outsider CAPTURE_HOOK_URL
wants "the repository allows auto-merge"
budget 136 60
creates "6 branches, 4 pull requests, a webhook and a ruleset with a queue on one of the branches"
leaves "closed and merged pull requests"
start
AUTO='mutation Auto($id: ID!) { enablePullRequestAutoMerge(input: {pullRequestId: $id}) { pullRequest { state isInMergeQueue autoMergeRequest { enabledAt mergeMethod } } } }'
auto() { askq "$1" "$AUTO" "$(j --arg id "$2" '{id: $id}')"; }
async() { # <number> <body>: a merge that isn't waited for, and its result
  ask author PUT "$R/pulls/$1/merge-async" "$2"
  if [ "$CAPTURE_STATUS" = 202 ] && pick '.id // .request_id // .uuid'; then
    settle 10
    ask author GET "$R/pulls/$1/merge-async/$PICK"
  fi
}

step base "" "a queue and a webhook, a pull request that is ready, and one whose check hasn't passed"
queue_base door || exit 0
hook pull_request || exit 0
queued_pull door-ready || exit 0
READY=$PR READY_ID=$PR_ID
open_pull author door-waits "$BASE" || exit 0
WAITS=$PR WAITS_ID=$PR_ID WAITS_SHA=$SHA
branch owner door-other || exit 0
branch author door-plain || exit 0

step a "Q17" "refused: a failing check, with a wrong head, a draft, a closed one, a branch without a queue"
enqueue author "$WAITS_ID"
enqueue author "$READY_ID" '{"expectedHeadOid": "0000000000000000000000000000000000000000"}'
put_file author "$TAG-door-plain" "$TAG/plain.txt" plain
ask author POST "$R/pulls" "$(j --arg h "$TAG-door-plain" --arg b "$BASE" '{title: "Capture a draft", head: $h, base: $b, draft: true}')"
if must 201; then
  PLAIN=$(last .number) PLAIN_ID=$(last -r .node_id)
  undo author PATCH "$R/pulls/$PLAIN" '{"state":"closed"}'
  enqueue author "$PLAIN_ID"
  ask author PATCH "$R/pulls/$PLAIN" "$(j --arg b "$TAG-door-other" '{base: $b}')"
  enqueue author "$PLAIN_ID"
  async "$PLAIN" '{"merge_action": "merge_queue"}'
  ask author PATCH "$R/pulls/$PLAIN" '{"state": "closed"}'
  enqueue author "$PLAIN_ID"
fi

step b "Q15 Q61 Q62" "one that isn't queued taken out; then queued and taken out by a stranger, and by somebody else who can write"
dequeue author "$READY_ID"
enqueue outsider "$READY_ID"
enqueue author "$READY_ID"
dequeue outsider "$READY_ID"
dequeue reviewer "$READY_ID"

step c "Q18 Q80 Q81" "over REST: each merge_action, with a method, and past the rules"
async "$READY" '{"merge_action": "direct_merge"}'
async "$READY" '{"merge_action": "merge_queue", "merge_method": "squash", "bypass_rules": true}'
async "$READY" '{"merge_action": "merge_queue", "merge_method": "squash"}'
async "$READY" '{"merge_action": "merge_queue"}'

step d "Q82" "auto-merge asked for on one that is queued"
auto author "$READY_ID"
dequeue author "$READY_ID"

step e "Q16 Q42" "auto-merge on one that is ready, and one with auto-merge enqueued by hand"
auto author "$READY_ID"
queue
auto author "$WAITS_ID"
enqueue author "$WAITS_ID"

step f "Q83 Q19 W72" "the one that waited becomes ready: who queued it, and is auto-merge told to be disabled?"
post_status author "$WAITS_SHA" success
settle 30
queue
queue_events "$READY" "$WAITS"
heard

step g "Q84 Q52" "auto-merge enabled, then the queue it waited for turned off; and a queue put back on a branch where one waits"
open_pull author door-last "$BASE" || exit 0
auto author "$PR_ID"
ask owner PUT "$R/rulesets/$QUEUE_RULESET" "{\"rules\": $(rules "$(checks_rule false cap/test)")}"
queue_events "$PR"
ask owner PUT "$R/rulesets/$QUEUE_RULESET" "{\"rules\": $(rules "$(queue_rule)" "$(checks_rule false cap/test)")}"
queue_events "$PR"
