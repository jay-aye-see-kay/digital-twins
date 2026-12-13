#!/usr/bin/env bash
# Capture: milestone 1's writes (card 049, part 1), with a permitted and a
# denied viewer for each and a read after each, in each REST API version
# (1 is 2022-11-28, 2 is 2026-03-10) and then through GraphQL. It runs in
# pieces, one sitting each, each its own capture (captures/<run>-org-writes-
# <piece>), so a refusal from GitHub loses one piece, not the run:
#
#   PIECES="members-2" scripts/capture/org-writes.sh   # one piece
#   PIECES="blocks-1 blocks-2" scripts/capture/org-writes.sh
#
# The pieces, in the order they must run (unset PIECES runs them all, for a
# dry run):
#
#   members-N  organisation membership: a member's role changed and restored,
#              public membership set and removed, the refusals of invitations
#              and member removals (the invitation lifecycle is
#              org-lifecycle.sh's: GitHub allows 50 invitation-type changes
#              per org per 24 hours, role changes included); the org's
#              description and location edited, then restored.
#   create     in 2026-03-10: creating a repository refused (a member, no
#              credentials, a duplicate, invalid names), and the one the
#              later pieces share (cap-writes) created and read as each
#              viewer; in admin's own account, the refusals only.
#   repo-N     the shared repository updated (settings, archived,
#              visibility), topics, collaborators and invitations (bravo
#              added directly, charlie invited and declining, invited and
#              cancelled, invited and accepting, then removed as an outside
#              collaborator), watched, starred; alpha following bravo; the
#              settings put back for the next piece.
#   teams-N    a team and a child team, with a member and the shared
#              repository, then deleted.
#   blocks-N   blocks. profile-N: alpha's profile, keys and social account.
#   graphql    the same writes as mutations, on the shared repository, and
#              changeUserStatus; then, last, the one createRepository (a
#              repository made, refused twice, deleted and read), since
#              GitHub's limit on new repositories may refuse it (2026-12-13:
#              still RATE_LIMITED 3.5 hours after create's creation).
#   delete     in 2026-03-10: the shared repository deleted.
#
# members-1 and the 2022-11-28 creations (in the org and in admin's account)
# were recorded on 2026-12-10 (captures/20261210T031502Z-org-writes, stopped
# by GitHub's content-creation limit at the next creation), so those aren't
# run again. Only two repositories are created (create's and graphql's),
# each in its own sitting: GitHub's secondary limit refused admin's third
# repository in a short time on 2026-12-09 and 2026-12-10, slow or fast.
# Run it with CAPTURE_WRITE_GAP=8 (lib.sh).
#
# 2 invitation-type changes per members piece (alpha made an owner and
# back), and one per repo piece if removing charlie as an outside
# collaborator cancels his org invitation (he is then invited again).
# Tokens: docs/test-org.md "Runbook" (alpha needs admin:public_key,
# admin:ssh_signing_key, user and write:org; bravo user). Dry-run it first:
# scripts/capture/dry-run.sh (card 087).
#
# Only the owner and members of ghtwin-lab are touched; nothing that exists
# before the run is deleted. An EXIT trap undoes what the failing piece left
# (it uses gh directly, so it saves nothing), except the shared repository,
# which only the delete piece deletes. Each piece checks the org first: alpha
# a plain member, charlie a pending invitee, and the shared repository there
# (or, for create, not yet).
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

ALL_PIECES="members-1 members-2 create repo-1 repo-2 teams-1 teams-2 blocks-1 blocks-2 profile-1 profile-2 graphql delete"
PIECES=${PIECES:-$ALL_PIECES}
for piece in $PIECES; do
  [[ " $ALL_PIECES " == *" $piece "* ]] || { echo "no piece $piece: the pieces are $ALL_PIECES" >&2; exit 1; }
done
O=ghtwin-lab
S=cap-writes # the repository the pieces share, from create to delete
CHARLIE_ID=$(lab_id charlie 362330955)
ALPHA_ID=$(lab_id alpha 362317378)
THROWAWAY=() # repositories to delete on the way out
TEAMS=()     # team slugs to delete on the way out
PIECE=       # the piece running, for the undo

gh_as() { GH_CONFIG_DIR="$HOME/.config/gh-ghtwin/$1" gh "${@:2}"; }

# reset_shared: the shared repository as create left it, after a repo piece
# fails partway (the pass itself puts its settings back as it ends).
reset_shared() {
  local inv
  gh_as admin api -X PATCH "/repos/$O/$S" -F archived=false >/dev/null 2>&1
  gh_as admin api -X PATCH "/repos/$O/$S" --input - >/dev/null 2>&1 <<<'{"visibility":"private","description":"Capture repository.","homepage":"","has_issues":true,"has_projects":true}'
  gh_as admin api -X PUT "/repos/$O/$S/topics" --input - >/dev/null 2>&1 <<<'{"names":[]}'
  gh_as admin api -X DELETE "/repos/$O/$S/collaborators/ghtwin-bravo" >/dev/null 2>&1
  for inv in $(gh_as admin api "/repos/$O/$S/invitations" --jq '.[].id' 2>/dev/null); do
    gh_as admin api -X DELETE "/repos/$O/$S/invitations/$inv" >/dev/null 2>&1
  done
  if gh_as admin api "/orgs/$O/outside_collaborators" --jq '.[].login' 2>/dev/null | grep -qx ghtwin-charlie; then
    gh_as admin api -X DELETE "/orgs/$O/outside_collaborators/ghtwin-charlie" >/dev/null 2>&1
  fi
  gh_as alpha api -X DELETE "/repos/$O/$S/subscription" >/dev/null 2>&1
  gh_as alpha api -X DELETE "/user/starred/$O/$S" >/dev/null 2>&1
}

# undo: what the failing piece may have left; only its own kind of change,
# so a quiet piece makes no write on the way out.
undo() {
  set +e
  local r t
  for r in ${THROWAWAY[@]+"${THROWAWAY[@]}"}; do gh_as admin api -X DELETE "/repos/$O/$r" >/dev/null 2>&1; done
  for t in ${TEAMS[@]+"${TEAMS[@]}"}; do gh_as admin api -X DELETE "/orgs/$O/teams/$t" >/dev/null 2>&1; done
  case $PIECE in
  members-*)
    [ -z "${ORG_PROFILE:-}" ] || gh_as admin api -X PATCH "/orgs/$O" --input - <<<"$ORG_PROFILE" >/dev/null 2>&1
    [ "$(gh_as admin api "/orgs/$O/memberships/ghtwin-alpha" --jq .role 2>/dev/null)" = member ] ||
      gh_as admin api -X PUT "/orgs/$O/memberships/ghtwin-alpha" -f role=member >/dev/null 2>&1
    gh_as alpha api -X DELETE "/orgs/$O/public_members/ghtwin-alpha" >/dev/null 2>&1
    ;;
  repo-*)
    reset_shared
    gh_as alpha api -X DELETE "/user/following/ghtwin-bravo" >/dev/null 2>&1
    ;;
  blocks-*)
    gh_as bravo api -X DELETE "/user/blocks/ghtwin-charlie" >/dev/null 2>&1
    [ -z "${BLOCK_TARGET:-}" ] || gh_as admin api -X DELETE "/orgs/$O/blocks/$BLOCK_TARGET" >/dev/null 2>&1
    ;;
  profile-* | graphql)
    restore_profile # card 080
    gh_as alpha api -X DELETE "/user/following/ghtwin-bravo" >/dev/null 2>&1
    ;;
  esac
  # charlie must end as a pending direct member (and never an active one)
  if gh_as admin api "/orgs/$O/members" --jq '.[].login' 2>/dev/null | grep -qx ghtwin-charlie; then
    gh_as admin api -X DELETE "/orgs/$O/memberships/ghtwin-charlie" >/dev/null 2>&1
  fi
  if ! gh_as admin api "/orgs/$O/invitations" --jq '.[].login' 2>/dev/null | grep -qx ghtwin-charlie; then
    gh_as admin api -X POST "/orgs/$O/invitations" -F invitee_id=$CHARLIE_ID -f role=direct_member >/dev/null 2>&1
  fi
  _capture_cleanup
}

ANON_GETS=0
# The org must be as docs/test-org.md describes before anything changes: GitHub
# allows 50 invitation-type changes (invitations and role changes) per org per
# 24 hours, and a run that dies after a role change can't undo it once the limit
# is spent (2026-12-03: alpha stayed an owner and charlie lost his invitation).
# The shared repository must be there for the pieces after create, and not
# before it.
precondition() { # <piece>
  [ "$(gh_as admin api "/orgs/$O/memberships/ghtwin-alpha" --jq .role)" = member ] || { echo "alpha is not a plain member: restore it first" >&2; exit 1; }
  gh_as admin api "/orgs/$O/invitations" --jq '.[].login' | grep -qx ghtwin-charlie || { echo "charlie has no pending invitation: restore it first" >&2; exit 1; }
  local there=no
  gh_as admin api "/repos/$O/$S" >/dev/null 2>&1 && there=yes
  case $1 in
  create) [ $there = no ] || { echo "$O/$S is already there: create ran (delete it by hand only if create's capture was thrown away)" >&2; exit 1; } ;;
  repo-* | teams-* | graphql | delete) [ $there = yes ] || { echo "$O/$S isn't there: run the create piece first" >&2; exit 1; } ;;
  esac
}
# The org's profile, restored after orgs/update (by the pass and the undo).
# GitHub's PATCH takes "" for a field to clear; believed to read back as
# null, as it was (a recording will say).
ORG_PROFILE=$(gh_as admin api "/orgs/$O" --jq '{description: (.description // ""), location: (.location // "")}')

pause() { sleep 1.3; }
# GitHub blocked content creation with a secondary rate limit at the third
# repository of a run on 2026-12-09 (about 30 writes a minute, under its
# documented 80): each repository or team that must be created waits first.
create_pause() { sleep 20; }

# anon has 60 REST requests an hour for the whole machine: the second pass
# repeats only anonymous writes (the 401s), not its reads.
arest() { # <method> <path> [body]
  if [ "$1" != GET ]; then rest anon "$@"; return; fi
  [ "${N:-1}" = 1 ] && [ "$ANON_GETS" -lt 6 ] || return 0
  ANON_GETS=$((ANON_GETS + 1))
  rest anon "$@"
}

# expect is soft here: an error probe whose status isn't known (GitHub may
# coerce a bad value) is saved whatever it answers. must is lib.sh's.
vrest() { # <viewer> <method> <path>: rest, but anon goes through arest
  if [ "$1" = anon ]; then shift; arest "$@"; else rest "$@"; fi
}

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

# create (2026-03-10 only: 2022-11-28's creations were recorded on 2026-12-10,
# with every viewer's read of the new repository): the one creation of a
# repository in REST, the shared repository.
create_piece() {
  note "REST $API_VERSION: a member can't create a repository; the owner can (the repository the later pieces share); a duplicate, invalid names and no credentials are refused"
  THROWAWAY+=("$S-alpha") # GitHub let a member create one (2026-12-03)
  pause; rest alpha POST "/orgs/$O/repos" "$(jq -nc --arg n "$S-alpha" '{name: $n, private: true}')"; expect 403 404
  pause; arest POST "/orgs/$O/repos" "$(jq -nc --arg n "$S" '{name: $n, private: true}')"; expect 401
  create_pause; rest admin POST "/orgs/$O/repos" "$(jq -nc --arg n "$S" '{name: $n, private: true, description: "Capture repository.", has_wiki: true, auto_init: true}')"; must 201
  pause; rest admin POST "/orgs/$O/repos" "$(jq -nc --arg n "$S" '{name: $n, private: true}')"; expect 422
  rest admin POST "/orgs/$O/repos" '{"name":"","private":true}'; expect 422
  rest admin POST "/orgs/$O/repos" '{"private":true}'; expect 422
  sleep 3
  for p in admin alpha bravo charlie anon; do
    vrest $p GET "/repos/$O/$S"
    vrest $p GET "/repos/$O/$S/collaborators"
  done
  rest admin GET "/orgs/$O/repos?type=private&per_page=100"
  rest alpha GET "/users/ghtwin-admin/repos"
  note "REST $API_VERSION: a repository in the owner's own account: no credentials and an empty name are refused (the creation was recorded in 2022-11-28; each one counts toward GitHub's content-creation limit)"
  arest POST /user/repos '{"name":"cap-u-never"}'; expect 401
  pause; rest admin POST /user/repos '{"name":""}'; expect 422
}

# repo-N: the shared repository's settings, topics, collaborators,
# invitations, watching and starring, and alpha following bravo, put back as
# create left them at the end.
repo_pass() { # <n>
  local R=$S
  note "REST $API_VERSION: update settings: a read member is refused, the owner changes the description, homepage and features"
  pause; rest alpha PATCH "/repos/$O/$R" '{"description":"Not allowed."}'; expect 403 404
  pause; rest admin PATCH "/repos/$O/$R" '{"description":"Capture repository, edited.","homepage":"https://example.com/capture","has_issues":false,"has_projects":false}'; expect 200
  rest alpha GET "/repos/$O/$R"
  rest admin PATCH "/repos/$O/$R" '{"has_issues":"yes"}'; expect 422
  rest admin PATCH "/repos/$O/$R" '{"default_branch":"no-such-branch"}'; expect 422
  note "REST $API_VERSION: archive and unarchive, then visibility public and private again"
  pause; rest admin PATCH "/repos/$O/$R" '{"archived":true}'; expect 200
  rest alpha GET "/repos/$O/$R"
  rest admin PATCH "/repos/$O/$R" '{"description":"While archived."}'; expect 403 422
  pause; rest admin PATCH "/repos/$O/$R" '{"archived":false}'; expect 200
  pause; rest admin PATCH "/repos/$O/$R" '{"visibility":"public"}'; expect 200
  arest GET "/repos/$O/$R"
  rest charlie GET "/repos/$O/$R"
  pause; rest admin PATCH "/repos/$O/$R" '{"visibility":"private"}'; expect 200
  arest GET "/repos/$O/$R"

  note "REST $API_VERSION: topics: a read member is refused, the owner replaces them, an invalid topic is refused"
  pause; rest alpha PUT "/repos/$O/$R/topics" '{"names":["capture"]}'; expect 403 404
  pause; rest admin PUT "/repos/$O/$R/topics" '{"names":["ghtwin","capture"]}'; expect 200
  rest alpha GET "/repos/$O/$R/topics"
  rest admin PUT "/repos/$O/$R/topics" '{"names":["Bad Topic"]}'; expect 422
  rest admin PUT "/repos/$O/$R/topics" "$(jq -nc '{names: [range(21) | "t\(.)"]}')"; expect 422
  pause; rest admin PUT "/repos/$O/$R/topics" '{"names":["Capture","capture","ghtwin"]}'; expect 200 422
  rest alpha GET "/repos/$O/$R"
  pause; rest admin PUT "/repos/$O/$R/topics" '{"names":[]}'; expect 200

  note "REST $API_VERSION: collaborators: bravo added directly (a member), permission changed, then removed; a read member can't add"
  pause; rest alpha PUT "/repos/$O/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'; expect 403 404
  pause; rest admin PUT "/repos/$O/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'; expect 204 201
  rest admin GET "/repos/$O/$R/collaborators"
  rest bravo GET "/repos/$O/$R/collaborators/ghtwin-bravo/permission"
  rest alpha GET "/repos/$O/$R/collaborators/ghtwin-bravo"
  pause; rest admin PUT "/repos/$O/$R/collaborators/ghtwin-bravo" '{"permission":"maintain"}'; expect 204 201
  rest admin GET "/repos/$O/$R/collaborators/ghtwin-bravo/permission"
  pause; rest alpha DELETE "/repos/$O/$R/collaborators/ghtwin-bravo"; expect 403 404
  pause; rest admin DELETE "/repos/$O/$R/collaborators/ghtwin-bravo"; expect 204
  rest admin GET "/repos/$O/$R/collaborators/ghtwin-bravo"
  rest admin DELETE "/repos/$O/$R/collaborators/ghtwin-bravo"; expect 204 404

  note "REST $API_VERSION: charlie invited to the repository, declines; invited again, the owner changes and cancels the invitation"
  pause; rest admin PUT "/repos/$O/$R/collaborators/ghtwin-charlie" '{"permission":"pull"}'; expect 201 204 422
  if [ "$CAPTURE_STATUS" = 201 ]; then
    local inv; inv=$(last -r .id)
    sleep 2
    rest admin GET "/repos/$O/$R/invitations"
    rest alpha GET "/repos/$O/$R/invitations"
    rest charlie GET "/user/repository_invitations"
    pause; rest alpha DELETE "/user/repository_invitations/$inv"; expect 404 403
    pause; rest charlie DELETE "/user/repository_invitations/$inv"; expect 204
    rest charlie GET "/user/repository_invitations"
    rest admin GET "/repos/$O/$R/invitations"
    pause; rest admin PUT "/repos/$O/$R/collaborators/ghtwin-charlie" '{"permission":"push"}'; expect 201
    inv=$(last -r .id)
    pause; rest admin PATCH "/repos/$O/$R/invitations/$inv" '{"permissions":"write"}'; expect 200
    rest admin GET "/repos/$O/$R/invitations"
    rest admin PATCH "/repos/$O/$R/invitations/$inv" '{"permissions":"bogus"}'; expect 422
    pause; rest alpha DELETE "/repos/$O/$R/invitations/$inv"; expect 403 404
    pause; rest admin DELETE "/repos/$O/$R/invitations/$inv"; expect 204
    rest admin GET "/repos/$O/$R/invitations"
    rest admin DELETE "/repos/$O/$R/invitations/$inv"; expect 404
    rest admin GET "/orgs/$O/outside_collaborators"
    note "REST $API_VERSION: charlie invited again, accepts (an outside collaborator), then the owner removes him from the org's repositories"
    pause; rest admin PUT "/repos/$O/$R/collaborators/ghtwin-charlie" '{"permission":"pull"}'; expect 201
    inv=$(last -r .id)
    pause; rest alpha PATCH "/user/repository_invitations/$inv"; expect 404 403
    pause; rest charlie PATCH "/user/repository_invitations/$inv"; expect 204
    rest charlie GET "/user/repository_invitations"
    rest charlie GET "/repos/$O/$R"
    rest admin GET "/repos/$O/$R/collaborators/ghtwin-charlie/permission"
    rest admin GET "/orgs/$O/outside_collaborators"
    pause; rest charlie PATCH "/user/repository_invitations/$inv"; expect 404
    pause; rest alpha DELETE "/orgs/$O/outside_collaborators/ghtwin-charlie"; expect 403 404
    pause; rest admin DELETE "/orgs/$O/outside_collaborators/ghtwin-charlie"; expect 204
    rest admin GET "/orgs/$O/outside_collaborators"
    rest charlie GET "/repos/$O/$R"
    # Believed: removing an outside collaborator leaves his org invitation.
    rest admin GET "/orgs/$O/invitations"
    if ! last -r '.[].login' | grep -qx ghtwin-charlie; then
      note "REST $API_VERSION: the removal cancelled charlie's org invitation: invited again (1 invitation-type change)"
      pause; rest admin POST "/orgs/$O/invitations" "{\"invitee_id\":$CHARLIE_ID,\"role\":\"direct_member\"}"; must 201
    fi
  fi
  rest admin PUT "/repos/$O/$R/collaborators/nobody-ghtwin-404" '{"permission":"pull"}'; expect 404 422
  rest alpha DELETE "/orgs/$O/outside_collaborators/ghtwin-charlie"; expect 403 404
  rest admin DELETE "/orgs/$O/outside_collaborators/ghtwin-charlie"; expect 204 404
  rest alpha PUT "/orgs/$O/outside_collaborators/ghtwin-charlie"; expect 403 404

  note "REST $API_VERSION: watching, starring and following"
  pause; rest alpha PUT "/repos/$O/$R/subscription" '{"subscribed":true}'; expect 200
  rest alpha GET "/repos/$O/$R/subscription"
  rest alpha GET "/repos/$O/$R/subscribers"
  rest alpha GET "/user/subscriptions"
  arest PUT "/repos/$O/$R/subscription" '{"subscribed":true}'; expect 401
  pause; rest alpha DELETE "/repos/$O/$R/subscription"; expect 204
  rest alpha GET "/repos/$O/$R/subscription"
  pause; rest alpha PUT "/user/starred/$O/$R"; expect 204
  rest alpha GET "/user/starred/$O/$R"
  rest bravo GET "/user/starred/$O/$R"
  rest alpha GET "/user/starred"
  rest admin GET "/repos/$O/$R/stargazers"
  rest admin GET "/repos/$O/$R"
  arest PUT "/user/starred/$O/$R"; expect 401
  pause; rest alpha DELETE "/user/starred/$O/$R"; expect 204
  rest alpha GET "/user/starred/$O/$R"
  pause; rest alpha PUT "/user/following/ghtwin-bravo"; expect 204
  rest alpha GET "/user/following"
  rest alpha GET "/user/following/ghtwin-bravo"
  rest bravo GET "/user/followers"
  arest GET "/users/ghtwin-bravo/followers"
  rest alpha GET "/users/ghtwin-alpha/following/ghtwin-bravo"
  rest alpha PUT "/user/following/nobody-ghtwin-404"; expect 404
  pause; rest alpha DELETE "/user/following/ghtwin-bravo"; expect 204
  rest alpha GET "/user/following"

  note "REST $API_VERSION: the settings put back as create left them, for the next piece"
  pause; rest admin PATCH "/repos/$O/$R" '{"description":"Capture repository.","homepage":"","has_issues":true,"has_projects":true}'; expect 200
}

# delete (2026-03-10; 2022-11-28's delete is graphql's): the shared repository.
delete_piece() {
  note "REST $API_VERSION: delete: a read member is refused, the owner deletes the shared repository, then it and a second delete are 404"
  pause; rest alpha DELETE "/repos/$O/$S"; expect 403 404
  pause; rest admin DELETE "/repos/$O/$S"; expect 204
  for p in admin alpha anon; do vrest $p GET "/repos/$O/$S"; done
  rest admin DELETE "/repos/$O/$S"; expect 404
  rest admin GET "/orgs/$O/repos?type=private&per_page=100"
}

team_pass() { # <n>
  local n=$1 T="cap-team-${RUN,,}-$1" C="cap-child-${RUN,,}-$1" R=$S
  TEAMS+=("$C" "$T")
  note "REST $API_VERSION: teams: create (a member is refused), a child team, a member and the shared repository"
  TEAMS+=("$T-alpha") # GitHub let a member create one (2026-12-03)
  pause; rest alpha POST "/orgs/$O/teams" "$(jq -nc --arg n "$T-alpha" '{name: $n}')"; expect 201 403 404
  local alpha_team=; [ "$CAPTURE_STATUS" != 201 ] || alpha_team=$(last -r .slug) # GitHub let her (2026-12-13)
  create_pause; rest admin POST "/orgs/$O/teams" "$(jq -nc --arg n "$T" '{name: $n, description: "Capture team.", privacy: "closed"}')"; must 201
  local tid; tid=$(last -r .id)
  rest admin POST "/orgs/$O/teams" "$(jq -nc --arg n "$T" '{name: $n}')"; expect 422
  create_pause; rest admin POST "/orgs/$O/teams" "$(jq -nc --arg n "$C" --argjson p "$tid" '{name: $n, privacy: "closed", parent_team_id: $p}')"; must 201
  sleep 3
  for p in admin alpha charlie; do
    vrest $p GET "/orgs/$O/teams"
    vrest $p GET "/orgs/$O/teams/$T"
  done
  rest admin GET "/orgs/$O/teams/$T/teams"
  pause; rest alpha PUT "/orgs/$O/teams/$T/memberships/ghtwin-bravo" '{"role":"member"}'; expect 403 404
  pause; rest admin PUT "/orgs/$O/teams/$T/memberships/ghtwin-alpha" '{"role":"member"}'; expect 200
  rest admin GET "/orgs/$O/teams/$T/memberships/ghtwin-alpha"
  rest alpha GET "/orgs/$O/teams/$T/memberships/ghtwin-alpha"
  rest admin GET "/orgs/$O/teams/$T/memberships/ghtwin-bravo"
  rest admin GET "/orgs/$O/teams/$T/members"
  rest alpha GET "/orgs/$O/teams/$T/members"
  rest admin GET "/orgs/$O/teams/$T/invitations"
  rest alpha GET "/user/teams"
  rest bravo GET "/user/teams"
  pause; rest admin PUT "/orgs/$O/teams/$T/repos/$O/$R" '{"permission":"push"}'; expect 204
  rest admin GET "/orgs/$O/teams/$T/repos"
  rest admin GET "/orgs/$O/teams/$T/repos/$O/$R"
  rest alpha GET "/orgs/$O/teams/$T/repos/$O/$R"
  rest admin GET "/repos/$O/$R/teams"
  rest alpha GET "/repos/$O/$R/teams"
  rest alpha GET "/repos/$O/$R/collaborators/ghtwin-alpha/permission"
  pause; rest admin PUT "/orgs/$O/teams/$T/repos/$O/$R" '{"permission":"admin"}'; expect 204
  rest admin GET "/orgs/$O/teams/$T/repos/$O/$R" 
  pause; rest admin PATCH "/orgs/$O/teams/$T" '{"description":"Capture team, edited.","privacy":"secret"}'; expect 200 422
  rest admin GET "/orgs/$O/teams/$T"
  rest alpha PATCH "/orgs/$O/teams/$T" '{"description":"No."}'; expect 403 404
  note "REST $API_VERSION: teams: remove the repository and the member, delete the child and the team"
  pause; rest alpha DELETE "/orgs/$O/teams/$T/repos/$O/$R"; expect 403 404
  pause; rest admin DELETE "/orgs/$O/teams/$T/repos/$O/$R"; expect 204
  rest admin GET "/orgs/$O/teams/$T/repos/$O/$R"
  pause; rest admin DELETE "/orgs/$O/teams/$T/memberships/ghtwin-alpha"; expect 204
  rest admin GET "/orgs/$O/teams/$T/memberships/ghtwin-alpha"
  rest admin GET "/orgs/$O/teams/$T/members"
  pause; rest alpha DELETE "/orgs/$O/teams/$C"; expect 403 404
  pause; rest admin DELETE "/orgs/$O/teams/$C"; expect 204
  pause; rest admin DELETE "/orgs/$O/teams/$T"; expect 204
  rest admin GET "/orgs/$O/teams/$T"
  if [ -n "$alpha_team" ]; then
    note "REST $API_VERSION: teams: alpha deletes the team she made (its maintainer)"
    pause; rest alpha DELETE "/orgs/$O/teams/$alpha_team"; expect 204 403 404
    [ "$CAPTURE_STATUS" = 204 ] || { pause; rest admin DELETE "/orgs/$O/teams/$alpha_team"; expect 204; }
  fi
  rest admin GET "/orgs/$O/teams"
}

member_pass() { # <n>
  note "REST $API_VERSION: a member's role: owner role given and taken back, a member can't, an unknown user and a bad role are refused"
  pause; rest alpha PUT "/orgs/$O/memberships/ghtwin-bravo" '{"role":"admin"}'; expect 403 404
  pause; rest admin PUT "/orgs/$O/memberships/ghtwin-alpha" '{"role":"admin"}'; expect 200
  rest admin GET "/orgs/$O/memberships/ghtwin-alpha"
  rest alpha GET "/user/memberships/orgs/$O"
  rest admin GET "/orgs/$O/members?role=admin"
  rest alpha GET "/orgs/$O"
  rest alpha GET "/orgs/$O/invitations"
  pause; rest admin PUT "/orgs/$O/memberships/ghtwin-alpha" '{"role":"member"}'; expect 200
  rest admin GET "/orgs/$O/memberships/ghtwin-alpha"
  rest admin GET "/orgs/$O/members?role=admin"
  rest admin PUT "/orgs/$O/memberships/ghtwin-alpha" '{"role":"owner"}'; expect 422
  rest admin PUT "/orgs/$O/memberships/nobody-ghtwin-404" '{"role":"member"}'; expect 404 422
  note "REST $API_VERSION: public membership set by its member, refused for another, removed"
  pause; rest admin PUT "/orgs/$O/public_members/ghtwin-alpha"; expect 403
  pause; rest alpha PUT "/orgs/$O/public_members/ghtwin-alpha"; expect 204
  arest GET "/orgs/$O/public_members"
  rest bravo GET "/orgs/$O/members/ghtwin-alpha"
  rest admin GET "/orgs/$O/memberships/ghtwin-alpha"
  pause; rest alpha PUT "/orgs/$O/public_members/ghtwin-alpha"; expect 204
  pause; rest admin DELETE "/orgs/$O/public_members/ghtwin-alpha"; expect 204 403
  arest GET "/orgs/$O/public_members"
  pause; rest alpha DELETE "/orgs/$O/public_members/ghtwin-alpha"; expect 204
  rest alpha PATCH "/user/memberships/orgs/$O" '{"state":"active"}'; expect 200 403 422
  # charlie accepting his own invitation is org-lifecycle.sh's: if GitHub let
  # the flagged account accept, he would be a member for the rest of the run.
  rest charlie GET "/user/memberships/orgs/$O"
  rest bravo PATCH "/user/memberships/orgs/$O" '{"state":"bogus"}'; expect 422
  note "REST $API_VERSION: invitations: only the refusals. Cancelling and re-making charlie's invitation hit GitHub's 'Over invitation rate limit' on 2026-12-03, so the lifecycle waits for the delta and outsider personas"
  rest admin GET "/orgs/$O/invitations"
  pause; rest alpha DELETE "/orgs/$O/memberships/ghtwin-charlie"; expect 403 404
  pause; rest alpha POST "/orgs/$O/invitations" "{\"invitee_id\":$CHARLIE_ID}"; expect 403
  rest admin POST "/orgs/$O/invitations" "{\"invitee_id\":$ALPHA_ID}"; expect 422
  rest admin POST "/orgs/$O/invitations" '{}'; expect 422
  rest admin POST "/orgs/$O/invitations" "{\"invitee_id\":$ALPHA_ID,\"role\":\"bogus\"}"; expect 422
  rest alpha DELETE "/orgs/$O/invitations/1"; expect 403 404
  rest admin DELETE "/orgs/$O/invitations/1"; expect 404
  rest admin GET "/orgs/$O/invitations/1/teams"; expect 404
  note "REST $API_VERSION: removing a member: only the refusals (a removal needs an invitation back: org-lifecycle.sh)"
  pause; rest charlie DELETE "/orgs/$O/members/ghtwin-bravo"; expect 403 404
  pause; rest alpha DELETE "/orgs/$O/members/nobody-ghtwin-404"; expect 403 404
  pause; rest admin DELETE "/orgs/$O/members/nobody-ghtwin-404"; expect 404
  note "REST $API_VERSION: the organisation's profile: a member is refused, the owner edits the description and location, a bad setting is refused, then it is restored"
  pause; rest alpha PATCH "/orgs/$O" '{"description":"Not allowed."}'; expect 403 404
  arest PATCH "/orgs/$O" '{"description":"Not allowed."}'; expect 401
  pause; rest admin PATCH "/orgs/$O" '{"description":"Capture, edited.","location":"Capture"}'; expect 200
  rest alpha GET "/orgs/$O"
  rest admin PATCH "/orgs/$O" '{"default_repository_permission":"bogus"}'; expect 422
  rest admin PATCH "/orgs/$O" '{}'; expect 200 422
  pause; rest admin PATCH "/orgs/$O" "$ORG_PROFILE"; expect 200
  rest admin GET "/orgs/$O"
  gql admin "query Pending { organization(login: \"$O\") { pendingMembers(first: 5) { totalCount nodes { login } } membersWithRole(first: 10) { totalCount } } }"
}

# Blocks (card 078), last in each pass and undone at once: a block cancels
# invitations, so charlie (a pending invitee) is never blocked by the org.
# The viewer's own blocks need a token with the user scope (gh auth refresh
# -s user for bravo); without it every /user/blocks call is a 404, as
# org-users recorded. An organisation's block of a non-member runs only with
# BLOCK_TARGET set to a throwaway account that is no member, collaborator or
# invitee of the org (the delta persona): blocking a persona would break later
# captures.
block_pass() { # <n>
  note "REST $API_VERSION: blocks: the organisation's refusals; bravo blocking and unblocking charlie; the org blocking BLOCK_TARGET if set"
  pause; rest alpha PUT "/orgs/$O/blocks/ghtwin-charlie"; expect 404
  pause; rest admin PUT "/orgs/$O/blocks/ghtwin-bravo"; expect 422
  pause; rest admin PUT "/orgs/$O/blocks/nobody-ghtwin-404"; expect 404 422
  pause; rest admin DELETE "/orgs/$O/blocks/ghtwin-bravo"; expect 404 422
  arest PUT "/orgs/$O/blocks/ghtwin-bravo"
  if [ -n "${BLOCK_TARGET:-}" ]; then
    pause; rest admin PUT "/orgs/$O/blocks/$BLOCK_TARGET"; must 204
    rest admin GET "/orgs/$O/blocks"
    rest admin GET "/orgs/$O/blocks/$BLOCK_TARGET"
    pause; rest admin PUT "/orgs/$O/blocks/$BLOCK_TARGET"; expect 204 422
    pause; rest admin DELETE "/orgs/$O/blocks/$BLOCK_TARGET"; must 204
    rest admin GET "/orgs/$O/blocks/$BLOCK_TARGET"
  fi
  pause; rest bravo PUT "/user/blocks/ghtwin-charlie"; expect 204 404
  rest bravo GET "/user/blocks"
  rest bravo GET "/user/blocks/ghtwin-charlie"
  pause; rest bravo PUT "/user/blocks/ghtwin-charlie"; expect 204 404 422
  pause; rest bravo PUT "/user/blocks/ghtwin-bravo"; expect 404 422
  pause; rest bravo DELETE "/user/blocks/ghtwin-charlie"; expect 204 404
  pause; rest bravo DELETE "/user/blocks/ghtwin-charlie"; expect 404
  rest bravo GET "/user/blocks/ghtwin-charlie"
}

# Profile writes (card 080), as alpha, who ends each pass as she began: her
# profile (saved before the first pass and restored after each, and by the
# EXIT trap), the visibility of her primary address, no new key, social
# account or status. Keys need alpha's token to have admin:public_key and
# admin:ssh_signing_key (gh auth refresh -s
# admin:public_key,admin:ssh_signing_key,user,write:org); without them every
# key write is a 404. charlie's reads of alpha's status are FLAGGED: charlie is a
# pending invitee, not a member, so an organisation-limited status must be
# hidden from him; check the recording says so before using it as evidence.
# NOT YET RUN (card 080 was written on a machine without the test org).
# Only the fields the pass changes are put back: a string field can't be put
# back to null (PATCH takes a string; "" is believed to read back as ""), and
# hireable, never set, reads null, which no PATCH restores, so it isn't sent.
ALPHA_PROFILE=$(gh_as alpha api /user --jq '{bio: (.bio // ""), blog: (.blog // ""), twitter_username}')
ALPHA_VISIBILITY=$(gh_as alpha api /user/emails --jq '.[] | select(.primary) | .visibility // "private"')
KEYDIR=$(mktemp -d)
ssh-keygen -q -t ed25519 -N '' -C ghtwin-capture -f "$KEYDIR/k"
CAPTURE_KEY=$(cut -d' ' -f1,2 "$KEYDIR/k.pub")
rm -rf "$KEYDIR"
# Each step may fail harmlessly (the social account is already gone, say), so
# none stops the run; the profile's is checked.
restore_profile() {
  gh_as alpha api -X PATCH /user --input - <<<"$ALPHA_PROFILE" >/dev/null 2>&1 ||
    echo "could not restore alpha's profile: restore it by hand to $ALPHA_PROFILE" >&2
  gh_as alpha api -X PATCH /user/email/visibility -f visibility="$ALPHA_VISIBILITY" >/dev/null 2>&1 || true
  gh_as alpha api -X DELETE /user/social_accounts --input - <<<'{"account_urls":["https://bsky.app/profile/ghtwin-alpha.test"]}' >/dev/null 2>&1 || true
  gh_as alpha api graphql -f query='mutation { changeUserStatus(input: {}) { status { message } } }' >/dev/null 2>&1 || true
}
profile_pass() { # <n>
  note "REST $API_VERSION: profile writes: alpha's profile changed and restored, her primary address's visibility flipped and restored, a key and a signing key added and deleted, a social account linked and unlinked"
  pause; rest alpha PATCH /user '{"bio":"Capture, edited.","blog":"https://example.com/alpha","twitter_username":null}'; expect 200
  rest alpha GET /user
  rest bravo GET /users/ghtwin-alpha
  pause; rest alpha PATCH /user '{"email":"nobody-ghtwin@example.com"}'; expect 422
  pause; rest alpha PATCH /user '{"bio":5}'; expect 422 200
  arest PATCH /user '{"bio":"No."}'
  pause; rest alpha PATCH /user/email/visibility '{"visibility":"public"}'; expect 200
  pause; rest alpha PATCH /user/email/visibility '{"visibility":"private"}'; expect 200
  pause; rest alpha PATCH /user/email/visibility '{"visibility":"bogus"}'; expect 422
  pause; rest alpha POST /user/keys "{\"title\":\"Capture $N\",\"key\":\"$CAPTURE_KEY\"}"; expect 201 404
  local key; key=$(last -r '.id // empty')
  pause; rest alpha POST /user/keys "{\"title\":\"Again\",\"key\":\"$CAPTURE_KEY\"}"; expect 422 404
  pause; rest alpha POST /user/keys '{"title":"Bad","key":"hello"}'; expect 422 404
  pause; rest alpha POST /user/keys "{\"key\":\"$CAPTURE_KEY\"}"; expect 201 422 404
  rest bravo GET /users/ghtwin-alpha/keys
  [ -z "$key" ] || { pause; rest alpha DELETE "/user/keys/$key"; expect 204; }
  pause; rest bravo DELETE "/user/keys/${key:-1}"; expect 404
  pause; rest alpha POST /user/ssh_signing_keys "{\"title\":\"Capture $N\",\"key\":\"$CAPTURE_KEY\"}"; expect 201 404
  key=$(last -r '.id // empty')
  [ -z "$key" ] || { pause; rest alpha DELETE "/user/ssh_signing_keys/$key"; expect 204; }
  pause; rest alpha POST /user/social_accounts '{"account_urls":["https://bsky.app/profile/ghtwin-alpha.test"]}'; expect 201
  rest bravo GET /users/ghtwin-alpha/social_accounts
  pause; rest alpha POST /user/social_accounts '{"account_urls":["https://bsky.app/profile/ghtwin-alpha.test"]}'; expect 422
  pause; rest alpha DELETE /user/social_accounts '{"account_urls":["https://bsky.app/profile/ghtwin-alpha.test"]}'; expect 204
  pause; rest alpha DELETE /user/social_accounts '{"account_urls":["https://bsky.app/profile/ghtwin-alpha.test"]}'; expect 204 404 422
  restore_profile
}

# graphql: the same writes as mutations, on a repository of its own (the one
# createRepository makes), deleted over REST in 2022-11-28.
graphql_piece() {
  G="cap-gq-${RUN,,}"
  gql admin "query Ids { organization(login: \"$O\") { id } alpha: user(login: \"ghtwin-alpha\") { id } bravo: user(login: \"ghtwin-bravo\") { id } charlie: user(login: \"ghtwin-charlie\") { id } }"
  ORG_ID=$(last -r .data.organization.id)
  ALPHA=$(last -r .data.alpha.id)
  BRAVO=$(last -r .data.bravo.id)
  # The mutations work on the shared repository: GitHub refused a new
  # repository over GraphQL ("created too many repositories, too quickly",
  # RATE_LIMITED) 3.5 hours after the last creation on 2026-12-13, so the one
  # creation is tried last, when everything else is saved.
  gql admin "query Id { repository(owner: \"$O\", name: \"$S\") { id } }"
  GID=$(last -r .data.repository.id)
  [ "$GID" != null ] || { echo "no $S" >&2; exit 1; }
  note "GraphQL: createRepository: a member is refused"
  THROWAWAY+=("$G-alpha")
  pause; gql alpha "mutation Create(\$i: CreateRepositoryInput!) { createRepository(input: \$i) { repository { id name } } }" "$(jq -nc --arg n "$G-alpha" --arg o "$ORG_ID" '{i: {name: $n, ownerId: $o, visibility: "PRIVATE", description: "Capture."}}')"
  RQ="repository(owner: \"$O\", name: \"$S\") { id name description homepageUrl visibility isArchived hasIssuesEnabled hasWikiEnabled updatedAt viewerPermission viewerHasStarred stargazerCount viewerSubscription repositoryTopics(first: 5) { nodes { topic { name } } } collaborators(first: 5) { totalCount edges { permission node { login } } } }"
  for p in admin alpha charlie; do gql $p "query Repo { $RQ }"; done
  note "GraphQL: updateRepository, archive, unarchive, updateTopics"
  pause; gql alpha "mutation Update(\$i: UpdateRepositoryInput!) { updateRepository(input: \$i) { repository { id description } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r, description: "No."}}')"
  pause; gql admin "mutation Update(\$i: UpdateRepositoryInput!) { updateRepository(input: \$i) { repository { id description homepageUrl hasIssuesEnabled hasWikiEnabled updatedAt } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r, description: "Capture, edited.", homepageUrl: "https://example.com/g", hasIssuesEnabled: false, hasWikiEnabled: false}}')"
  gql admin "mutation Update(\$i: UpdateRepositoryInput!) { updateRepository(input: \$i) { repository { id } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r}}')"
  gql admin "query Repo { $RQ }"
  pause; gql alpha "mutation Arch(\$i: ArchiveRepositoryInput!) { archiveRepository(input: \$i) { repository { id isArchived } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r}}')"
  pause; gql admin "mutation Arch(\$i: ArchiveRepositoryInput!) { archiveRepository(input: \$i) { repository { id isArchived updatedAt } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r}}')"
  gql admin "mutation Arch(\$i: ArchiveRepositoryInput!) { archiveRepository(input: \$i) { repository { id isArchived } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r}}')"
  pause; gql admin "mutation Unarch(\$i: UnarchiveRepositoryInput!) { unarchiveRepository(input: \$i) { repository { id isArchived updatedAt } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r}}')"
  pause; gql alpha "mutation Topics(\$i: UpdateTopicsInput!) { updateTopics(input: \$i) { invalidTopicNames repository { id repositoryTopics(first: 5) { nodes { topic { name } } } } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r, topicNames: ["capture"]}}')"
  pause; gql admin "mutation Topics(\$i: UpdateTopicsInput!) { updateTopics(input: \$i) { invalidTopicNames repository { id repositoryTopics(first: 5) { nodes { topic { name } } } } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r, topicNames: ["ghtwin", "Bad Topic"]}}')"
  gql admin "query Repo { $RQ }"
  gql alpha "query Topic { a: topic(name: \"ghtwin\") { id name } b: topic(name: \"GhTwin\") { name } c: topic(name: \"ghtwin-never-a-topic-7d1\") { name } }"
  # card 085: a lab topic's related topics, stars and repositories
  gql alpha "query TopicFields { topic(name: \"ghtwin\") { relatedTopics { name } stargazerCount viewerHasStarred stargazers(first: 5) { totalCount } repositories(first: 5) { totalCount nodes { nameWithOwner } } } }"
  pause; gql admin "mutation Topics(\$i: UpdateTopicsInput!) { updateTopics(input: \$i) { repository { id } } }" "$(jq -nc --arg r "$GID" '{i: {repositoryId: $r, topicNames: []}}')"
  note "GraphQL: stars, subscription and follows"
  pause; gql alpha "mutation Star(\$i: AddStarInput!) { addStar(input: \$i) { starrable { __typename ... on Repository { stargazerCount viewerHasStarred } } } }" "$(jq -nc --arg r "$GID" '{i: {starrableId: $r}}')"
  gql alpha "query Repo { $RQ }"
  pause; gql alpha "mutation Unstar(\$i: RemoveStarInput!) { removeStar(input: \$i) { starrable { __typename ... on Repository { stargazerCount viewerHasStarred } } } }" "$(jq -nc --arg r "$GID" '{i: {starrableId: $r}}')"
  pause; gql alpha "mutation Sub(\$i: UpdateSubscriptionInput!) { updateSubscription(input: \$i) { subscribable { __typename viewerSubscription } } }" "$(jq -nc --arg r "$GID" '{i: {subscribableId: $r, state: "SUBSCRIBED"}}')"
  pause; gql alpha "mutation Sub(\$i: UpdateSubscriptionInput!) { updateSubscription(input: \$i) { subscribable { viewerSubscription } } }" "$(jq -nc --arg r "$GID" '{i: {subscribableId: $r, state: "UNSUBSCRIBED"}}')"
  pause; gql alpha "mutation Follow(\$i: FollowUserInput!) { followUser(input: \$i) { user { login viewerIsFollowing } } }" "$(jq -nc --arg u "$BRAVO" '{i: {userId: $u}}')"
  pause; gql alpha "mutation Unfollow(\$i: UnfollowUserInput!) { unfollowUser(input: \$i) { user { login viewerIsFollowing } } }" "$(jq -nc --arg u "$BRAVO" '{i: {userId: $u}}')"
  note "GraphQL: removeOutsideCollaborator, for a user who isn't one"
  pause; gql alpha "mutation Out(\$i: RemoveOutsideCollaboratorInput!) { removeOutsideCollaborator(input: \$i) { removedUser { login } } }" "$(jq -nc --arg u "$BRAVO" --arg o "$ORG_ID" '{i: {userId: $u, organizationId: $o}}')"
  pause; gql admin "mutation Out(\$i: RemoveOutsideCollaboratorInput!) { removeOutsideCollaborator(input: \$i) { removedUser { login } } }" "$(jq -nc --arg u "$BRAVO" --arg o "$ORG_ID" '{i: {userId: $u, organizationId: $o}}')"
  # card 080: changeUserStatus as alpha, limited to the org (charlie's read is
  # FLAGGED, see profile_pass), then cleared.
  note "GraphQL: changeUserStatus: alpha sets a status limited to the org, read by bravo and charlie, a long message refused, then cleared"
  SQ="user(login: \"ghtwin-alpha\") { status { id emoji emojiHTML message indicatesLimitedAvailability expiresAt createdAt updatedAt organization { login } } }"
  pause; gql alpha "mutation Status(\$i: ChangeUserStatusInput!) { changeUserStatus(input: \$i) { clientMutationId status { id emoji message indicatesLimitedAvailability expiresAt organization { login } user { login } } } }" "$(jq -nc --arg o "$ORG_ID" '{i: {emoji: ":books:", message: "Capturing", limitedAvailability: true, expiresAt: "2030-01-01T00:00:00Z", organizationId: $o, clientMutationId: "cap"}}')"
  for p in alpha bravo charlie; do gql $p "query Status { $SQ }"; done
  gql admin "query Statuses { organization(login: \"$O\") { memberStatuses(first: 10) { totalCount nodes { message user { login } } } } }"
  pause; gql alpha "mutation Status(\$i: ChangeUserStatusInput!) { changeUserStatus(input: \$i) { status { id } } }" "$(jq -nc '{i: {message: ("x" * 81)}}')"
  pause; gql alpha "mutation Status(\$i: ChangeUserStatusInput!) { changeUserStatus(input: \$i) { status { id } } }" '{"i":{}}'
  gql bravo "query Status { $SQ }"
  note "GraphQL: createRepository: the owner creates a repository, a duplicate and a bad visibility are errors, then it is deleted (REST: GraphQL's deleteRepository is out of scope) and read"
  THROWAWAY+=("$G")
  create_pause; gql admin "mutation Create(\$i: CreateRepositoryInput!) { createRepository(input: \$i) { clientMutationId repository { id databaseId name nameWithOwner visibility description isPrivate createdAt updatedAt } } }" "$(jq -nc --arg n "$G" --arg o "$ORG_ID" '{i: {name: $n, ownerId: $o, visibility: "PRIVATE", description: "Capture.", clientMutationId: "cap"}}')"
  NEW=$(last -r .data.createRepository.repository.id)
  [ "$NEW" != null ] || { echo "createRepository failed" >&2; exit 1; }
  gql admin "mutation Create(\$i: CreateRepositoryInput!) { createRepository(input: \$i) { repository { id } } }" "$(jq -nc --arg n "$G" --arg o "$ORG_ID" '{i: {name: $n, ownerId: $o, visibility: "PRIVATE"}}')"
  gql admin "mutation Create(\$i: CreateRepositoryInput!) { createRepository(input: \$i) { repository { id } } }" "$(jq -nc --arg o "$ORG_ID" '{i: {name: "x", ownerId: $o, visibility: "NOPE"}}')"
  gql admin "query Repo { repository(owner: \"$O\", name: \"$G\") { id name visibility description } }"
  pause; rest admin DELETE "/repos/$O/$G"; expect 204
  gql admin "query Repo { repository(owner: \"$O\", name: \"$G\") { id } }"
}

for piece in $PIECES; do
  PIECE=$piece
  RUN=$(date -u +%Y%m%dT%H%M%SZ)
  N=${piece##*-}
  case $N in 1) API_VERSION=2022-11-28 ;; *) N=2 API_VERSION=2026-03-10 ;; esac
  [ "$piece" != graphql ] || { N=1; API_VERSION=2022-11-28; }
  precondition "$piece"
  capture_start "$RUN-org-writes-$piece"
  trap undo EXIT # capture_start's trap is the undo's last step
  echo "== $piece ($API_VERSION): captures/$RUN-org-writes-$piece" >&2
  case $piece in
  members-*) member_pass "$N" ;;
  create) create_piece ;;
  repo-*) repo_pass "$N" ;;
  teams-*) team_pass "$N" ;;
  blocks-*) block_pass "$N" ;;
  profile-*) profile_pass "$N" ;;
  graphql) graphql_piece ;;
  delete) delete_piece ;;
  esac
  echo "== $piece done: $CAPTURE_WRITES writes so far" >&2
  PIECE= THROWAWAY=() TEAMS=() # the piece cleaned up after itself
  _capture_cleanup
done
