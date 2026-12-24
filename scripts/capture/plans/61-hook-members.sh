#!/usr/bin/env bash
# What an organisation's webhook is told as somebody is invited, joins and
# leaves. The riskiest plan for the accounts: GitHub limits invitations, and
# watches them. Run it last, and alone.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of an organisation: people"
needs owner outsider CAPTURE_HOOK_URL CAPTURE_PRIVATE_REPO
wants "the outsider belongs to nothing here, can be invited, and their token can accept (user)"
wants "no invitation or change of role in the organisation in the last 24 hours: this makes 4 of the 50 it is allowed"
touches "/orgs/[^/]+/(hooks|invitations|memberships|members|outside_collaborators|teams)"
touches "/user/(memberships/orgs|starred|repository_invitations)/"
touches "/repos/$CAPTURE_ORG/$CAPTURE_PRIVATE_REPO/collaborators/"
budget 90 26
creates "a webhook of the organisation, a team, 2 invitations to the organisation and one to a repository, a membership, a collaborator, a star"
start
H=/orgs/$O/hooks
P=/repos/$O/$CAPTURE_PRIVATE_REPO
WHO=$(login_of outsider)
heard_org() { _heard "$H/$ORG_HOOK/deliveries" owner; }

step base "" "a webhook of the organisation, and a team with nobody in it"
ask outsider GET /user
must 200
WHO_ID=$(last .id)
ask owner GET "/orgs/$O/memberships/$WHO"
[ "$CAPTURE_STATUS" = 404 ] || { echo "$WHO belongs to $O already, or is invited" >&2; exit 1; }
ask owner POST "$H" "$(j --arg u "$CAPTURE_HOOK_URL" '{name: "web", events: ["organization", "member", "membership", "star"], config: {url: $u, content_type: "json"}}')"
must 201 || exit 0
ORG_HOOK=$(last -r .id)
undo owner DELETE "$H/$ORG_HOOK"
ask owner POST "/orgs/$O/teams" "$(j --arg n "$TAG-people" '{name: $n, privacy: "closed"}')"
must 201 || exit 0
TEAM=$(last -r .slug) TEAM_ID=$(last .id)
undo owner DELETE "/orgs/$O/teams/$TEAM"

step a "W151 W144" "invited by name, and that cancelled"
ask owner POST "/orgs/$O/invitations" "{\"invitee_id\": $WHO_ID, \"role\": \"direct_member\"}"
must 201 || exit 0
INVITATION=$(last .id)
undo owner DELETE "/orgs/$O/invitations/$INVITATION"
ask owner DELETE "/orgs/$O/invitations/$INVITATION"
heard_org

step b "W145 W144" "invited with a team, joins, and is made an owner and a member again"
ask owner POST "/orgs/$O/invitations" "{\"invitee_id\": $WHO_ID, \"role\": \"direct_member\", \"team_ids\": [$TEAM_ID]}"
must 201 || exit 0
undo owner DELETE "/orgs/$O/memberships/$WHO"
ask outsider PATCH "/user/memberships/orgs/$O" '{"state": "active"}'
ask owner PUT "/orgs/$O/memberships/$WHO" '{"role": "admin"}'
ask owner PUT "/orgs/$O/memberships/$WHO" '{"role": "member"}'
heard_org

step c "W143 W145" "removed, from the team too"
ask owner DELETE "/orgs/$O/memberships/$WHO"
heard_org

step d "W140 W142 W118" "a collaborator on the private repository, who stars it and is removed from everything"
ask owner PUT "$P/collaborators/$WHO" '{"permission": "pull"}'
undo owner DELETE "$P/collaborators/$WHO"
if pick .id; then ask outsider PATCH "/user/repository_invitations/$PICK"; fi
ask outsider PUT "/user/starred/$O/$CAPTURE_PRIVATE_REPO"
ask owner DELETE "/orgs/$O/outside_collaborators/$WHO"
heard_org
