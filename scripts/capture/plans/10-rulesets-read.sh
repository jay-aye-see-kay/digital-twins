#!/usr/bin/env bash
# What somebody else's active ruleset reads as, to one ordinary account and to
# no one. Needs no organisation, no App and no write anywhere.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan reads "A public repository's rulesets, as a stranger"
needs outsider anon CAPTURE_RULESET_REPO
wants "CAPTURE_RULESET_REPO is anybody's public repository with an active ruleset on its default branch, of several rules if there is a choice"
budget 24 0
start
X=/repos/$CAPTURE_RULESET_REPO
VARS=$(j --arg o "${CAPTURE_RULESET_REPO%/*}" --arg n "${CAPTURE_RULESET_REPO#*/}" '{o: $o, n: $n}')

step a "R14" "the list: is a disabled ruleset there, and what does an item have?"
ID=
for v in 2022-11-28 2026-03-10; do
  API_VERSION=$v ask outsider GET "$X/rulesets"
done
if pick '.[0].id'; then ID=$PICK; fi
ask anon GET "$X/rulesets"

step b "R12 R16 R44" "one ruleset, whole: the order of its rules, and the parameters nobody sent"
if [ -n "$ID" ]; then
  for v in 2022-11-28 2026-03-10; do API_VERSION=$v ask outsider GET "$X/rulesets/$ID"; done
  ask anon GET "$X/rulesets/$ID"
fi

step c "R12 R62" "the rules of a branch, of one that isn't there, and of a name with a wildcard"
ask outsider GET "$X"
pick .default_branch || PICK=main
MAIN=$PICK
ask outsider GET "$X/rules/branches/$MAIN"
ask outsider GET "$X/rules/branches/cap-no-such-branch"
ask outsider GET "$X/rules/branches/$MAIN*"
ask outsider GET "$X/branches/$MAIN"

step d "R91" "a ruleset that isn't there"
ask outsider GET "$X/rulesets/1"
askq outsider 'query Absent($o: String!, $n: String!) { repository(owner: $o, name: $n) { ruleset(databaseId: 1) { id name } } }' "$VARS"

step e "R14 R92 R94" "GraphQL's: node IDs, and who gets past, to someone who may not know"
askq outsider 'query Rulesets($o: String!, $n: String!) { repository(owner: $o, name: $n) { id databaseId rulesets(first: 5) { totalCount nodes {
  id databaseId name enforcement target createdAt updatedAt conditions { refName { include exclude } }
  rules(first: 30) { totalCount nodes { id type } }
  bypassActors(first: 10) { totalCount nodes { id bypassMode organizationAdmin repositoryRoleDatabaseId repositoryRoleName } } } } } }' "$VARS"

step f "R93" "a branch's rules in each order"
for field in CREATED_AT UPDATED_AT TYPE; do
  askq outsider "query RefRules(\$o: String!, \$n: String!, \$r: String!) { repository(owner: \$o, name: \$n) { ref(qualifiedName: \$r) {
    rules(first: 50, orderBy: {field: $field, direction: ASC}) { totalCount nodes { id type repositoryRuleset { databaseId createdAt updatedAt } } } } } }" \
    "$(jq -c --arg r "refs/heads/$MAIN" '. + {r: $r}' <<<"$VARS")"
done
