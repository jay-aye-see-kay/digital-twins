#!/usr/bin/env bash
# Before milestone 1's captures (docs/test-org.md "Runbook"): check each
# persona's token has the scopes the scripts need, put the org back as
# docs/test-org.md describes it (alpha a plain member, charlie a pending
# invitee: the 2026-12-03 leftovers), and refuse to go on while anything a
# capture makes is left over. Idempotent: it changes only what differs, and
# says what it did. Saves nothing (it uses gh directly). At most 2
# invitation-type changes, and none once the org is as it should be.
#
#   scripts/capture/restore-org.sh            # against GitHub
#   scripts/capture/dry-run.sh scripts/capture/restore-org.sh   # the twin
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
O=$CAPTURE_ORG
trap 'rm -rf "${_CAPTURE_GH_HOME:-}"' EXIT

CHARLIE_ID=$(lab_id charlie 362330955)
fail=0
# Scopes: what the scripts need beyond gh's defaults (card 080: alpha's keys
# and profile; her public membership needs write:org; bravo's blocks and
# invitation answer need user).
need() { # <persona> <scope>...
  local have s
  have=$(gh_as "$1" api -i /user | tr -d '\r' | sed -n 's/^[Xx]-[Oo][Aa]uth-[Ss]copes: //p' | tr -d ' ' | tr ',' '\n')
  for s in "${@:2}"; do
    # GitHub lists only the widest of a family: write:org (or admin:org)
    # stands for read:org, so read:org is missing from a write:org token.
    grep -qx "$s" <<<"$have" || { [ "$s" = read:org ] && grep -qxE 'write:org|admin:org' <<<"$have"; } || {
      echo "$1's token lacks $s: GH_CONFIG_DIR=~/.config/gh-ghtwin/$1 gh auth refresh -h github.com -s $(IFS=,; echo "${*:2}")" >&2
      fail=1
    }
  done
}
need admin admin:org delete_repo repo
need alpha repo read:org write:org admin:public_key admin:ssh_signing_key user
need bravo repo read:org user
need charlie repo read:org
[ "$fail" = 0 ] || exit 1

# The org: alpha a plain member, charlie a pending invitee (never a member).
role=$(gh_as admin api "/orgs/$O/memberships/ghtwin-alpha" --jq .role)
if [ "$role" != member ]; then
  echo "alpha is $role: making her a plain member (1 invitation-type change)" >&2
  gh_as admin api -X PUT "/orgs/$O/memberships/ghtwin-alpha" -f role=member --jq .role
fi
if gh_as admin api "/orgs/$O/members?per_page=100" --jq '.[].login' | grep -qx ghtwin-charlie; then
  echo "charlie is a member: that must be undone by hand (docs/test-org.md)" >&2
  exit 1
fi
if ! gh_as admin api "/orgs/$O/invitations?per_page=100" --jq '.[].login' | grep -qx ghtwin-charlie; then
  echo "charlie has no pending invitation: inviting him (1 invitation-type change)" >&2
  gh_as admin api -X POST "/orgs/$O/invitations" -F invitee_id=$CHARLIE_ID -f role=direct_member --jq '.login + " invited, " + .role'
fi
for p in alpha bravo; do
  [ "$(gh_as admin api "/orgs/$O/memberships/ghtwin-$p" --jq .state)" = active ] || {
    echo "$p is not an active member: restore by hand (docs/test-org.md)" >&2
    exit 1
  }
done

# Leftovers a capture makes, which a script's undo should have removed.
left=$(gh_as admin api "/orgs/$O/repos?per_page=100" --jq '.[].name' | grep -E '^cap-' || true)
[ -z "$left" ] || {
  echo "capture repositories left over: $left" >&2
  fail=1
}
left=$(gh_as admin api "/orgs/$O/teams?per_page=100" --jq '.[].slug' | grep -E '^cap-' || true)
[ -z "$left" ] || {
  echo "capture teams left over: $left" >&2
  fail=1
}
left=$(gh_as admin api "/orgs/$O/public_members" --jq '.[].login')
[ -z "$left" ] || {
  echo "public members (membership is private by default): $left" >&2
  fail=1
}
left=$(gh_as admin api "/orgs/$O/outside_collaborators" --jq '.[].login')
[ -z "$left" ] || {
  echo "outside collaborators: $left" >&2
  fail=1
}
for p in alpha bravo; do
  left=$(gh_as "$p" api /user/following --jq '.[].login')
  [ -z "$left" ] || {
    echo "$p follows: $left" >&2
    fail=1
  }
done
[ "$fail" = 0 ] || exit 1
echo "the org is as docs/test-org.md describes it" >&2
