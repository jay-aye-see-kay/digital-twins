#!/usr/bin/env bash
# What an organisation's webhook is told of teams and collaborators, and how
# such a webhook is made and refused. Nobody is invited.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of an organisation: teams and access"
needs owner author CAPTURE_HOOK_URL
wants "the owner's token has admin:org_hook as well as admin:org"
wants "the author is a member whose own access to the repository may be changed and is given back as write"
touches "/orgs/[^/]+/(hooks|teams)"
budget 100 36
creates "2 teams, a webhook of the organisation and up to 3 more that should be refused"
leaves "the author with write on the repository"
start
H=/orgs/$O/hooks
make() { # <body>
  ask owner POST "$H" "$1"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$H/$(last -r .id)"
}
heard_org() { _heard "$H/$ORG_HOOK/deliveries" owner; }

step a "W130 W131 W132" "a webhook of the organisation; one with a name and a password; one with the first's config and event; and a member who asks"
EVENTS='["member", "membership", "team", "team_add"]'
make "$(j --arg u "$CAPTURE_HOOK_URL" --argjson e "$EVENTS" '{name: "web", events: $e, config: {url: $u, content_type: "json"}}')"
must 201 || exit 0
ORG_HOOK=$(last -r .id)
make "$(j --arg u "$CAPTURE_HOOK_URL/named" '{name: "web", config: {url: $u, username: "somebody", password: "a-throwaway-password"}}')"
make "$(j --arg u "$CAPTURE_HOOK_URL" '{name: "web", events: ["team"], config: {url: $u, content_type: "json"}}')"
ask author GET "$H"
ask author GET "$H/$ORG_HOOK"
ask author POST "$H/$ORG_HOOK/pings"

step b "W145 W146 W148" "a team made with a repository, a child of it, and a member put in"
ask owner POST "/orgs/$O/teams" "$(j --arg n "$TAG-team" --arg r "$O/$CAPTURE_REPO" '{name: $n, privacy: "closed", repo_names: [$r]}')"
must 201 || exit 0
TEAM=$(last -r .slug) TEAM_ID=$(last .id)
undo owner DELETE "/orgs/$O/teams/$TEAM"
ask owner POST "/orgs/$O/teams" "$(j --arg n "$TAG-child" --argjson p "$TEAM_ID" '{name: $n, privacy: "closed", parent_team_id: $p}')"
must 201 || exit 0
CHILD=$(last -r .slug)
undo owner DELETE "/orgs/$O/teams/$CHILD"
WHO=$(login_of author)
ask owner PUT "/orgs/$O/teams/$CHILD/memberships/$WHO" '{"role": "member"}'
heard_org

step c "W144 W147 W85" "another role in the team, no parent, then a first description"
ask owner PUT "/orgs/$O/teams/$CHILD/memberships/$WHO" '{"role": "maintainer"}'
ask owner PATCH "/orgs/$O/teams/$CHILD" '{"parent_team_id": null}'
ask owner PATCH "/orgs/$O/teams/$CHILD" '{"description": "The first"}'
ask owner PATCH "/orgs/$O/teams/$CHILD" "{\"parent_team_id\": $TEAM_ID}"
heard_org

step d "W149 W152" "its permission on the repository: maintain, then triage"
ask owner PUT "/orgs/$O/teams/$TEAM/repos/$O/$CAPTURE_REPO" '{"permission": "maintain"}'
ask owner PUT "/orgs/$O/teams/$TEAM/repos/$O/$CAPTURE_REPO" '{"permission": "triage"}'
ask owner GET "/orgs/$O/teams/$TEAM"
heard_org

step e "W141 W140" "a member's own access: taken away, given without an invitation, then maintain, triage and back to write"
undo owner PUT "$R/collaborators/$WHO" '{"permission": "push"}'
ask owner DELETE "$R/collaborators/$WHO"
for p in push maintain triage push; do ask owner PUT "$R/collaborators/$WHO" "{\"permission\": \"$p\"}"; done
heard_org

step f "W145 W148" "the parent team deleted, with its child and its member"
ask owner DELETE "/orgs/$O/teams/$TEAM"
heard_org
