#!/usr/bin/env bash
# The words for a ruleset GitHub won't take. Whatever it does take is
# disabled, about a branch or a tag that never exists, and deleted at the end.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "What a ruleset is refused for, over both APIs"
needs owner outsider
wants "the outsider has been given nothing on the repository"
budget 66 62
creates "a disabled ruleset for each request that is taken"
start
GONE=$TAG-none

step ids "" "the node IDs that the mutations name"
askq owner 'query Ids($o: String!, $n: String!, $who: String!) { repository(owner: $o, name: $n) { id } user(login: $who) { id databaseId } }' \
  "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --arg who "$(login_of outsider)" '{o: $o, n: $n, who: $who}')"
must 200
REPO_ID=$(last -r .data.repository.id)
OUTSIDER_ID=$(last .data.user.databaseId)

post() { # <what to add>
  ask owner POST "$R/rulesets" "$(j --arg n "$TAG-$PLAN_SENT" --arg ref "refs/${KIND:-heads}/$GONE" --argjson more "$1" \
    '{name: $n, target: "branch", enforcement: "disabled", conditions: {ref_name: {include: [$ref], exclude: []}}} + $more')"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/rulesets/$(last -r .id)"
}
past() { post "{\"bypass_actors\": $1}"; }

step a "R5" "who gets past: a role, an App and a team there aren't, somebody with nothing on the repository, one twice, a mode there isn't"
past '[{"actor_id": 999, "actor_type": "RepositoryRole", "bypass_mode": "always"}]'
past '[{"actor_id": 999999999, "actor_type": "Integration", "bypass_mode": "always"}]'
past '[{"actor_id": 999999999, "actor_type": "Team", "bypass_mode": "always"}]'
past "[{\"actor_id\": $OUTSIDER_ID, \"actor_type\": \"User\", \"bypass_mode\": \"always\"}]"
past '[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}, {"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "pull_request"}]'
past '[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "sometimes"}]'

step b "R5" "rules: no merge method, one twice, a check without a name, a pattern that isn't one, a count too high"
post "{\"rules\": [$(pull_rule 1 '{"allowed_merge_methods": []}')]}"
post "{\"rules\": [$(pull_rule 1 '{"allowed_merge_methods": ["merge", "merge"]}')]}"
post "{\"rules\": [$(checks_rule false '')]}"
post '{"rules": [{"type": "commit_message_pattern", "parameters": {"operator": "regex", "pattern": "("}}]}'
post "{\"rules\": [$(pull_rule 11)]}"

step c "R42 R45" "who may dismiss: a role, and people on a list that is off, read back"
post "{\"rules\": [$(pull_rule 1 '{"dismissal_restriction": {"enabled": true, "allowed_actors": [{"id": 5, "type": "RepositoryRole"}]}}')]}"
post "{\"rules\": [$(pull_rule 1 "{\"dismissal_restriction\": {\"enabled\": false, \"allowed_actors\": [{\"id\": $OUTSIDER_ID, \"type\": \"User\"}]}}")]}"

CREATE='mutation Create($i: CreateRepositoryRulesetInput!) { createRepositoryRuleset(input: $i) { ruleset { id databaseId rules(first: 5) { nodes { id type } } bypassActors(first: 5) { totalCount } } } }'
UPDATE='mutation Update($i: UpdateRepositoryRulesetInput!) { updateRepositoryRuleset(input: $i) { ruleset { id databaseId rules(first: 5) { nodes { id type } } bypassActors(first: 5) { totalCount } } } }'
create() { # <what to add>
  askq owner "$CREATE" "$(j --arg n "$TAG-$PLAN_SENT" --arg s "$REPO_ID" --arg ref "refs/heads/$GONE" --argjson more "$1" \
    '{i: ({sourceId: $s, name: $n, target: "BRANCH", enforcement: "DISABLED", conditions: {refName: {include: [$ref], exclude: []}}} + $more)}')"
  if pick .data.createRepositoryRuleset.ruleset.databaseId; then undo owner DELETE "$R/rulesets/$PICK"; else return 0; fi
}

step d "R112" "a bypass actor that names nobody, or two at once"
create '{"bypassActors": [{"bypassMode": "ALWAYS"}]}'
create '{"bypassActors": [{"bypassMode": "ALWAYS", "organizationAdmin": true, "repositoryRoleDatabaseId": 5}]}'

step e "R111" "a rule with another rule's ID, and with another type's parameters"
create '{"rules": [{"type": "DELETION"}], "bypassActors": [{"bypassMode": "ALWAYS", "organizationAdmin": true}]}'
MADE='' RULE=''
if pick .data.createRepositoryRuleset.ruleset.id; then MADE=$PICK; RULE=$(last -r '.data.createRepositoryRuleset.ruleset.rules.nodes[0].id'); fi
create '{"rules": [{"type": "DELETION", "parameters": {"update": {"updateAllowsFetchAndMerge": true}}}]}'
if [ -n "$RULE" ]; then create "$(j --arg id "$RULE" '{rules: [{id: $id, type: "NON_FAST_FORWARD"}]}')"; fi

step f "R110" "an update with an explicit null for each part"
if [ -n "$MADE" ]; then
  for part in rules bypassActors conditions name; do
    askq owner "$UPDATE" "$(j --arg id "$MADE" --arg k "$part" '{i: {repositoryRulesetId: $id, ($k): null}}')"
  done
fi

step g "R150 R151 R152" "a ruleset about tags: the default branch, each rule about pull requests, and a bypass for pull requests alone"
KIND=tags
tags() { post "$(jq -c '. + {target: "tag"}' <<<"$1")"; }
tags '{"conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}}}'
tags "{\"rules\": [$(pull_rule 1)]}"
tags "{\"rules\": [$(checks_rule false cap/test)]}"
tags '{"rules": [{"type": "required_linear_history"}]}'
tags "{\"rules\": [$(queue_rule)]}"
tags '{"bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "pull_request"}]}'
