#!/usr/bin/env bash
# Who gets past a ruleset, and what of it still holds them.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Getting past a ruleset: roles, modes, two at once"
needs owner author reviewer
wants "the author and the reviewer are two accounts that can write, and not admins"
wants "the repository allows auto-merge"
budget 96 52
creates "3 branches, 3 pull requests and 7 rulesets about one of the branches"
leaves "3 pull requests, one of them merged into the throwaway base"
start
WRITE=4 # a RepositoryRole's ID: 2 is maintain, 4 write, 5 admin (the REST description)
VIEW='query View($o: String!, $n: String!, $pr: Int!) { repository(owner: $o, name: $n) { pullRequest(number: $pr) { reviewDecision mergeStateStatus viewerCanMergeAsAdmin viewerCanEnableAutoMerge
  autoMergeRequest { enabledAt } commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 10) { nodes { ... on StatusContext { context isRequired(pullRequestNumber: $pr) } } } } } } } } } }'
view() { askq "$1" "$VIEW" "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --argjson pr "$PR" '{o: $o, n: $n, pr: $pr}')"; }
drop() { ask owner DELETE "$R/rulesets/$1"; }
AUTHOR_ID=
who() { # sets AUTHOR_ID, for the bypass list
  ask author GET /user
  must 200
  AUTHOR_ID=$(last .id)
}
past() { j --argjson id "$AUTHOR_ID" --arg mode "$1" '[{actor_id: $id, actor_type: "User", bypass_mode: $mode}]'; }

step base "" "a base of its own, and a pull request into it"
who
branch owner past || exit 0
BASE=$BRANCH
open_pull author past-one "$BASE" || exit 0

step a "R4" "a ruleset that lets the write role past: does it let an admin?"
if ruleset role "$BASE" "[$(pull_rule 1)]" "[{\"actor_id\": $WRITE, \"actor_type\": \"RepositoryRole\", \"bypass_mode\": \"always\"}]"; then
  for who in author owner; do
    ask $who GET "$R/rulesets/$RULESET"
    view $who
  done
  drop "$RULESET"
fi

step b "R17" "may they merge as an admin: someone let past always, and an admin past protection who a ruleset holds"
if ruleset always "$BASE" "[$(pull_rule 1)]" "$(past always)"; then
  view author
  view owner
  drop "$RULESET"
fi

step c "R7" "someone let past asks for a merge method the ruleset doesn't allow"
if ruleset method "$BASE" "[$(pull_rule 0 '{"allowed_merge_methods": ["squash"]}')]" "$(past always)"; then
  view author
  merge_pull author "$PR" '{"merge_method": "rebase"}'
  drop "$RULESET"
fi

step d "R6" "one approval, under a ruleset that asks for one and one that asks for two and lets the author past"
if open_pull author past-two "$BASE" && ruleset asks-one "$BASE" "[$(pull_rule 1)]"; then
  ONE=$RULESET
  if ruleset asks-two "$BASE" "[$(pull_rule 2)]" "$(past always)"; then
    ask reviewer POST "$R/pulls/$PR/reviews" '{"event": "APPROVE", "body": "A capture approves"}'
    view author
    merge_pull author "$PR"
    drop "$RULESET"
  fi
  drop "$ONE"
fi

step e "R30" "someone let past dismisses a review, where the ruleset names who may and not them"
open_pull author past-three "$BASE" || exit 0
if ruleset dismiss "$BASE" "[$(pull_rule 1 '{"dismissal_restriction": {"enabled": true, "allowed_actors": []}}')]" "$(past always)"; then
  ask reviewer POST "$R/pulls/$PR/reviews" '{"event": "APPROVE", "body": "A capture approves"}'
  if pick .id; then ask author PUT "$R/pulls/$PR/reviews/$PICK/dismissals" '{"message": "A capture dismisses"}'; fi
  drop "$RULESET"
fi

AUTO='mutation Auto($id: ID!) { enablePullRequestAutoMerge(input: {pullRequestId: $id}) { pullRequest { state autoMergeRequest { enabledAt } } } }'
step f "R51" "auto-merge, where the base has only a ruleset that asks nothing of a merge"
if ruleset nothing "$BASE" '[{"type": "deletion"}]'; then
  view author
  askq author "$AUTO" "$(j --arg id "$PR_ID" '{id: $id}')"
  drop "$RULESET"
fi

step g "R160 R161 R163" "someone exempt: their review decision, which checks are required of them, and auto-merge, enabled and then approved"
if ruleset exempt "$BASE" "$(rules "$(pull_rule 1)" "$(checks_rule false cap/test)")" "$(past exempt)"; then
  post_status author "$SHA" pending
  view author
  view reviewer
  askq author "$AUTO" "$(j --arg id "$PR_ID" '{id: $id}')"
  view author
fi
