#!/usr/bin/env bash
# What only a repository of its own can show: made, forked, archived and
# deleted, and what a webhook hears. Making repositories is what flagged an
# account before: run it alone, a day after anything else.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "A repository made, forked and deleted"
needs owner author writer-app-jwt CAPTURE_HOOK_URL
wants "the writer App is on all repositories, and its webhook takes repository"
wants "the owner's token has admin:org_hook and delete_repo, the author's delete_repo"
wants "no repository was made by either account in the last 24 hours"
touches "/orgs/[^/]+/(hooks|repos)"
touches "/repos/$CAPTURE_ORG/cap-"
touches "/repos/[^/]+/cap-"
touches "/user/(starred|subscriptions)/"
budget 170 47
creates "2 repositories of the organisation, 1 fork of the author's and a webhook of the organisation"
start
H=/orgs/$O/hooks
heard_org() { _heard "$H/$ORG_HOOK/deliveries" owner; }
new_repo() { # <name after TAG> <settings>: sets N, its path
  N=/repos/$O/$TAG-$1
  ask owner POST "/orgs/$O/repos" "$(j --arg n "$TAG-$1" --argjson more "$2" '{name: $n, visibility: "public"} + $more')"
  must 201 || return 1
  undo owner DELETE "$N"
}

step base "" "a webhook of the organisation"
ask owner POST "$H" "$(j --arg u "$CAPTURE_HOOK_URL" '{name: "web", config: {url: $u, content_type: "json"},
  events: ["push", "create", "delete", "repository", "label", "fork", "star", "watch", "sub_issues"]}')"
must 201 || exit 0
ORG_HOOK=$(last -r .id)
undo owner DELETE "$H/$ORG_HOOK"

step a "W86 W111 W200" "one made empty: its labels, and a test push with nothing to send"
new_repo empty '{}' || exit 0
EMPTY=$N
ask owner POST "$EMPTY/hooks" "$(j --arg u "$CAPTURE_HOOK_URL" '{name: "web", events: ["push"], config: {url: $u, content_type: "json"}}')"
if must 201; then ask owner POST "$EMPTY/hooks/$(last -r .id)/tests"; fi
heard_org

step b "R50" "a file written to it, under a ruleset that holds its first branch being made"
ask owner POST "$EMPTY/rulesets" "{\"name\": \"$TAG\", \"enforcement\": \"active\", \"conditions\": {\"ref_name\": {\"include\": [\"refs/heads/main\"], \"exclude\": []}}, \"rules\": [{\"type\": \"creation\"}, $(checks_rule false cap/test)]}"
HOLD=$(last -r '.id // empty')
ask owner PUT "$EMPTY/contents/README.md" "$(j --arg c "$(printf 'x\n' | base64)" '{message: "First", content: $c}')"
[ -z "$HOLD" ] || ask owner DELETE "$EMPTY/rulesets/$HOLD"

step c "W55 W111 W114" "one made with a first commit; its first topics, and none again"
new_repo full '{"auto_init": true}' || exit 0
FULL=$N
ask owner GET "$FULL"
ask owner PUT "$FULL/topics" '{"names": ["capture"]}'
ask owner PUT "$FULL/topics" '{"names": []}'
heard_org

step d "R20" "a linear history asked for where neither squash nor rebase is allowed, and those turned off under one"
RULE="{\"name\": \"$TAG\", \"enforcement\": \"active\", \"conditions\": {\"ref_name\": {\"include\": [\"refs/heads/$TAG\"], \"exclude\": []}}, \"rules\": [{\"type\": \"required_linear_history\"}]}"
ask owner PATCH "$FULL" '{"allow_squash_merge": false, "allow_rebase_merge": false}'
ask owner POST "$FULL/rulesets" "$RULE"
if [ "$CAPTURE_STATUS" != 201 ]; then
  ask owner PATCH "$FULL" '{"allow_squash_merge": true}'
  ask owner POST "$FULL/rulesets" "$RULE"
  ask owner PATCH "$FULL" '{"allow_squash_merge": false}'
fi

step e "W113 W111 W55 W117" "forked by the author: what is sent of the fork and of its branches, and is forkee a GET's?"
ask author POST "$FULL/forks" '{"default_branch_only": true}'
if must 202; then
  FORK=/repos/$(login_of author)/$TAG-full
  undo author DELETE "$FORK"
  settle 30
  ask author GET "$FORK"
fi
heard_org

step f "W119" "a subscription, then a star"
ask author PUT "$FULL/subscription" '{"subscribed": true}'
ask author PUT "/user/starred/$O/$TAG-full"
heard_org

step g "W115 W54" "the default branch renamed"
ask owner POST "$FULL/branches/main/rename" '{"new_name": "trunk"}'
heard_org

step h "W118" "somebody blocked who has a star"
if by_hand "W118" "block the author from the organisation, and take that back"; then heard_org; fi

step i "W96" "archived: its webhook changed, pinged, tested and deleted"
ask owner POST "$FULL/hooks" "$(j --arg u "$CAPTURE_HOOK_URL" '{name: "web", events: ["push"], config: {url: $u, content_type: "json"}}')"
if must 201; then
  A=$FULL/hooks/$(last -r .id)
  ask owner PATCH "$FULL" '{"archived": true}'
  ask owner PATCH "$A" '{"add_events": ["issues"]}'
  ask owner POST "$A/pings"
  ask owner POST "$A/tests"
  ask owner DELETE "$A"
fi

step j "W19 W120 W146" "what an App on all repositories heard of all this; for one on selected ones, run it again with such an App"
app_heard repository installation_repositories
heard_org
