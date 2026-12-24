#!/usr/bin/env bash
# What happens to a pull request that is changed while it is in a queue, and
# to one whose queue is.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Changed while queued"
needs owner author writer-app-jwt CAPTURE_HOOK_URL
wants "the writer App has Merge queues: read and its webhook takes merge_group"
budget 132 58
creates "8 branches, 5 pull requests, a webhook and a ruleset with a queue on one of the branches"
leaves "closed pull requests"
start
DRAFT='mutation Draft($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { pullRequest { isDraft isInMergeQueue } } }'
PULLS=() IDS=() HEADS=()

step base "" "a queue, a webhook, and five pull requests, all queued"
branch owner change-other || exit 0
queue_base change || exit 0
hook pull_request || exit 0
for i in 1 2 3 4 5; do
  queued_pull "change-$i" || exit 0
  PULLS+=("$PR") IDS+=("$PR_ID") HEADS+=("$BRANCH")
done
for id in "${IDS[@]}"; do enqueue author "$id"; done
settle 30
queue

step a "Q54" "a merge asked for, over each API, of one that is queued"
askq author "$MERGE_PULL" "$(j --arg id "${IDS[0]}" '{id: $id}')"
merge_pull author "${PULLS[0]}"

step b "Q13" "one closed, one made a draft, one given a new base, one's head written to over the contents API and by updating it, and one's head renamed"
ask author PATCH "$R/pulls/${PULLS[4]}" '{"state": "closed"}'
askq author "$DRAFT" "$(j --arg id "${IDS[3]}" '{id: $id}')"
ask author PATCH "$R/pulls/${PULLS[2]}" "$(j --arg b "$TAG-change-other" '{base: $b}')"
put_file author "${HEADS[1]}" "$TAG/late.txt" late
ask author PUT "$R/pulls/${PULLS[1]}/update-branch" '{}'
ask author POST "$R/branches/${HEADS[0]}/rename" "$(j --arg n "${HEADS[0]}-new" '{new_name: $n}')"
[ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/${HEADS[0]}-new"
settle 30
queue
queue_events "${PULLS[@]}"

step c "Q13" "the queue's parameters edited while some are queued"
ask owner PUT "$R/rulesets/$QUEUE_RULESET" "{\"rules\": $(rules "$(queue_rule '{"merge_method": "SQUASH", "max_entries_to_build": 1}')" "$(checks_rule false cap/test)")}"
settle 30
queue

step d "Q12 Q60 Q71" "the queue turned off with entries in it: the reason each gives, and the queue their timelines name"
ask owner PUT "$R/rulesets/$QUEUE_RULESET" '{"enforcement": "disabled"}'
settle 30
queue
askq author 'query Gone($o: String!, $n: String!, $pr: Int!) { repository(owner: $o, name: $n) { pullRequest(number: $pr) { isInMergeQueue mergeQueue { id }
  timelineItems(last: 5, itemTypes: [REMOVED_FROM_MERGE_QUEUE_EVENT]) { nodes { ... on RemovedFromMergeQueueEvent { reason mergeQueue { id url } } } } } } }' \
  "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --argjson pr "${PULLS[0]}" '{o: $o, n: $n, pr: $pr}')"
heard
app_heard merge_group
