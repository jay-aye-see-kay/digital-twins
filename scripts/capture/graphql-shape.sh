#!/usr/bin/env bash
# Capture: where GitHub's field-conflict check (graphql-ruby's FieldsWillMerge,
# the spec's OverlappingFieldsCanBeMerged) stops (card 043, for card 039's
# believed rule). gh's own PullRequestByNumber selects name under User
# (String) and Team (String!), which the spec refuses; gh works on
# github.com, so GitHub is believed not to compare return types under two
# object types, and to keep every check under one parent.
#
# Setup: admin makes a team with read on sandbox-a; alpha opens a PR and
# requests bravo and the team as reviewers. Then, as alpha, gh's query and
# the smallest forms of each case, accepted or refused. Teardown closes the
# PR, deletes its branch and deletes the team. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

ORG=$CAPTURE_ORG
REPO=$ORG/sandbox-a
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/graphql-shape-$RUN
FILE=capture/graphql-shape-$RUN.txt
TEAM_NAME="Capture shape $RUN"
capture_start "$RUN-graphql-shape"
b64() { printf '%s' "$1" | base64 | tr -d '\n'; }

note "setup: a team with read on $REPO"
rest admin POST "/orgs/$ORG/teams" "$(jq -nc --arg n "$TEAM_NAME" '{name: $n, privacy: "closed"}')"
expect 201
TEAM=$(last -r .slug)
rest admin PUT "/orgs/$ORG/teams/$TEAM/repos/$REPO" '{"permission":"pull"}'
expect 204

note "setup: a PR by alpha, bravo and the team requested"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$(last -r .object.sha)" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 $'shape\n')" '{message: "Add the file", branch: $b, content: $c}')"
expect 201
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: graphql shape", head: $h, base: "main"}')"
expect 201
PR=$(last .number)
PR_NODE=$(last -r .node_id)
rest alpha POST "/repos/$REPO/pulls/$PR/requested_reviewers" "$(jq -nc --arg t "$TEAM" '{reviewers: ["ghtwin-bravo"], team_reviewers: [$t]}')"
expect 201
rest alpha GET "/repos/$REPO/pulls/$PR/requested_reviewers"
expect 200

ID=$(jq -nc --arg id "$PR_NODE" '{id: $id}')
q() { # <label> <query> [variables-json]
  note "$1"
  gql alpha "$2" "${3:-$ID}"
}

# gh 2.105.0's query, as gh sends it (GH_DEBUG=api; the twin's
# internal/github/graphql/testdata/gh-queries.json has it too).
q "gh pr view --json reviewRequests, exactly as gh sends it" 'query PullRequestByNumber($owner: String!, $repo: String!, $pr_number: Int!) {
    repository(owner: $owner, name: $repo) {
      pullRequest(number: $pr_number) {reviewRequests(first: 100) {nodes {requestedReviewer {__typename,...on User{login,name},...on Bot{login},...on Team{organization{login}name,slug}}}},state,id,number}
    }
  }' "$(jq -nc --arg o "$ORG" --arg r "${REPO#*/}" --argjson n "$PR" '{owner: $o, pr_number: $n, repo: $r}')"

# Two object types: believed accepted, whatever the shapes.
q "two object types: name String and String!" 'query Shape($id: ID!) { node(id: $id) { ... on PullRequest { reviewRequests(first: 10) { nodes { requestedReviewer { ... on User { name } ... on Team { name } } } } } } }'
q "two object types: different fields, one alias" 'query Fields($id: ID!) { node(id: $id) { ... on PullRequest { reviewRequests(first: 10) { nodes { requestedReviewer { ... on User { x: login } ... on Team { x: slug } } } } } } }'
q "two object types: different fields and nullability" 'query FieldsNull($id: ID!) { node(id: $id) { ... on PullRequest { reviewRequests(first: 10) { nodes { requestedReviewer { ... on User { x: name } ... on Team { x: slug } } } } } } }'
q "two object types: a leaf and an object" 'query LeafObject($id: ID!) { node(id: $id) { ... on PullRequest { reviewRequests(first: 10) { nodes { requestedReviewer { ... on User { x: login } ... on Team { x: organization { login } } } } } } } }'
q "two object types: different arguments" 'query Args($id: ID!) { node(id: $id) { ... on User { r: repositories(first: 1) { totalCount } } ... on Organization { r: repositories(first: 2) { totalCount } } } }'
q "two object types: shapes a level down" 'query Nested($id: ID!) { node(id: $id) { ... on User { r: repository(name: "sandbox-a") { x: name } } ... on Organization { r: repository(name: "sandbox-a") { x: description } } } }'

# One parent: believed refused, in graphql-ruby's words (validation 068
# captured two different fields on viewer).
q "one type twice: different fields, String and String!" 'query OneType { viewer { ... on User { x: name } ... on User { x: login } } }' '{}'
# (An interface field and its object's differing in nullability can't be asked:
# no interface field in GitHub's schema is typed differently by an implementer.)
q "an interface and an object: different fields" 'query InterfaceObject($id: ID!) { node(id: $id) { ... on Node { x: id } ... on PullRequest { x: title } } }'
q "one parent: different arguments" 'query OneArgs { viewer { r: repositories(first: 1) { totalCount } r: repositories(first: 2) { totalCount } } }' '{}'
q "one parent: shapes a level down" 'query OneNested { viewer { r: repository(name: "sandbox-a") { x: name } r: repository(name: "sandbox-a") { x: description } } }' '{}'

# Variables (card 043, review fixes 2026-12-02): a non-null item where a list
# is expected (the spec and the twin refuse it), and where a mismatch inside a
# fragment is reported (the twin: at the argument in the fragment, once per
# operation that reaches it).
q "variable: IssueState! where [IssueState!] is expected" 'query ListDim($s: IssueState!) { repository(owner: "ghtwin-lab", name: "sandbox-a") { issues(first: 1, states: $s) { totalCount } } }' '{"s":"OPEN"}'
q "variable: [IssueState!]! where [IssueState!] is expected" 'query ListOk($s: [IssueState!]!) { repository(owner: "ghtwin-lab", name: "sandbox-a") { issues(first: 1, states: $s) { totalCount } } }' '{"s":["OPEN"]}'
q "variable: mismatch inside a fragment, operation first" 'query FragAfter($s: String) { viewer { ...F } } fragment F on User { repositories(first: $s) { totalCount } }' '{}'
q "variable: mismatch inside a fragment, fragment first" 'fragment F on User { repositories(first: $s) { totalCount } } query FragBefore($s: String) { viewer { ...F } }' '{}'
FRAG2='query FragOne($s: String) { viewer { ...F } } query FragTwo($s: String) { viewer { ...F } } fragment F on User { repositories(first: $s) { totalCount } }'
FRAG3='query FragGood($s: Int) { viewer { ...F } } query FragBad($s: String) { viewer { ...F } } fragment F on User { repositories(first: $s) { totalCount } }'
OPNAME=FragOne q "variable: mismatch inside a fragment, two operations reach it, first named" "$FRAG2" '{}'
OPNAME=FragTwo q "variable: the same, second named" "$FRAG2" '{}'
OPNAME=FragGood q "variable: a fragment reached by a good and a bad operation, good named" "$FRAG3" '{}'
OPNAME=FragBad q "variable: the same, bad named" "$FRAG3" '{}'
q "variable: two operations, no operationName" "$FRAG2" '{}'
FRAG4='fragment F on User { repositories(first: $s) { totalCount } } query FragBefore1($s: String) { viewer { ...F } } query FragBefore2($s: Int) { viewer { ...F } }'
OPNAME=FragBefore1 q "variable: fragment first, two operations, the bad one named" "$FRAG4" '{}'
OPNAME=FragBefore2 q "variable: fragment first, two operations, the good one named" "$FRAG4" '{}'

FRAG5='query LastBad($s: String) { viewer { ...F } } query LastGood($s: Int) { viewer { ...F } } fragment F on User { repositories(first: $s) { totalCount } }'
FRAG6='query MidBad($s: String) { viewer { ...F } } fragment F on User { repositories(first: $s) { totalCount } } query MidGood($s: Int) { viewer { ...F } }'
FRAG7='query MidGood2($s: Int) { viewer { ...F } } fragment F on User { repositories(first: $s) { totalCount } } query MidBad2($s: String) { viewer { ...F } }'
OPNAME=LastBad q "variable: bad operation, good operation, then the fragment" "$FRAG5" '{}'
OPNAME=LastGood q "variable: the same, the good one named" "$FRAG5" '{}'
OPNAME=MidBad q "variable: bad operation, the fragment, then a good operation" "$FRAG6" '{}'
OPNAME=MidGood q "variable: the same, the good one named" "$FRAG6" '{}'
OPNAME=MidGood2 q "variable: good operation, the fragment, then a bad operation" "$FRAG7" '{}'
OPNAME=Reaches q "variable: an operation that doesn't reach the fragment is bad" 'query Other($s: String) { viewer { login } } query Reaches($s: Int) { viewer { ...F } } fragment F on User { repositories(first: $s) { totalCount } }' '{}'

note "teardown"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
rest admin DELETE "/orgs/$ORG/teams/$TEAM"
expect 204

echo "captured into $CAPTURE_DIR"
