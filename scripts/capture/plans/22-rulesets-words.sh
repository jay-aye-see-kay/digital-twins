#!/usr/bin/env bash
# How a write is refused under one ruleset, two, and a protection rule too:
# the words, and what parts them.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The words of a refusal, one rule after another"
needs owner author
wants "the author can write to the repository and isn't its admin"
budget 84 50
creates "4 branches, a pull request, 3 rulesets and a protection rule about those branches"
leaves "a closed pull request"
start

step base "" "a base of its own, and a pull request into it"
branch owner words || exit 0
BASE=$BRANCH
open_pull author words-head "$BASE" || exit 0
HEAD=$BRANCH

merges() { # what a merge is told, over each API, and how it reads before
  pull_state author "$PR"
  merge_pull author "$PR"
}
direct() { put_file author "$BASE" "$TAG/direct.txt" direct; }
SHA_HEAD=$SHA

step a "R3 R18 R52" "one ruleset: an approval, two checks, no deletion. A merge over each API, a contents write, a ref moved and deleted, and how the branch reads"
ruleset one "$BASE" "$(rules "$(pull_rule 1)" "$(checks_rule false cap/test cap/lint)" '{"type": "deletion"}')" || exit 0
merges
askq author "$MERGE_PULL" "$(j --arg id "$PR_ID" '{id: $id}')"
direct
ask author PATCH "$R/git/refs/heads/$BASE" "$(j --arg s "$SHA_HEAD" '{sha: $s}')"
ask author DELETE "$R/git/refs/heads/$BASE"
ask author GET "$R/branches/$BASE"
askq author 'query Rule($o: String!, $n: String!, $r: String!) { repository(owner: $o, name: $n) { ref(qualifiedName: $r) { branchProtectionRule { id }
  refUpdateRule { allowsDeletions allowsForcePushes blocksCreations pattern requiredApprovingReviewCount requiredStatusCheckContexts requiresLinearHistory requiresSignatures viewerCanPush } } } }' \
  "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --arg r "refs/heads/$BASE" '{o: $o, n: $n, r: $r}')"

step b "R100" "one of its checks has failed and the other is expected, then waits"
post_status author "$SHA_HEAD" failure cap/test
merges
post_status author "$SHA_HEAD" pending cap/lint
merges

step c "R2 R3 R101" "a second ruleset with the same rules, one check of its own, and up to date"
if ruleset two "$BASE" "$(rules "$(pull_rule 1)" "$(checks_rule true cap/test cap/more)")"; then
  merges
  direct
fi

step d "R10" "a protection rule too, that asks for two approvals and a check of its own"
ask owner PUT "$R/branches/$BASE/protection" '{"required_status_checks": {"strict": false, "contexts": ["cap/protected"]}, "enforce_admins": false,
  "required_pull_request_reviews": {"required_approving_review_count": 2}, "restrictions": null}'
if must 200; then
  undo owner DELETE "$R/branches/$BASE/protection"
  merges
  direct
  ask owner DELETE "$R/branches/$BASE/protection"
fi

step e "R80" "an approval, a code owner's and one of the last push, all lacking"
put_file author "$HEAD" CODEOWNERS "* @$(login_of owner)" "Say who owns it"
ask owner PUT "$R/rulesets/$RULESET" "{\"rules\": [$(pull_rule 1 '{"require_code_owner_review": true, "require_last_push_approval": true}')]}"
merges

step f "R8" "a branch made where a pull request, a linear history or no update is asked for"
for rule in "$(pull_rule 1)" '{"type": "required_linear_history"}' '{"type": "update"}'; do
  name=$(jq -r .type <<<"$rule" | tr _ -)
  ruleset "new-$name" "$TAG-new-$name" "[$rule]" || continue
  ask author POST "$R/git/refs" "$(j --arg r "refs/heads/$TAG-new-$name" --arg s "$BASE_SHA" '{ref: $r, sha: $s}')"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/$TAG-new-$name"
done
