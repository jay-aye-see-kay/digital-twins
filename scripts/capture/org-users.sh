#!/usr/bin/env bash
# Capture: milestone 1's reads (card 049, part 1): every in-scope read of
# organisations and users in docs/scope/rest.txt, as every viewer the test org
# has today (anon, admin the owner, alpha and bravo members with write,
# charlie the flagged pending invitee standing in for a non-member), in both
# REST API versions, and GraphQL's viewer-dependent fields as the same five.
# Writes nothing. The App viewers and the delta and outsider personas wait for
# card 046 (docs/raw-captures.md#card-049-progress). See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-org-users"
O=$CAPTURE_ORG
VIEWERS=(admin alpha bravo charlie)
# anon has 60 REST requests an hour for the whole machine, so it reads a
# short list: both versions together must stay under that.
reads_anon() { # <n>: 1 for the first version's, 2 for the second's
  local p=anon r=$O/private-sandbox
  rest $p GET "/orgs/$O"
  rest $p GET "/orgs/$O/members"
  rest $p GET "/orgs/$O/members/ghtwin-alpha"
  rest $p GET "/orgs/$O/public_members"
  rest $p GET "/orgs/$O/invitations"
  rest $p GET "/orgs/$O/outside_collaborators"
  rest $p GET "/orgs/$O/repos"
  rest $p GET "/orgs/$O/teams"
  rest $p GET "/users/ghtwin-alpha"
  rest $p GET "/users/ghtwin-alpha/orgs"
  rest $p GET "/users/ghtwin-alpha/repos"
  rest $p GET "/user/$ALPHA_ID"
  rest $p GET "/user"
  rest $p GET "/user/orgs"
  rest $p GET "/user/repos"
  rest $p GET "/repos/$O/sandbox-a"
  rest $p GET "/repos/$O/sandbox-a/collaborators"
  rest $p GET "/repos/$O/sandbox-a/topics"
  rest $p GET "/repos/$O/sandbox-a/teams"
  rest $p GET "/repos/$r"
  rest $p GET "/repos/$r/topics"
  rest $p GET "/search/users?q=ghtwin-alpha"
  rest $p GET "/search/repositories?q=org:$O"
  rest $p GET "/meta"
  rest $p GET "/zen"
  if [ "$1" = 1 ]; then
    rest $p GET "/organizations?per_page=1"
    rest $p GET "/users?per_page=1"
    rest $p GET "/users/ghtwin-alpha/hovercard"
  fi
}

# An invitation id and an App-free user id to read by.
rest admin GET "/orgs/$O/invitations"
INV=$(last -r '.[0].id // 1')
ALPHA_ID=$(lab_id alpha 362317378)
ORG_DBID=$(lab_id org:ghtwin-lab 362307611)

reads_org() { # <viewer>
  local p=$1
  rest "$p" GET "/orgs/$O"
  rest "$p" GET "/orgs/nobody-ghtwin-lab-404"
  rest "$p" GET "/orgs/$O/members"
  rest "$p" GET "/orgs/$O/members?per_page=1"
  rest "$p" GET "/orgs/$O/members?role=admin"
  rest "$p" GET "/orgs/$O/members/ghtwin-alpha"
  rest "$p" GET "/orgs/$O/members/ghtwin-charlie"
  rest "$p" GET "/orgs/$O/public_members"
  rest "$p" GET "/orgs/$O/public_members/ghtwin-alpha"
  rest "$p" GET "/orgs/$O/memberships/ghtwin-alpha"
  rest "$p" GET "/orgs/$O/memberships/ghtwin-admin"
  rest "$p" GET "/orgs/$O/memberships/ghtwin-charlie"
  rest "$p" GET "/orgs/$O/invitations"
  rest "$p" GET "/orgs/$O/failed_invitations"
  rest "$p" GET "/orgs/$O/invitations/$INV/teams"
  rest "$p" GET "/orgs/$O/outside_collaborators"
  rest "$p" GET "/orgs/$O/blocks"
  rest "$p" GET "/orgs/$O/blocks/ghtwin-charlie"
  rest "$p" GET "/orgs/$O/organization-roles"
  rest "$p" GET "/orgs/$O/organization-roles/1"
  rest "$p" GET "/orgs/$O/installations"
  rest "$p" GET "/orgs/$O/installation"
  rest "$p" GET "/orgs/$O/repos"
  rest "$p" GET "/orgs/$O/repos?type=private"
  rest "$p" GET "/orgs/$O/repos?per_page=2&page=2"
  rest "$p" GET "/orgs/$O/teams"
  rest "$p" GET "/orgs/$O/teams/no-such-team"
  rest "$p" GET "/orgs/$O/teams/no-such-team/members"
  rest "$p" GET "/orgs/$O/teams/no-such-team/invitations"
  rest "$p" GET "/orgs/$O/teams/no-such-team/memberships/ghtwin-alpha"
  rest "$p" GET "/orgs/$O/teams/no-such-team/repos"
  rest "$p" GET "/orgs/$O/teams/no-such-team/teams"
}

reads_users() { # <viewer>
  local p=$1 u
  rest "$p" GET "/organizations"
  rest "$p" GET "/organizations?per_page=1"
  rest "$p" GET "/users?per_page=3"
  rest "$p" GET "/users?since=$((ALPHA_ID - 1))&per_page=3"
  rest "$p" GET "/user/$ALPHA_ID"
  rest "$p" GET "/user/1"
  rest "$p" GET "/users/nobody-ghtwin-404"
  for u in ghtwin-admin ghtwin-alpha ghtwin-charlie; do
    rest "$p" GET "/users/$u"
    rest "$p" GET "/users/$u/orgs"
    rest "$p" GET "/users/$u/hovercard"
    rest "$p" GET "/users/$u/followers"
    rest "$p" GET "/users/$u/following"
    rest "$p" GET "/users/$u/keys"
    rest "$p" GET "/users/$u/social_accounts"
    rest "$p" GET "/users/$u/ssh_signing_keys"
    rest "$p" GET "/users/$u/starred"
    rest "$p" GET "/users/$u/subscriptions"
    rest "$p" GET "/users/$u/repos"
    rest "$p" GET "/users/$u/installation"
  done
  rest "$p" GET "/users/ghtwin-alpha/following/ghtwin-bravo"
  rest "$p" GET "/users/ghtwin-alpha/following/ghtwin-admin"
  rest "$p" GET "/users/ghtwin-alpha/hovercard?subject_type=organization&subject_id=$ORG_DBID"
  rest "$p" GET "/search/users?q=ghtwin+in:login"
  rest "$p" GET "/search/users?q=ghtwin-alpha"
  rest "$p" GET "/search/repositories?q=org:$O"
  rest "$p" GET "/search/repositories?q=org:$O+sandbox"
  rest "$p" GET "/search/repositories"
  rest "$p" GET "/meta"
  rest "$p" GET "/octocat"
  rest "$p" GET "/versions"
  rest "$p" GET "/zen"
  rest "$p" GET "/rate_limit"
}

reads_self() { # <viewer>
  local p=$1
  rest "$p" GET "/user"
  rest "$p" GET "/user/orgs"
  rest "$p" GET "/user/memberships/orgs"
  rest "$p" GET "/user/memberships/orgs?state=pending"
  rest "$p" GET "/user/memberships/orgs/$O"
  rest "$p" GET "/user/teams"
  rest "$p" GET "/user/blocks"
  rest "$p" GET "/user/blocks/ghtwin-charlie"
  rest "$p" GET "/user/emails"
  rest "$p" GET "/user/public_emails"
  rest "$p" GET "/user/followers"
  rest "$p" GET "/user/following"
  rest "$p" GET "/user/following/ghtwin-alpha"
  rest "$p" GET "/user/keys"
  rest "$p" GET "/user/keys/1"
  rest "$p" GET "/user/social_accounts"
  rest "$p" GET "/user/ssh_signing_keys"
  rest "$p" GET "/user/ssh_signing_keys/1"
  rest "$p" GET "/user/starred"
  rest "$p" GET "/user/starred/$O/sandbox-a"
  rest "$p" GET "/user/subscriptions"
  rest "$p" GET "/user/repos"
  rest "$p" GET "/user/repos?per_page=1"
  rest "$p" GET "/user/repository_invitations"
}

reads_repo() { # <viewer> <repo>
  local p=$1 r=$O/$2
  rest "$p" GET "/repos/$r"
  rest "$p" GET "/repos/$r/forks"
  rest "$p" GET "/repos/$r/teams"
  rest "$p" GET "/repos/$r/topics"
  rest "$p" GET "/repos/$r/collaborators"
  rest "$p" GET "/repos/$r/collaborators/ghtwin-alpha"
  rest "$p" GET "/repos/$r/collaborators/ghtwin-charlie"
  rest "$p" GET "/repos/$r/collaborators/ghtwin-alpha/permission"
  rest "$p" GET "/repos/$r/invitations"
  rest "$p" GET "/repos/$r/subscribers"
  rest "$p" GET "/repos/$r/subscription"
  rest "$p" GET "/repos/$r/stargazers"
  rest "$p" GET "/repos/$r/stargazers/count"
  rest "$p" GET "/repos/$r/stargazers/history"
  rest "$p" GET "/repos/$r/installation"
}

for V in 2022-11-28 2026-03-10; do
  API_VERSION=$V
  note "REST $V: organisation reads, as each viewer"
  for p in "${VIEWERS[@]}"; do reads_org "$p"; done
  note "REST $V: user reads, search and meta, as each viewer"
  for p in "${VIEWERS[@]}"; do reads_users "$p"; done
  note "REST $V: the authenticated user's own reads, as each viewer"
  for p in "${VIEWERS[@]}"; do reads_self "$p"; done
  note "REST $V: repository reads on a public and a private repository, as each viewer"
  for p in "${VIEWERS[@]}"; do
    reads_repo "$p" sandbox-a
    reads_repo "$p" private-sandbox
  done
  note "REST $V: anonymous reads (a short list: 60 an hour)"
  reads_anon $([ "$V" = 2022-11-28 ] && echo 1 || echo 2)
done
API_VERSION=2022-11-28

ORG_Q='id databaseId login name description email location url resourcePath avatarUrl createdAt updatedAt archivedAt
  requiresTwoFactorAuthentication membersCanForkPrivateRepositories viewerIsAMember viewerCanAdminister
  repositories(first: 3) { totalCount nodes { name visibility } }
  membersWithRole(first: 5) { totalCount nodes { login } edges { role node { login } } }
  pendingMembers(first: 5) { totalCount nodes { login } }'
USER_Q='id databaseId login name email url resourcePath avatarUrl createdAt updatedAt isSiteAdmin
  repositories(first: 3) { totalCount nodes { name } } organizations(first: 3) { totalCount nodes { login } }'
REPO_Q='id databaseId name nameWithOwner owner { login __typename } visibility isPrivate description isArchived isEmpty
  defaultBranchRef { name } hasIssuesEnabled createdAt updatedAt pushedAt url viewerPermission viewerCanAdminister
  collaborators(first: 5) { totalCount edges { permission node { login } } }'

note "GraphQL: the types and the viewer-dependent fields, as each viewer"
for p in "${VIEWERS[@]}"; do
  gql "$p" "query Viewer { viewer { $USER_Q } }"
  gql "$p" "query User { user(login: \"ghtwin-alpha\") { $USER_Q } }"
  gql "$p" "query NoUser { user(login: \"nobody-ghtwin-404\") { login } }"
  gql "$p" "query Org { organization(login: \"$O\") { $ORG_Q } }"
  gql "$p" "query NoOrg { organization(login: \"nobody-ghtwin-lab-404\") { login } }"
  gql "$p" "query Owner { a: repositoryOwner(login: \"$O\") { __typename login url } b: repositoryOwner(login: \"ghtwin-alpha\") { __typename login url } }"
  for r in sandbox-a private-sandbox private-collab; do
    gql "$p" "query Repo { repository(owner: \"$O\", name: \"$r\") { $REPO_Q } }"
  done
  gql "$p" "query Missing { repository(owner: \"$O\", name: \"no-such-repo\") { name } }"
  gql "$p" 'query Rate { rateLimit { cost limit nodeCount remaining used resetAt } }'
  gql "$p" "query Teams { organization(login: \"$O\") { teams(first: 5) { totalCount nodes { slug } } } }"
  gql "$p" 'query Topic { topic(name: "github") { name } }'
  gql "$p" "query Resource { resource(url: \"https://github.com/$O\") { __typename ... on Organization { login } } }"
done
gql admin "query Ids { organization(login: \"$O\") { id } user: user(login: \"ghtwin-alpha\") { id } repository(owner: \"$O\", name: \"sandbox-a\") { id } }"
ORG_ID=$(last -r .data.organization.id)
USER_ID=$(last -r .data.user.id)
REPO_ID=$(last -r .data.repository.id)
note "GraphQL: node and nodes by ID, as each viewer"
for p in "${VIEWERS[@]}"; do
  gql "$p" "query Node { node(id: \"$ORG_ID\") { __typename ... on Organization { login } } }"
  gql "$p" "query NodeUser { node(id: \"$USER_ID\") { __typename ... on User { login } } }"
  gql "$p" "query NodeRepo { node(id: \"$REPO_ID\") { __typename ... on Repository { nameWithOwner } } }"
  gql "$p" "query Nodes { nodes(ids: [\"$ORG_ID\", \"$USER_ID\", \"$REPO_ID\"]) { __typename } }"
  gql "$p" 'query BadNode { node(id: "nope") { __typename } }'
done
note "GraphQL: anonymous (refused outright)"
gql anon "query Org { organization(login: \"$O\") { login } }"
gql anon 'query Viewer { viewer { login } }'
gql anon 'query Rate { rateLimit { cost limit remaining } }'
