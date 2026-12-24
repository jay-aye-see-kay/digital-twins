#!/usr/bin/env bash
# Capture: milestone 1's organisation invitation lifecycle (card 087, for card
# 049), once per REST API version, with the personas that exist (docs/
# test-org.md "Persona substitutions"):
#
#   - charlie (flagged, a pending invitee): tries to accept; his invitation
#     cancelled by ID and made again, then cancelled by removing his
#     membership and made again, so he ends as he began, a pending invitee;
#   - bravo (a member with write): converted to an outside collaborator,
#     removed as one, invited back and accepting; then removed as a member,
#     invited back and accepting; his direct grants restored after each.
#
# Every invitation-type change counts against GitHub's 50 per organisation per
# 24 hours (role changes too). This script makes 4 invitations per pass, 8 in
# all, 10 if GitHub lets charlie accept (he is then removed and invited
# again); it prints what it made. Run it first in a fresh window, right after
# restore-org.sh (docs/test-org.md "Runbook"): if the limit stops it while
# bravo is out of the org, he stays out until the window clears.
#
# Refuses to start unless alpha is a plain member, bravo an active one with a
# token holding `user` (to accept), charlie a pending invitee, and bravo owns
# no fork of a private org repository (leaving the org would delete it). An
# EXIT trap puts back what a failed run left (gh directly, saving nothing).
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
O=$CAPTURE_ORG
CHARLIE_ID=$(lab_id charlie 362330955)
BRAVO_ID=$(lab_id bravo 362329097)
MADE=0 # invitations this run made (saved or not)

# expect is soft (a probe is saved whatever it answers); must stops the run.
must() { # <status>...
  local s
  for s in "$@"; do [ "$CAPTURE_STATUS" = "$s" ] && return 0; done
  echo "unexpected status $CAPTURE_STATUS (wanted $*) in $CAPTURE_FILE:" >&2
  last -c . >&2
  exit 1
}
expect() {
  local s
  for s in "$@"; do [ "$CAPTURE_STATUS" = "$s" ] && return 0; done
  echo "note: status $CAPTURE_STATUS, not $* ($CAPTURE_FILE)" >&2
}
pause() { sleep 1.3; }

precondition() {
  [ "$(gh_as admin api "/orgs/$O/memberships/ghtwin-alpha" --jq .role)" = member ] || { echo "alpha is not a plain member: run restore-org.sh" >&2; exit 1; }
  [ "$(gh_as admin api "/orgs/$O/memberships/ghtwin-bravo" --jq '.state + " " + .role')" = "active member" ] || { echo "bravo is not an active plain member" >&2; exit 1; }
  gh_as admin api "/orgs/$O/invitations?per_page=100" --jq '.[].login' | grep -qx ghtwin-charlie || { echo "charlie has no pending invitation: run restore-org.sh" >&2; exit 1; }
  gh_as bravo api -i /user | tr -d '\r' | sed -n 's/^[Xx]-[Oo][Aa]uth-[Ss]copes: //p' | tr -d ' ' | tr ',' '\n' | grep -qx user || {
    echo "bravo's token lacks user (to accept the invitation back): GH_CONFIG_DIR=~/.config/gh-ghtwin/bravo gh auth refresh -h github.com -s user" >&2
    exit 1
  }
  local f parent
  for f in $(gh_as bravo api "/user/repos?type=owner&per_page=100" --jq '.[] | select(.fork) | .name'); do
    parent=$(gh_as bravo api "/repos/ghtwin-bravo/$f" --jq 'select(.parent.private) | .parent.owner.login')
    [ "$parent" != "$O" ] || { echo "bravo owns ghtwin-bravo/$f, a fork of a private $O repository, which leaving the org deletes" >&2; exit 1; }
  done
}
precondition

# bravo's direct grants on the org's repositories (repo:permission), to put
# back after each time he leaves.
perm_of() { case $1 in read) echo pull ;; write) echo push ;; *) echo "$1" ;; esac; }
BRAVO_GRANTS=()
for r in $(gh_as admin api "/orgs/$O/repos?per_page=100" --jq '.[].name'); do
  role=$(gh_as admin api "/repos/$O/$r/collaborators?affiliation=direct&per_page=100" --jq '.[] | select(.login == "ghtwin-bravo") | .role_name')
  [ -z "$role" ] || BRAVO_GRANTS+=("$r:$(perm_of "$role")")
done
echo "bravo's direct grants: ${BRAVO_GRANTS[*]:-none}" >&2

capture_start "$RUN-org-lifecycle"
undo() {
  set +e
  local g
  if gh_as admin api "/orgs/$O/members?per_page=100" --jq '.[].login' | grep -qx ghtwin-charlie; then
    gh_as admin api -X DELETE "/orgs/$O/memberships/ghtwin-charlie" >/dev/null 2>&1
  fi
  if ! gh_as admin api "/orgs/$O/invitations?per_page=100" --jq '.[].login' | grep -qx ghtwin-charlie; then
    gh_as admin api -X POST "/orgs/$O/invitations" -F invitee_id="$CHARLIE_ID" -f role=direct_member >/dev/null 2>&1 &&
      MADE=$((MADE + 1)) || echo "could not invite charlie back: do it by hand (docs/test-org.md)" >&2
  fi
  if [ "$(gh_as admin api "/orgs/$O/memberships/ghtwin-bravo" --jq .state 2>/dev/null)" != active ]; then
    gh_as admin api -X DELETE "/orgs/$O/outside_collaborators/ghtwin-bravo" >/dev/null 2>&1
    if ! gh_as admin api "/orgs/$O/invitations?per_page=100" --jq '.[].login' | grep -qx ghtwin-bravo; then
      gh_as admin api -X POST "/orgs/$O/invitations" -F invitee_id="$BRAVO_ID" -f role=direct_member >/dev/null 2>&1 && MADE=$((MADE + 1))
    fi
    gh_as bravo api -X PATCH "/user/memberships/orgs/$O" -f state=active >/dev/null 2>&1 ||
      echo "could not bring bravo back: invite him by hand and accept as bravo (docs/test-org.md)" >&2
  fi
  # A direct grant to a member is no invitation, and putting one again is a
  # no-op: always, as a stop after bravo's return leaves him without them.
  for g in ${BRAVO_GRANTS[@]+"${BRAVO_GRANTS[@]}"}; do
    gh_as admin api -X PUT "/repos/$O/${g%%:*}/collaborators/ghtwin-bravo" -f permission="${g#*:}" >/dev/null 2>&1
  done
  echo "invitations made: $MADE" >&2
  _capture_cleanup
}
trap undo EXIT

invite() { # <user-id>: one invitation, saved
  pause; rest admin POST "/orgs/$O/invitations" "{\"invitee_id\":$1,\"role\":\"direct_member\"}"; must 201
  MADE=$((MADE + 1))
}
grants_back() {
  local g
  for g in ${BRAVO_GRANTS[@]+"${BRAVO_GRANTS[@]}"}; do
    pause; rest admin PUT "/repos/$O/${g%%:*}/collaborators/ghtwin-bravo" "{\"permission\":\"${g#*:}\"}"; expect 204 201
  done
}
bravo_back() {
  invite "$BRAVO_ID"
  rest bravo GET "/user/memberships/orgs/$O"
  rest admin GET "/orgs/$O/invitations"
  # GitHub answered 202 with state active on 2026-12-09; the docs say 200.
  pause; rest bravo PATCH "/user/memberships/orgs/$O" '{"state":"active"}'; must 200 202
  rest admin GET "/orgs/$O/memberships/ghtwin-bravo"
  grants_back
  rest bravo GET "/repos/$O/private-sandbox"
}

charlie_pass() {
  note "REST $API_VERSION: charlie, a flagged pending invitee, tries to accept his invitation"
  rest admin GET "/orgs/$O/invitations"
  local inv; inv=$(last -r '.[] | select(.login == "ghtwin-charlie") | .id')
  pause; rest charlie PATCH "/user/memberships/orgs/$O" '{"state":"active"}'; expect 403 422 200 202
  if [ "$CAPTURE_STATUS" = 200 ] || [ "$CAPTURE_STATUS" = 202 ]; then
    note "REST $API_VERSION: GitHub let the flagged charlie accept: his membership removed, and invited again"
    rest admin GET "/orgs/$O/members"
    pause; rest admin DELETE "/orgs/$O/memberships/ghtwin-charlie"; must 204
    invite "$CHARLIE_ID"
    rest admin GET "/orgs/$O/invitations"
    inv=$(last -r '.[] | select(.login == "ghtwin-charlie") | .id')
  fi
  note "REST $API_VERSION: charlie's invitation cancelled (a member can't), cancelled again, made again"
  pause; rest alpha DELETE "/orgs/$O/invitations/$inv"; expect 403 404
  pause; rest admin DELETE "/orgs/$O/invitations/$inv"; must 204
  rest admin GET "/orgs/$O/invitations"
  rest charlie GET "/user/memberships/orgs/$O"
  rest admin GET "/orgs/$O/memberships/ghtwin-charlie"
  pause; rest admin DELETE "/orgs/$O/invitations/$inv"; expect 204 404
  invite "$CHARLIE_ID"
  rest admin GET "/orgs/$O/invitations"
  rest charlie GET "/user/memberships/orgs/$O"
  note "REST $API_VERSION: charlie's invitation cancelled by removing his membership (a member can't), then made again"
  pause; rest alpha DELETE "/orgs/$O/memberships/ghtwin-charlie"; expect 403 404
  pause; rest admin DELETE "/orgs/$O/memberships/ghtwin-charlie"; must 204
  rest admin GET "/orgs/$O/invitations"
  rest admin GET "/orgs/$O/memberships/ghtwin-charlie"
  invite "$CHARLIE_ID"
  rest admin GET "/orgs/$O/invitations"
}

bravo_pass() {
  note "REST $API_VERSION: bravo converted to an outside collaborator (a member can't), read, then removed as one"
  pause; rest alpha PUT "/orgs/$O/outside_collaborators/ghtwin-bravo"; expect 403 404
  pause; rest admin PUT "/orgs/$O/outside_collaborators/ghtwin-bravo" '{"async":false}'; must 202 204
  rest admin GET "/orgs/$O/outside_collaborators"
  rest admin GET "/orgs/$O/members"
  rest bravo GET "/user/memberships/orgs/$O"
  rest bravo GET "/repos/$O/private-sandbox"
  rest bravo GET "/repos/$O/private-collab"
  rest admin GET "/repos/$O/private-sandbox/collaborators/ghtwin-bravo/permission"
  pause; rest alpha DELETE "/orgs/$O/outside_collaborators/ghtwin-bravo"; expect 403 404
  pause; rest admin DELETE "/orgs/$O/outside_collaborators/ghtwin-bravo"; must 204
  rest admin GET "/orgs/$O/outside_collaborators"
  rest bravo GET "/repos/$O/private-sandbox"
  note "REST $API_VERSION: bravo invited back, accepts, and his grants are restored"
  bravo_back
  note "REST $API_VERSION: bravo removed as a member (a member can't), read, invited back, accepts, his grants restored"
  pause; rest alpha DELETE "/orgs/$O/members/ghtwin-bravo"; expect 403 404
  pause; rest admin DELETE "/orgs/$O/members/ghtwin-bravo"; must 204
  rest admin GET "/orgs/$O/members"
  rest admin GET "/orgs/$O/members/ghtwin-bravo"
  rest bravo GET "/user/memberships/orgs/$O"
  rest admin GET "/orgs/$O/outside_collaborators"
  bravo_back
}

# The invitations name their invitee by user ID, so an answer must give it
# first, or the replay can't send the twin's ID for the same user (charlie's
# profile is hidden while he is flagged: only his own /user shows it).
note "REST 2022-11-28: each persona's own user, for their IDs"
for p in admin alpha bravo charlie; do rest "$p" GET /user; done

for N in 1 2; do
  if [ "$N" = 1 ]; then API_VERSION=2022-11-28; else API_VERSION=2026-03-10; fi
  charlie_pass
  bravo_pass
done
API_VERSION=2022-11-28
echo "captured into $CAPTURE_DIR" >&2
