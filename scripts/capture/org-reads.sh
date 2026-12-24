#!/usr/bin/env bash
# Capture: the organisation rules card 011 observed by hand or believed
# (backlog: record-rest-organisation, rest-organisation-extras,
# collaborator-invitations, graphql-permission-sources). Mostly reads; the
# writes are a repository invitation for charlie on private-collab (accepted
# if GitHub lets the flagged account) and its removal. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-org-reads"
O=$CAPTURE_ORG

note "owner-only organisation values and settings"
rest admin GET "/orgs/$O"
rest alpha GET "/orgs/$O"
rest charlie GET "/orgs/$O"
rest admin GET "/orgs/$O/members?filter=2fa_disabled"
rest admin GET "/orgs/$O/members?filter=all&role=admin"
rest admin GET "/orgs/$O/members?role=member"
rest alpha GET "/orgs/$O/members?filter=2fa_disabled"

note "a member with read on a private repository: collaborators"
for p in alpha bravo; do
  rest $p GET "/repos/$O/private-collab"
  rest $p GET "/repos/$O/private-collab/collaborators"
  rest $p GET "/repos/$O/private-collab/collaborators/ghtwin-admin"
  rest $p GET "/repos/$O/private-collab/collaborators/ghtwin-admin/permission"
  rest $p GET "/repos/$O/private-sandbox/collaborators"
  rest $p GET "/repos/$O/sandbox-a/collaborators?affiliation=outside"
  rest $p GET "/repos/$O/sandbox-a/collaborators?affiliation=direct"
done

note "users/{user}/repos type=member, and user/repos since and before"
for u in ghtwin-admin ghtwin-alpha ghtwin-bravo ghtwin-charlie; do
  for p in admin alpha anon; do
    rest $p GET "/users/$u/repos?type=member"
  done
  rest alpha GET "/users/$u/repos?type=all"
done
rest alpha GET "/user/repos?since=2026-11-28T12:00:00Z"
rest alpha GET "/user/repos?before=2026-11-28T12:00:00Z"
rest alpha GET "/user/repos?since=2030-01-01T00:00:00Z"
rest alpha GET "/user/repos?since=nope"
rest alpha GET "/user/repos?since=2026-11-28T12:00:00Z&before=2026-11-28T11:00:00Z"
rest alpha GET "/user/repos?type=member&visibility=all"
rest alpha GET "/user/repos?affiliation=owner&type=all"

note "GraphQL permissionSources and collaborators, as admin and alpha"
for p in admin alpha; do
  for r in sandbox-a private-sandbox private-collab; do
    gql $p "query Sources { repository(owner: \"$O\", name: \"$r\") {
      collaborators(first: 20) { totalCount edges { permission node { login }
        permissionSources { permission source { __typename ... on Organization { login } ... on Repository { nameWithOwner } ... on Team { slug } } } } }
      outside: collaborators(first: 20, affiliation: OUTSIDE) { totalCount }
      direct: collaborators(first: 20, affiliation: DIRECT) { totalCount edges { permission node { login } } } } }"
  done
done

note "invite charlie to private-collab as an outside collaborator"
rest admin PUT "/repos/$O/private-collab/collaborators/ghtwin-charlie" '{"permission":"pull"}'
expect 201 204 422 403
if [ "$CAPTURE_STATUS" = 201 ]; then
  INV=$(last .id)
  sleep 2
  rest admin GET "/repos/$O/private-collab/invitations"
  rest alpha GET "/repos/$O/private-collab/invitations"
  rest charlie GET "/user/repository_invitations"
  rest admin GET "/repos/$O/private-collab/collaborators"
  rest admin GET "/repos/$O/private-collab/collaborators/ghtwin-charlie"
  rest admin GET "/repos/$O/private-collab/collaborators/ghtwin-charlie/permission"
  rest admin GET "/orgs/$O/outside_collaborators"
  rest charlie GET "/repos/$O/private-collab"
  note "charlie accepts"
  rest charlie PATCH "/user/repository_invitations/$INV"
  sleep 3
  rest charlie GET "/repos/$O/private-collab"
  rest charlie GET "/repos/$O/private-collab/collaborators"
  rest charlie GET "/user/repos"
  rest charlie GET "/orgs/$O/repos"
  rest admin GET "/repos/$O/private-collab/collaborators"
  rest admin GET "/repos/$O/private-collab/collaborators?affiliation=outside"
  rest admin GET "/orgs/$O/outside_collaborators"
  rest admin GET "/orgs/$O"
  rest admin GET "/repos/$O/private-collab/invitations"
  gql admin "query Out { repository(owner: \"$O\", name: \"private-collab\") { collaborators(first: 20) { edges { permission node { login }
    permissionSources { permission source { __typename } } } } } organization(login: \"$O\") { membersWithRole(first: 10) { totalCount } } }"
  gql charlie "query Me { repository(owner: \"$O\", name: \"private-collab\") { nameWithOwner viewerPermission viewerCanAdminister } }"
  note "remove charlie (collaborator or invitation)"
  rest admin DELETE "/repos/$O/private-collab/collaborators/ghtwin-charlie"
  rest admin DELETE "/repos/$O/private-collab/invitations/$INV"
  sleep 2
  rest charlie GET "/repos/$O/private-collab"
  rest admin GET "/orgs/$O/outside_collaborators"
  rest admin GET "/repos/$O/private-collab/invitations"
fi
