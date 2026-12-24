#!/usr/bin/env bash
# Capture: token scopes as the persona tokens show them (card 028). The
# X-OAuth-Scopes, X-OAuth-Client-Id and X-Accepted-OAuth-Scopes headers on
# every implemented REST operation but the App's, for a member (alpha), the
# owner (admin) and a non-member (charlie), with a 404 where one is easy to
# reach, and a few anonymously; then GraphQL's INSUFFICIENT_SCOPES for the
# fields that need a scope the tokens lack (user, read:user, user:email for
# everyone; admin:org for alpha).
#
# The persona tokens all have repo and read:org, so what a token without them
# gets is not here (backlog: token-scopes).
#
# Reads only. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

ORG=$CAPTURE_ORG
REPO=$ORG/sandbox-a
RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-scopes"

# Identifiers to read, from sandbox-a's repository-wide lists: a review
# comment (its review and PR) and an issue comment (its issue).
rest alpha GET "/repos/$REPO/pulls/comments?per_page=1&sort=created&direction=asc"
expect 200
REVIEW_COMMENT=$(last -r '.[0].id')
REVIEW=$(last -r '.[0].pull_request_review_id')
PULL=$(last -r '.[0].pull_request_url | split("/") | last')
rest alpha GET "/repos/$REPO/issues/comments?per_page=1&sort=created&direction=asc"
expect 200
ISSUE_COMMENT=$(last -r '.[0].id')
ISSUE=$(last -r '.[0].issue_url | split("/") | last')

# Every implemented REST operation but apps/list-repos-accessible-to-installation,
# which needs an installation token (internal/github/optable).
operations() { # <persona>
  local p=$1
  rest "$p" GET /user
  rest "$p" GET /users/ghtwin-bravo
  rest "$p" GET /users/ghtwin-does-not-exist
  rest "$p" GET "/orgs/$ORG"
  rest "$p" GET /user/orgs
  rest "$p" GET "/orgs/$ORG/members"
  rest "$p" GET "/orgs/$ORG/members/ghtwin-bravo"
  rest "$p" GET "/orgs/$ORG/members/ghtwin-charlie"
  rest "$p" GET "/orgs/$ORG/public_members"
  rest "$p" GET "/orgs/$ORG/public_members/ghtwin-bravo"
  rest "$p" GET "/orgs/$ORG/memberships/ghtwin-bravo"
  rest "$p" GET /user/memberships/orgs
  rest "$p" GET "/user/memberships/orgs/$ORG"
  rest "$p" GET "/orgs/$ORG/invitations"
  rest "$p" GET "/orgs/$ORG/outside_collaborators"
  rest "$p" GET "/repos/$REPO"
  rest "$p" GET "/repos/$ORG/private-sandbox"
  rest "$p" GET "/orgs/$ORG/repos"
  rest "$p" GET /users/ghtwin-bravo/repos
  rest "$p" GET /user/repos
  rest "$p" GET "/repos/$REPO/collaborators"
  rest "$p" GET "/repos/$REPO/collaborators/ghtwin-bravo/permission"
  rest "$p" GET "/repos/$REPO/pulls?state=all&per_page=3"
  rest "$p" GET "/repos/$ORG/private-sandbox/pulls"
  rest "$p" GET "/repos/$REPO/pulls/$PULL"
  rest "$p" GET "/repos/$REPO/pulls/999999"
  rest "$p" GET "/repos/$REPO/pulls/$PULL/files?per_page=3"
  rest "$p" GET "/repos/$REPO/pulls/$PULL/commits?per_page=3"
  rest "$p" GET "/repos/$REPO/pulls/$PULL/requested_reviewers"
  rest "$p" GET "/repos/$REPO/pulls/$PULL/reviews?per_page=3"
  rest "$p" GET "/repos/$REPO/pulls/$PULL/reviews/$REVIEW"
  rest "$p" GET "/repos/$REPO/pulls/$PULL/reviews/$REVIEW/comments?per_page=3"
  rest "$p" GET "/repos/$REPO/pulls/$PULL/comments?per_page=3"
  rest "$p" GET "/repos/$REPO/pulls/comments?per_page=3"
  rest "$p" GET "/repos/$REPO/pulls/comments/$REVIEW_COMMENT"
  rest "$p" GET "/repos/$REPO/pulls/comments/1"
  rest "$p" GET "/repos/$REPO/issues/$ISSUE"
  rest "$p" GET "/repos/$REPO/issues?state=all&per_page=3"
  rest "$p" GET "/repos/$REPO/issues/$ISSUE/comments?per_page=3"
  rest "$p" GET "/repos/$REPO/issues/comments?per_page=3"
  rest "$p" GET "/repos/$REPO/issues/comments/$ISSUE_COMMENT"
  rest "$p" GET "/repos/$REPO/issues/$ISSUE/reactions"
  rest "$p" GET "/repos/$REPO/issues/comments/$ISSUE_COMMENT/reactions"
  rest "$p" GET "/repos/$REPO/pulls/comments/$REVIEW_COMMENT/reactions"
  rest "$p" GET /rate_limit
}

note "rest: accepted scopes, as a member"
operations alpha
note "rest: accepted scopes, as the owner"
operations admin
note "rest: accepted scopes, as a non-member"
operations charlie

note "rest: anonymous"
rest anon GET "/orgs/$ORG"
rest anon GET "/repos/$REPO"
rest anon GET "/repos/$REPO/pulls/$PULL"
rest anon GET "/repos/$REPO/issues/$ISSUE/comments"
rest anon GET "/repos/$ORG/private-sandbox"

# Every implemented field of User, Organization and Repository, so a field
# gated by a scope the token lacks shows up; then the gated fields alone,
# beside allowed ones, two at once, and behind a fragment.
USER_FIELDS='id databaseId login name email url resourcePath avatarUrl createdAt updatedAt isSiteAdmin repositories(first: 1) { totalCount } organizations(first: 1) { totalCount }'
ORG_FIELDS='id databaseId login name description email location url resourcePath avatarUrl createdAt updatedAt archivedAt requiresTwoFactorAuthentication membersCanForkPrivateRepositories viewerIsAMember viewerCanAdminister repositories(first: 1) { totalCount } membersWithRole(first: 1) { totalCount } pendingMembers(first: 1) { totalCount }'
REPO_FIELDS='id databaseId fullDatabaseId name nameWithOwner owner { login } visibility isPrivate description homepageUrl isFork parent { id } isArchived isDisabled isEmpty isTemplate defaultBranchRef { name } hasIssuesEnabled hasWikiEnabled hasProjectsEnabled hasDiscussionsEnabled hasPullRequestsEnabled createdAt updatedAt pushedAt url resourcePath sshUrl viewerPermission viewerCanAdminister collaborators(first: 1) { totalCount }'

graphql() { # <persona>
  local p=$1
  gql "$p" "query ViewerFields { viewer { $USER_FIELDS } }"
  gql "$p" "query UserFields { user(login: \"ghtwin-bravo\") { $USER_FIELDS } }"
  gql "$p" "query OrgFields { organization(login: \"$ORG\") { $ORG_FIELDS } }"
  gql "$p" "query RepoFields { repository(owner: \"$ORG\", name: \"sandbox-a\") { $REPO_FIELDS } }"
  gql "$p" 'query ViewerEmail { viewer { email } }'
  gql "$p" 'query UserEmail { user(login: "ghtwin-bravo") { email } }'
  gql "$p" "query TwoFactor { organization(login: \"$ORG\") { requiresTwoFactorAuthentication } }"
  gql "$p" "query Pending { organization(login: \"$ORG\") { pendingMembers(first: 5) { totalCount nodes { login } } } }"
  gql "$p" "query Mixed { viewer { login } organization(login: \"$ORG\") { login pendingMembers(first: 1) { totalCount } } }"
  gql "$p" "query TwoGated { viewer { email } organization(login: \"$ORG\") { requiresTwoFactorAuthentication } }"
  gql "$p" 'query Fragment { viewer { ...F } } fragment F on User { login email }'
  gql "$p" 'query Unreached { repository(owner: "ghtwin-lab", name: "does-not-exist") { owner { ... on User { email } } } }'
  # Static or at execution: behind an abstract type that does resolve to a
  # User, behind an inline fragment on the field's own type, by node ID.
  gql "$p" 'query OwnerEmail { repositoryOwner(login: "ghtwin-bravo") { login ... on User { email } } }'
  gql "$p" 'query InlineEmail { viewer { login ... on User { email } } }'
  gql "$p" 'query NodeEmail { node(id: "U_kgDOFZi0CQ") { ... on User { email } } }'
  gql "$p" "query OwnerPending { repositoryOwner(login: \"$ORG\") { login ... on Organization { pendingMembers(first: 1) { totalCount } } } }"
  # The same gated field twice, and under an alias.
  gql "$p" 'query EmailTwice { viewer { email } user(login: "ghtwin-bravo") { email } }'
  gql "$p" 'query Aliased { viewer { e: email } }'
}

note "graphql: scopes, as a member"
graphql alpha
note "graphql: scopes, as the owner"
graphql admin
echo "captured into $CAPTURE_DIR"
