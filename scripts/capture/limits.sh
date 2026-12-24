#!/usr/bin/env bash
# Capture: rate limits and conditional requests (card 025). What each request
# costs (REST, GraphQL by query shape, a 404, a 304, GET /rate_limit itself),
# the headers on a 304, which ETags and dates answer 304 (strong, weak, by
# another viewer, anonymous), and GraphQL's rateLimit field: cost, nodeCount,
# dryRun and the node limit.
#
# Reads only, as alpha, bravo and anonymous, on sandbox-a's closed #7 and its
# lists. Spends about 240 of alpha's GraphQL points. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-limits"

header() { jq -r --arg n "$1" '.response.headers[] | select(.[0] == $n) | .[1]' "$CAPTURE_FILE"; }
budget() { rest "$1" GET /rate_limit; expect 200; }

note "rest: what a request costs"
budget alpha
rest alpha GET "/repos/$REPO/pulls/7"
expect 200
ETAG=$(header etag)
MODIFIED=$(header last-modified)
budget alpha
budget alpha
rest alpha GET "/repos/$REPO/pulls/9999"
expect 404
budget alpha

note "conditional: If-None-Match"
HEADER="If-None-Match: $ETAG" rest alpha GET "/repos/$REPO/pulls/7"
expect 200 304
budget alpha
HEADER="If-None-Match: W/$ETAG" rest alpha GET "/repos/$REPO/pulls/7"
expect 200 304
HEADER='If-None-Match: "0000"' rest alpha GET "/repos/$REPO/pulls/7"
expect 200
HEADER="If-None-Match: \"0000\", $ETAG" rest alpha GET "/repos/$REPO/pulls/7"
expect 200 304
HEADER="If-None-Match: *" rest alpha GET "/repos/$REPO/pulls/7"
expect 200 304

note "conditional: If-Modified-Since"
HEADER="If-Modified-Since: $MODIFIED" rest alpha GET "/repos/$REPO/pulls/7"
expect 200 304
HEADER="If-Modified-Since: Sat, 28 Nov 2026 00:00:00 GMT" rest alpha GET "/repos/$REPO/pulls/7"
expect 200 304
HEADER="If-Modified-Since: Fri, 01 Jan 2100 00:00:00 GMT" rest alpha GET "/repos/$REPO/pulls/7"
expect 200 304
budget alpha

note "conditional: lists"
rest alpha GET "/repos/$REPO/pulls/7/comments"
expect 200
HEADER="If-None-Match: $(header etag)" rest alpha GET "/repos/$REPO/pulls/7/comments"
expect 200 304
rest alpha GET "/repos/$REPO/pulls?state=closed&per_page=5"
expect 200
HEADER="If-None-Match: $(header etag)" rest alpha GET "/repos/$REPO/pulls?state=closed&per_page=5"
expect 200 304
rest alpha GET "/repos/$REPO/pulls/7/files?per_page=5"
expect 200
HEADER="If-Modified-Since: $(header last-modified)" rest alpha GET "/repos/$REPO/pulls/7/files?per_page=5"
expect 200 304

note "conditional: another viewer"
rest bravo GET "/repos/$REPO/pulls/7"
expect 200
HEADER="If-None-Match: $ETAG" rest bravo GET "/repos/$REPO/pulls/7"
expect 200 304
rest alpha GET "/repos/$REPO/pulls/7"
expect 200

note "anonymous"
rest anon GET "/repos/$REPO/pulls/7"
expect 200
ANON_ETAG=$(header etag)
HEADER="If-None-Match: $ANON_ETAG" rest anon GET "/repos/$REPO/pulls/7"
expect 200 304
HEADER="If-None-Match: $ETAG" rest anon GET "/repos/$REPO/pulls/7"
expect 200 304
budget anon

RL='rateLimit { limit cost remaining resetAt used nodeCount }'
R='repository(owner: "ghtwin-lab", name: "sandbox-a")'
# deep N: pull requests, their comments, and N reactions on each comment.
deep() { echo "pullRequests(first: 100) { nodes { comments(first: 100) { nodes { reactions(first: $1) { totalCount } } } } }"; }
note "graphql: what a query costs"
gql alpha "query OnlyRate { $RL }"
gql alpha "query Viewer { $RL viewer { login } }"
gql alpha "query NoRate { viewer { login } }"
gql alpha "query AfterNoRate { $RL }"
gql alpha "query Flat { $RL $R { pullRequests(first: 100) { nodes { number } } } }"
gql alpha "query Last { $RL $R { pullRequests(last: 7) { nodes { number } } } }"
gql alpha "query Siblings { $RL $R { pullRequests(first: 10) { totalCount } collaborators(first: 5) { totalCount } open: pullRequests(first: 50) { totalCount } } }"
gql alpha 'query Vars($n: Int!) { rateLimit { cost nodeCount } repository(owner: "ghtwin-lab", name: "sandbox-a") { pullRequests(first: $n) { totalCount } } }' '{"n": 30}'
gql alpha "query TwoDeep { $RL $R { pullRequests(first: 100) { nodes { comments(first: 100) { totalCount } } } } }"
gql alpha "query Half { $RL $R { a: pullRequests(first: 74) { nodes { comments(first: 1) { totalCount } } } b: pullRequests(first: 74) { nodes { comments(first: 1) { totalCount } } } } }"
gql alpha "query UnderHalf { $RL $R { a: pullRequests(first: 74) { nodes { comments(first: 1) { totalCount } } } b: pullRequests(first: 73) { nodes { comments(first: 1) { totalCount } } } } }"
gql alpha "query Wide { $RL $R { pullRequests(first: 50) { nodes { comments(first: 1) { totalCount } reviews(first: 1) { totalCount } commits(first: 1) { totalCount } } } } }"
gql alpha "query ThreeDeepDry { rateLimit(dryRun: true) { limit cost remaining resetAt used nodeCount } $R { $(deep 40) } }"
gql alpha "query AfterDry { $RL }"
gql alpha "query ThreeDeep { $RL $R { $(deep 40) } }"
gql alpha "query TooManyNodes { $RL $R { $(deep 51) } }"
gql alpha "query AfterTooMany { $RL }"
gql alpha "query NodeEdge49 { rateLimit(dryRun: true) { cost nodeCount } $R { $(deep 49) } }"
gql alpha "query NodeEdge50 { rateLimit(dryRun: true) { cost nodeCount } $R { $(deep 50) } }"
gql alpha "query Fragment { $RL $R { ...F ...F } } fragment F on Repository { pullRequests(first: 100) { nodes { comments(first: 100) { totalCount } } } }"
gql alpha "query Errors { $RL $R { pullRequests(first: 101) { totalCount } } }"
gql alpha "query AfterErrors { $RL }"
budget alpha
echo "captured $CAPTURE_DIR"
