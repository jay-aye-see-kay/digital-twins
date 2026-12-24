#!/usr/bin/env bash
# The queue's rule beside other rules: two on one branch, a method, a
# restriction, a stack, what matches the queue's own branches, a minimum.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The rule of a merge queue"
needs owner author
wants "no other ruleset of the repository has a queue"
budget 124 60
creates "6 branches, 4 pull requests, an issue and 6 rulesets about those branches"
leaves "closed and merged pull requests and a closed issue"
start
step a "Q3 Q43" "two queues that differ on one branch, and one whose method another ruleset doesn't allow"
queue_base rule '{"merge_method": "MERGE", "min_entries_to_merge_wait_minutes": 5, "min_entries_to_merge": 2}' || exit 0
queued_pull rule-one "Closes nothing yet." || exit 0
FIRST=$PR FIRST_ID=$PR_ID FIRST_HEAD=$BRANCH
if ruleset rule-second "$BASE" "$(rules "$(queue_rule '{"merge_method": "SQUASH"}')")"; then
  queue
  ask owner DELETE "$R/rulesets/$RULESET"
fi
if ruleset rule-method "$BASE" "$(rules "$(pull_rule 0 '{"allowed_merge_methods": ["squash"]}')")"; then
  enqueue author "$FIRST_ID"
  dequeue author "$FIRST_ID"
  ask owner DELETE "$R/rulesets/$RULESET"
fi

step b "Q44" "a restriction on who may push that doesn't name who enqueues"
if ruleset rule-update "$BASE" '[{"type": "update"}]' '[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]'; then
  enqueue author "$FIRST_ID"
  dequeue author "$FIRST_ID"
  enqueue owner "$FIRST_ID"
  dequeue owner "$FIRST_ID"
  ask owner DELETE "$R/rulesets/$RULESET"
fi

step c "Q50" "into the head of one that is queued, and from a branch that has a queue"
enqueue author "$FIRST_ID"
open_pull author rule-stacked "$FIRST_HEAD" || exit 0
enqueue author "$PR_ID"
merge_pull author "$PR"
ask author POST "$R/pulls" "$(j --arg h "$BASE" --arg b "$FIRST_HEAD" '{title: "Capture from a queue", head: $h, base: $b}')"
[ "$CAPTURE_STATUS" != 201 ] || undo author PATCH "$R/pulls/$(last -r .number)" '{"state":"closed"}'

step d "Q8" "a ruleset that matches the queue's own branches, and somebody writing to one"
if ruleset rule-own "gh-readonly-queue/$BASE/**" '[{"type": "creation"}, {"type": "update"}, {"type": "deletion"}]'; then
  queue
  ask author POST "$R/git/refs" "$(j --arg r "refs/heads/gh-readonly-queue/$BASE/$TAG-mine" --arg s "$BASE_SHA" '{ref: $r, sha: $s}')"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/gh-readonly-queue/$BASE/$TAG-mine"
fi

step e "Q10 Q23 Q53" "a minimum of 2: the second pull request closes an issue, and the head's own check has failed since"
ask author POST "$R/issues" '{"title": "Capture: closed by a queue"}'
must 201 || exit 0
ISSUE=$(last .number)
undo author PATCH "$R/issues/$ISSUE" '{"state":"closed"}'
queued_pull rule-two "Closes #$ISSUE" || exit 0
enqueue author "$PR_ID"
post_status author "$SHA" failure
settle 30
queue
REFS=$CAPTURE_LAST
for n in "$FIRST" "$PR"; do CAPTURE_LAST=$REFS; report "$n" success; done
settle 60
queue
queue_events "$FIRST" "$PR"
ask author GET "$R/issues/$ISSUE"
ask author GET "$R/issues/$ISSUE/timeline"

step f "Q51" "the head's branch may not be deleted, where the repository deletes it after a merge"
if by_hand "Q51" "turn on 'Automatically delete head branches' in the repository's settings, and off again after this plan"; then
  queued_pull rule-kept || exit 0
  ruleset rule-kept "$BRANCH" '[{"type": "deletion"}]' || exit 0
  enqueue author "$PR_ID"
  queue_events "$PR"
fi
