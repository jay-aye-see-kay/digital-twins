#!/usr/bin/env bash
# What a webhook is told of a branch protection rule, one setting at a time.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of a protection rule"
needs owner author CAPTURE_HOOK_URL
budget 122 28
creates "a branch, a protection rule about it and a webhook"
start
NAMES=$(j --arg a "$(login_of author)" '{users: [$a], teams: [], apps: []}')

step base "" "a webhook and a branch"
hook branch_protection_rule || exit 0
branch owner guarded || exit 0
P=$R/branches/$BRANCH/protection
rule() { # <what to change of a plain rule>
  ask owner PUT "$P" "$(j --argjson more "$1" '{required_status_checks: null, enforce_admins: false, required_pull_request_reviews: null, restrictions: null} + $more')"
}
RULE_QUERY='query Rule($o: String!, $n: String!, $r: String!) { repository(owner: $o, name: $n) { ref(qualifiedName: $r) { branchProtectionRule { databaseId pattern allowsDeletions allowsForcePushes blocksCreations
  dismissesStaleReviews isAdminEnforced lockBranch requireLastPushApproval requiredApprovingReviewCount requiresApprovingReviews requiresCodeOwnerReviews requiresCommitSignatures
  requiresConversationResolution requiresLinearHistory requiresStatusChecks requiresStrictStatusChecks restrictsPushes } } } }'
beside() {
  ask owner GET "$P"
  askq owner "$RULE_QUERY" "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --arg r "refs/heads/$BRANCH" '{o: $o, n: $n, r: $r}')"
}

step a "W66 W67 W65" "made: how many deliveries, and whose time zone; then two approvals asked for, and the review part taken off"
rule '{}'
must 200 || exit 0
undo owner DELETE "$P"
beside
rule '{"required_pull_request_reviews": {"required_approving_review_count": 2}}'
beside
ask owner DELETE "$P/required_pull_request_reviews"
beside
heard

step b "W61" "one setting at a time: the count, stale approvals, conversations, up to date"
rule '{"required_pull_request_reviews": {"required_approving_review_count": 1}}'
rule '{"required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true}}'
rule '{"required_conversation_resolution": true}'
rule '{"required_status_checks": {"strict": false, "contexts": ["cap/test"]}}'
rule '{"required_status_checks": {"strict": true, "contexts": ["cap/test"]}}'
heard

step c "W64" "admins included; then the lock, a linear history, force pushes and deletions, and signatures"
rule '{"enforce_admins": true}'
rule '{"enforce_admins": true, "lock_branch": true}'
rule '{"enforce_admins": true, "required_linear_history": true, "allow_force_pushes": true, "allow_deletions": true}'
ask owner POST "$P/required_signatures"
beside
heard

step d "W65 W62" "pushes for one person; who may skip the pull request, alone; then the same rule again"
rule "$(j --argjson n "$NAMES" '{restrictions: $n}')"
beside
rule "$(j --argjson n "$NAMES" '{required_pull_request_reviews: {required_approving_review_count: 1}}')"
rule "$(j --argjson n "$NAMES" '{required_pull_request_reviews: {required_approving_review_count: 1, bypass_pull_request_allowances: $n}}')"
rule "$(j --argjson n "$NAMES" '{required_pull_request_reviews: {required_approving_review_count: 1, bypass_pull_request_allowances: $n}}')"
heard

step e "W63" "its branch renamed, and the pattern with it"
ask owner POST "$R/branches/$BRANCH/rename" "$(j --arg n "$BRANCH-new" '{new_name: $n}')"
if [ "$CAPTURE_STATUS" = 201 ]; then
  undo owner DELETE "$R/git/refs/heads/$BRANCH-new"
  undo owner DELETE "$R/branches/$BRANCH-new/protection"
fi
heard
