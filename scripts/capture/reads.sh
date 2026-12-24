#!/usr/bin/env bash
# Capture: read-only shapes every domain needs (domain.md, AGENTS.md "facts to
# pin down first"): 404 against 403 on private repositories for each kind of
# viewer, bad credentials, unknown routes, page-size edges, rate-limit headers,
# the REST version header, and GraphQL error shapes. Changes nothing on GitHub.
# See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-reads"
ORG=$CAPTURE_ORG

note "private and missing repositories, by viewer"
for who in anon invalid charlie alpha admin; do
  rest "$who" GET "/repos/$ORG/private-sandbox"
  rest "$who" GET "/repos/$ORG/private-sandbox/pulls"
  rest "$who" GET "/repos/$ORG/private-collab"
  rest "$who" GET "/repos/$ORG/does-not-exist"
  gql "$who" 'query Private { a: repository(owner: "ghtwin-lab", name: "private-sandbox") { id visibility } b: repository(owner: "ghtwin-lab", name: "does-not-exist") { id } c: repository(owner: "ghtwin-lab", name: "sandbox-a") { id visibility } }'
done

note "unknown routes and numbers"
rest alpha GET "/repos/$ORG/sandbox-a/not-a-route"
rest alpha GET "/repos/$ORG/sandbox-a/pulls/999999"
rest alpha GET "/repos/$ORG/sandbox-a/issues/comments/1"
rest alpha GET "/orgs/does-not-exist-ghtwin"

note "page sizes and pages"
for q in "per_page=100" "per_page=101" "per_page=0" "per_page=-1" "per_page=abc" "page=0" "page=-1" "page=999" "per_page=1&page=2"; do
  rest alpha GET "/orgs/$ORG/repos?$q"
done
rest alpha GET "/repos/$ORG/sandbox-a/pulls?state=all&per_page=101"
gql alpha 'query First101 { organization(login: "ghtwin-lab") { repositories(first: 101) { totalCount } } }'
gql alpha 'query NoFirst { organization(login: "ghtwin-lab") { repositories { totalCount } } }'
gql alpha 'query FirstAndLast { organization(login: "ghtwin-lab") { repositories(first: 1, last: 1) { totalCount } } }'
gql alpha 'query BadCursor { organization(login: "ghtwin-lab") { repositories(first: 1, after: "not-a-cursor") { totalCount } } }'

note "rate limits"
rest alpha GET /rate_limit
rest anon GET /rate_limit
gql alpha 'query Rate { rateLimit { limit cost remaining resetAt used nodeCount } viewer { login } }'

note "REST API versions"
API_VERSION=2026-03-10 rest alpha GET "/repos/$ORG/sandbox-a"
API_VERSION=1999-01-01 rest alpha GET "/repos/$ORG/sandbox-a"
API_VERSION="" rest alpha GET "/repos/$ORG/sandbox-a"

note "GraphQL errors"
gql alpha 'query UnknownField { viewer { login notAField } }'
gql alpha 'query UnknownArg { viewer { repositories(first: 1, nope: 1) { totalCount } } }'
gql alpha 'query MissingArg { repository(owner: "ghtwin-lab") { id } }'
gql alpha 'query WrongType { repository(owner: "ghtwin-lab", name: 5) { id } }'
gql alpha 'query UnknownType { viewer { ... on NotAType { id } } }'
gql alpha 'query Parse { viewer { login '
gql alpha 'query Vars($n: Int!) { viewer { repositories(first: $n) { totalCount } } }'
gql alpha 'query BadNode { node(id: "not-a-node-id") { id } }'
gql alpha 'query PartialData { viewer { login } repository(owner: "ghtwin-lab", name: "does-not-exist") { id } }'
gql anon 'query Anonymous { viewer { login } }'
echo "captured into $CAPTURE_DIR"
