#!/usr/bin/env bash
# How a ruleset is stored and read back. Every ruleset is disabled and is
# about a branch that never exists, so nothing is held by any of them.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "What a ruleset's fields read back as"
needs owner author
budget 58 40
creates "up to 16 disabled rulesets about a branch that isn't there"
start
GONE=$TAG-none

post() { # <ruleset>: one that is made is undone, and RULESET says which
  RULESET=
  ask owner POST "$R/rulesets" "$1"
  [ "$CAPTURE_STATUS" = 201 ] || return 0
  RULESET=$(last -r .id)
  undo owner DELETE "$R/rulesets/$RULESET"
}
named() { # <name> <the rest>
  j --arg n "$TAG-$1" --arg ref "refs/heads/$GONE" --argjson more "$2" '{name: $n, target: "branch", enforcement: "disabled", conditions: {ref_name: {include: [$ref], exclude: []}}} + $more'
}
NODES='query Nodes($o: String!, $n: String!, $id: Int!) { repository(owner: $o, name: $n) { ruleset(databaseId: $id) { id rules(first: 20) { nodes { id type parameters { __typename
  ... on PullRequestParameters { allowedMergeMethods dismissStaleReviewsOnPush requireCodeOwnerReview requireLastPushApproval requiredApprovingReviewCount requiredReviewThreadResolution }
  ... on RequiredStatusChecksParameters { doNotEnforceOnCreate strictRequiredStatusChecksPolicy requiredStatusChecks { context integrationId } } } } }
  bypassActors(first: 10) { nodes { id bypassMode organizationAdmin repositoryRoleDatabaseId repositoryRoleName actor { __typename } } } } } }'
nodes() { askq owner "$NODES" "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --argjson id "$1" '{o: $o, n: $n, id: $id}')"; }

step a "R16 R43 R44" "one with a name and an enforcement alone; a pull_request with its five required parameters; an empty list of reviewers; a rule without a parameter it requires, and without any"
post "$(j --arg n "$TAG-bare" '{name: $n, enforcement: "disabled"}')"
post "$(named five "{\"rules\": [$(pull_rule 1), $(checks_rule false cap/test)]}")"
FIVE=$RULESET
if [ -n "$FIVE" ]; then ask owner GET "$R/rulesets/$FIVE"; nodes "$FIVE"; fi
post "$(named noone "{\"rules\": [$(pull_rule 1 '{"required_reviewers": []}')]}")"
post "$(named four '{"rules": [{"type": "pull_request", "parameters": {"required_approving_review_count": 1}}]}')"
post "$(named without '{"rules": [{"type": "pull_request"}, {"type": "update"}]}')"

step b "R1" "conditions: a branch's short name, a backslash, a negated set, and none at all"
post "$(named short "$(j --arg b "$GONE" '{conditions: {ref_name: {include: [$b], exclude: []}}}')")"
post "$(named slash "$(j --arg b "refs/heads/$GONE\\*" '{conditions: {ref_name: {include: [$b], exclude: []}}}')")"
post "$(named set "$(j --arg b "refs/heads/${GONE}[^a]" '{conditions: {ref_name: {include: [$b], exclude: []}}}')")"

step c "R12 R21" "two rules of one type, and a name that differs in its case alone"
post "$(named twice "{\"rules\": [$(checks_rule false cap/one), $(checks_rule true cap/two)]}")"
post "$(named FIVE '{}')"

step d "R41 R94" "who gets past: the organisation's owners with an ID and without, and each role"
post "$(named past '{"bypass_actors": [{"actor_type": "OrganizationAdmin", "bypass_mode": "always"}, {"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"},
  {"actor_id": 2, "actor_type": "RepositoryRole", "bypass_mode": "pull_request"}, {"actor_id": 4, "actor_type": "RepositoryRole", "bypass_mode": "always"}]}')"
PAST=$RULESET
if [ -n "$PAST" ]; then ask owner GET "$R/rulesets/$PAST"; nodes "$PAST"; fi

step e "R14" "a disabled ruleset, to a writer"
ask author GET "$R/rulesets"
if [ -n "$PAST" ]; then ask author GET "$R/rulesets/$PAST"; fi

step f "R15 R92" "a PUT of one key alone, three times: what the others are then, and whether the nodes are the same"
if [ -n "$FIVE" ]; then
  ask owner PUT "$R/rulesets/$FIVE" "$(j --arg n "$TAG-six" '{name: $n}')"
  ask owner PUT "$R/rulesets/$FIVE" '{"enforcement": "disabled", "bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]}'
  ask owner PUT "$R/rulesets/$FIVE" "{\"rules\": [$(pull_rule 2)]}"
  nodes "$FIVE"
fi

step g "R61" "its history: which states are versions, after three edits"
if [ -n "$FIVE" ]; then
  ask owner GET "$R/rulesets/$FIVE/history"
  if pick '.[0].version_id'; then ask owner GET "$R/rulesets/$FIVE/history/$PICK"; fi
fi

step h "Q1 Q2" "a merge queue: a maximum of 0 to build and to merge, then for every branch, for a pattern, and with one left out"
queue_named() { # <name> <include> <parameters> [exclude]
  post "$(named "$1" "$(j --argjson in "$2" --argjson out "${4:-[]}" --argjson rule "$(queue_rule "$3")" '{conditions: {ref_name: {include: $in, exclude: $out}}, rules: [$rule]}')")"
}
NONE="[\"refs/heads/$GONE\"]"
queue_named zero-build "$NONE" '{"max_entries_to_build": 0}'
queue_named zero-merge "$NONE" '{"max_entries_to_merge": 0}'
queue_named all '["~ALL"]' '{}'
queue_named pattern "[\"refs/heads/$GONE*\"]" '{}'
queue_named but "$NONE" '{}' "[\"refs/heads/$GONE-other\"]"
