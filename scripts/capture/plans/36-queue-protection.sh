#!/usr/bin/env bash
# Protection's own merge queue, which only the website turns on: whom it
# holds, in which words, and what an API's write of the rule does to it.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Protection's own queue"
needs owner author reviewer CAPTURE_HOOK_URL
wants "somebody at the website as an owner, for as long as the plan runs"
budget 110 40
creates "3 branches, 2 pull requests, a protection rule with a queue and a webhook"
leaves "closed and merged pull requests"
start
UPDATE='mutation Update($id: ID!) { updateBranchProtectionRule(input: {branchProtectionRuleId: $id, requiredApprovingReviewCount: 1}) { clientMutationId } }'
rule() { # <admins included> : the event a twin has for what the website does
  j --arg r "$O/$CAPTURE_REPO" --arg b "$BASE" --argjson a "$1" '{repo: $r, pattern: $b, rule: {reviews: {approvals: 1}, enforce_admins: $a, deletions: true,
    merge_queue: {method: "squash", grouping: "ALLGREEN", max_build: 5, min_merge: 1, min_merge_wait: 5, max_merge: 5, check_timeout: 60}}}'
}
look() { # the rule, and whether the branch still has a queue
  ask owner GET "$R/branches/$BASE/protection"
  queue
}

step base "" "a base, a webhook, and two pull requests that nobody has approved"
branch owner own || exit 0
BASE=$BRANCH
hook branch_protection_rule || exit 0
open_pull author own-one "$BASE" || exit 0
ONE=$PR
open_pull author own-two "$BASE" || exit 0
TWO=$PR
ask owner PUT "$R/branches/$BASE/protection" '{"required_status_checks": null, "enforce_admins": false, "restrictions": null, "allow_deletions": true, "required_pull_request_reviews": {"required_approving_review_count": 1}}'
must 200 || exit 0
undo owner DELETE "$R/branches/$BASE/protection"

step a "Q111" "a queue in its rule, without admins"
by_hand "Q4 Q5 Q110 Q111 Q112" "on the website, tick 'Require merge queue' in the protection rule of $BASE, and save" \
  "$(login_of owner)" branch_protection_rule_edited "$(rule false)" || exit 0
look
heard

step b "Q5 Q112" "a merge and a push by a writer, with an approval missing and then not"
merge_pull author "$ONE"
put_file author "$BASE" "$TAG/past.txt" past
ask reviewer POST "$R/pulls/$ONE/reviews" '{"event": "APPROVE"}'
merge_pull author "$ONE"

step c "Q5" "the same by who may skip the pull request, then by an admin"
if by_hand "Q5" "on the website, let the reviewer ($(login_of reviewer)) bypass that rule's required pull requests"; then merge_pull reviewer "$ONE"; fi
merge_pull owner "$ONE"

step d "Q111" "admins included, and an admin's merge"
if by_hand "Q111" "on the website, tick 'Do not allow bypassing the above settings' in that rule" \
  "$(login_of owner)" branch_protection_rule_edited "$(rule true)"; then
  merge_pull owner "$TWO"
  heard
fi

step e "Q110" "the branch deleted, and made again by a writer and by an admin"
ask author PATCH "$R/pulls/$TWO" '{"state": "closed"}'
TIP=
ask owner GET "$R/git/ref/heads/$BASE"
if must 200; then TIP=$(last -r .object.sha); fi
ask owner DELETE "$R/git/refs/heads/$BASE"
if [[ $CAPTURE_STATUS == 2* ]]; then
  for role in author owner; do
    ask $role POST "$R/git/refs" "$(j --arg r "refs/heads/$BASE" --arg s "$TIP" '{ref: $r, sha: $s}')"
    [ "$CAPTURE_STATUS" != 201 ] || { undo owner DELETE "$R/git/refs/heads/$BASE"; break; }
  done
fi

step f "Q4" "what each write of the rule does to its queue: a part, GraphQL's mutation, then the whole"
ask owner PATCH "$R/branches/$BASE/protection/required_pull_request_reviews" '{"dismiss_stale_reviews": true}'
look
askq owner 'query Rule($o: String!, $n: String!, $r: String!) { repository(owner: $o, name: $n) { ref(qualifiedName: $r) { branchProtectionRule { id } } } }' \
  "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --arg r "refs/heads/$BASE" '{o: $o, n: $n, r: $r}')"
if pick .data.repository.ref.branchProtectionRule.id; then askq owner "$UPDATE" "$(j --arg id "$PICK" '{id: $id}')"; fi
look
ask owner PUT "$R/branches/$BASE/protection" '{"required_status_checks": null, "enforce_admins": true, "required_pull_request_reviews": null, "restrictions": null}'
look
heard
