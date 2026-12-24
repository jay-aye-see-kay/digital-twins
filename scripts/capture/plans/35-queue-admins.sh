#!/usr/bin/env bash
# Jumping a merge queue, and merging past it.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "A merge queue's admins and Apps"
needs owner author writer-app writer-app-jwt
wants "the writer App has Contents and Pull requests: write, Merge queues: read, and its webhook takes merge_group"
budget 90 45
creates "5 branches, 4 pull requests and a ruleset with a queue"
leaves "closed and merged pull requests"
start
PULLS=() IDS=()

step base "" "a queue that waits for four, that admins get past, and four pull requests"
branch owner admin || exit 0
BASE=$BRANCH
ruleset admin "$BASE" "$(rules "$(queue_rule '{"min_entries_to_merge": 4, "min_entries_to_merge_wait_minutes": 10}')" "$(checks_rule false cap/test)")" \
  '[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]' || exit 0
for i in 1 2 3 4; do
  queued_pull "admin-$i" || exit 0
  PULLS+=("$PR") IDS+=("$PR_ID")
done

step a "Q7 Q92" "two queued; then a jump by a writer, an App and an admin, twice in turn"
enqueue author "${IDS[0]}"
enqueue author "${IDS[1]}" '{"jump": true}'
enqueue writer-app "${IDS[1]}" '{"jump": true}'
enqueue owner "${IDS[1]}" '{"jump": true}'
enqueue owner "${IDS[2]}" '{"jump": true}'
settle 30
queue

step b "Q93" "one that jumped in front of what has waited: when does the minimum's wait end?"
queue_events "${PULLS[@]:0:3}"

step c "Q71" "a merge past the queue with others waiting: the reason each group is destroyed"
merge_pull owner "${PULLS[3]}"
settle 30
queue
app_heard merge_group
