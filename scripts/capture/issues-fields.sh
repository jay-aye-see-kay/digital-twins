#!/usr/bin/env bash
# Capture: milestone 2's GraphQL field by field (card 102): a fixture of one
# richly told issue (and what hangs off it) in a throwaway public repository
# (cap-fld-<run>, with a second to transfer an issue to), then one query per
# type, built by `go run ./cmd/scope queries 2` from the milestone's in-scope
# fields (internal/scope/queries.go: every field the milestone covers, scalars
# as they are, anything else as __typename or totalCount, tested to validate
# against GitHub's schema), sent as each persona that can read it. That is
# card 050's "field-by-field GraphQL read per type", which part 1 read only in
# its core fields; the mutations' payloads are read by issues-graphql.sh.
#
# The fixture gives each timeline event kind a cause by an actor other than
# the issue's author: a rename, labels, assignment, milestones, closes with
# each reason, a duplicate mark, locks, issue types, pins, sub-issues (the
# issue as parent and as child), blocked-by and blocking, cross-references,
# a commit that refers to it, mentions, subscriptions, a deleted comment, a
# pinned comment, edits (userContentEdits), reactions, a transfer, and a pull
# request that closes it (connected and disconnected). Fields of a viewer's
# own (viewerCan*, viewerSubscription) are read as each viewer.
#
# Viewers: admin (the owner), bravo (a collaborator with write), charlie (the
# flagged non-member), alpha (a plain org member with read, the read-only
# member's stand-in, if she is one when the script starts), the reader App's
# installation. NOT the outside collaborator or the writer App (card 046's
# personas: tasks/backlog/new-personas.md) and not UserBlockedEvent, which
# needs the organisation to block someone (it would change milestone 1's org).
#
# An answer the script did not expect is warned about and kept, except a rate
# limit, which stops the run. An EXIT trap deletes both repositories.
#
# Writes and the secondary limit (docs/test-org.md, "Budgeting the writes"):
# every write waits WRITE_GAP seconds (default 6, so at most 10 a minute), the
# script counts its writes and prints the count. The reads are not writes.
# READER_APP=0 leaves the reader App out (it needs 1Password unlocked).
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-issues-fields"
O=ghtwin-lab
LOW=$(printf '%s' "$RUN" | tr 'A-Z' 'a-z')
NAME=cap-fld-$LOW
NAME2=cap-fld2-$LOW
R=$O/$NAME
BAD=0
WRITES=0
CREATED=()
WRITE_GAP=${WRITE_GAP:-6}
READER_APP=${READER_APP:-1}

gh_admin() { GH_CONFIG_DIR="$HOME/.config/gh-ghtwin/admin" gh "$@"; }
undo() {
  set +e
  local r
  for r in ${CREATED[@]+"${CREATED[@]}"}; do gh_admin api -X DELETE "/repos/$O/$r" >/dev/null 2>&1; done
  _capture_cleanup
}
trap undo EXIT

limited() { # stop on a rate limit, except anon's
  [ "$(jq -r .persona "$CAPTURE_FILE")" != anon ] || return 0
  if jq -e '[.. | strings] | any(test("rate limit"; "i"))' "$CAPTURE_LAST" >/dev/null 2>&1 || [ "$CAPTURE_STATUS" = 429 ]; then
    echo "RATE LIMITED at $CAPTURE_FILE: stopping" >&2
    exit 1
  fi
}
want() { # <a|b|...>: warn unless the last REST status is one of them
  local w=${1//,/|}
  limited
  case "|$w|" in *"|$CAPTURE_STATUS|"*) return 0 ;; esac
  echo "WARN status $CAPTURE_STATUS (wanted $w) in $CAPTURE_FILE: $(jq -c '.message // .' "$CAPTURE_LAST" 2>/dev/null | cut -c1-160)" >&2
  BAD=$((BAD + 1))
}
wr() { # <want> <persona> <method> <path> [body]: a REST write, paced and counted
  rest "${@:2}"
  want "$1"
  WRITES=$((WRITES + 1))
  sleep "$WRITE_GAP"
}
rd() { # <want> <persona> GET <path>
  rest "${@:2}"
  want "$1"
}
# gm <persona> <mutation> <selection> <input-json>: a mutation, paced and
# counted, warned about if it has errors.
gm() {
  local op
  op="$(printf '%s' "${2:0:1}" | tr 'a-z' 'A-Z')${2:1}"
  gql "$1" "mutation $op(\$i: ${op}Input!) { $2(input: \$i) { $3 } }" "$(jq -nc --argjson i "$4" '{i: $i}')"
  limited
  if jq -e '.errors' "$CAPTURE_LAST" >/dev/null 2>&1; then
    echo "WARN errors in $CAPTURE_FILE: $(jq -c '.errors' "$CAPTURE_LAST" 2>/dev/null | cut -c1-200)" >&2
    BAD=$((BAD + 1))
  fi
  WRITES=$((WRITES + 1))
  sleep "$WRITE_GAP"
}
j() { jq -nc "$@"; }
num() { last -r '.number // 0'; }
idof() { last -r '.id // 0'; }
nodeof() { last -r '.node_id // ""'; }

note "setup: two public repositories, bravo with write, bravo's rich issue"
wr 201 admin POST "/orgs/$O/repos" "$(j --arg n "$NAME" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository for the field-by-field capture"}')"
CREATED+=("$NAME")
REPO_ID=$(last -r '.node_id')
wr 201 admin POST "/orgs/$O/repos" "$(j --arg n "$NAME2" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository to transfer to"}')"
CREATED+=("$NAME2")
REPO2_ID=$(last -r '.node_id')
wr 201,204 admin PUT "/repos/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'
wr 201,204 admin PUT "/repos/$O/$NAME2/collaborators/ghtwin-bravo" '{"permission":"push"}'
rd 200 admin GET "/orgs/$O/memberships/ghtwin-alpha"
ALPHA=0
if [ "$(last -r '.role // ""')" = member ] && [ "$(last -r '.state // ""')" = active ]; then
  ALPHA=1
else
  echo "alpha is not a plain active member (run restore-org.sh): her reads are left out" >&2
fi
wr 201 admin POST "/repos/$R/milestones" '{"title":"Milestone one","description":"First","due_on":"2027-01-31T00:00:00Z"}'
M1=$(num)
wr 201 admin POST "/repos/$R/milestones" '{"title":"Milestone two"}'
M2=$(num)
wr 201 admin POST "/repos/$R/labels" '{"name":"fld-a","color":"fbca04","description":"A capture label"}'
wr 201 admin POST "/repos/$R/labels" '{"name":"fld-b","color":"0e8a16"}'

note "the rich issue (#1) and the issues around it"
wr 201 bravo POST "/repos/$R/issues" "$(j --argjson m "$M1" '{title:"The rich issue", body:"Opened by a collaborator with write.\n\nMentions @ghtwin-admin.", labels:["bug","fld-a"], assignees:["ghtwin-bravo"], milestone:$m}')"
N1=$(num)
D1=$(idof)
G1=$(nodeof)
wr 201 bravo POST "/repos/$R/issues" '{"title":"A child, to be a sub-issue of the rich issue","body":"x"}'
N2=$(num)
D2=$(idof)
wr 201 bravo POST "/repos/$R/issues" '{"title":"A parent, and what the rich issue blocks","body":"y"}'
N3=$(num)
wr 201 bravo POST "/repos/$R/issues" '{"title":"A duplicate of the rich issue","body":"z"}'
G4=$(nodeof)
wr 201 bravo POST "/repos/$R/issues" '{"title":"An issue to transfer","body":"t"}'
G5=$(nodeof)

note "events by other actors on the rich issue"
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"title":"The rich issue, renamed by the owner"}'
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"body":"Opened by a collaborator with write, edited by the owner.\n\nMentions @ghtwin-admin."}'
wr 200 bravo PATCH "/repos/$R/issues/$N1" '{"body":"Edited again by its author. Mentions @ghtwin-admin and refers to #'"$N2"'."}'
wr 200 admin POST "/repos/$R/issues/$N1/labels" '{"labels":["question"]}'
wr 200 admin DELETE "/repos/$R/issues/$N1/labels/question"
wr 201 admin POST "/repos/$R/issues/$N1/assignees" '{"assignees":["ghtwin-admin"]}'
wr 200 admin DELETE "/repos/$R/issues/$N1/assignees" '{"assignees":["ghtwin-admin"]}'
wr 200 admin PATCH "/repos/$R/issues/$N1" "$(j --argjson m "$M2" '{milestone:$m}')"
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"milestone":null}'
wr 200 admin PATCH "/repos/$R/issues/$N1" "$(j --argjson m "$M1" '{milestone:$m}')"
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"state":"closed","state_reason":"completed"}'
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"state":"open","state_reason":"reopened"}'
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"state":"closed","state_reason":"not_planned"}'
wr 200 bravo PATCH "/repos/$R/issues/$N1" '{"state":"open"}'
wr 204 admin PUT "/repos/$R/issues/$N1/lock" '{"lock_reason":"resolved"}'
wr 204 admin DELETE "/repos/$R/issues/$N1/lock"
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"type":"Task"}'
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"type":"Bug"}'
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"type":null}'
wr 200 admin PATCH "/repos/$R/issues/$N1" '{"type":"Feature"}'
gm admin pinIssue "issue { number isPinned }" "$(j --arg i "$G1" '{issueId:$i}')"
gm admin unpinIssue "issue { number isPinned }" "$(j --arg i "$G1" '{issueId:$i}')"
gm admin pinIssue "issue { number isPinned }" "$(j --arg i "$G1" '{issueId:$i}')"
wr 201 admin POST "/repos/$R/issues/$N1/sub_issues" "$(j --argjson s "$D2" '{sub_issue_id:$s}')"
wr 200 admin DELETE "/repos/$R/issues/$N1/sub_issue" "$(j --argjson s "$D2" '{sub_issue_id:$s}')"
wr 201 admin POST "/repos/$R/issues/$N1/sub_issues" "$(j --argjson s "$D2" '{sub_issue_id:$s}')"
wr 201 admin POST "/repos/$R/issues/$N3/sub_issues" "$(j --argjson s "$D1" '{sub_issue_id:$s}')"
wr 200 admin DELETE "/repos/$R/issues/$N3/sub_issue" "$(j --argjson s "$D1" '{sub_issue_id:$s}')"
wr 201 admin POST "/repos/$R/issues/$N3/sub_issues" "$(j --argjson s "$D1" '{sub_issue_id:$s}')"
wr 201 admin POST "/repos/$R/issues/$N1/dependencies/blocked_by" "$(j --argjson s "$D2" '{issue_id:$s}')"
wr 200 admin DELETE "/repos/$R/issues/$N1/dependencies/blocked_by/$D2"
wr 201 admin POST "/repos/$R/issues/$N1/dependencies/blocked_by" "$(j --argjson s "$D2" '{issue_id:$s}')"
wr 201 admin POST "/repos/$R/issues/$N3/dependencies/blocked_by" "$(j --argjson s "$D1" '{issue_id:$s}')"
wr 200 admin DELETE "/repos/$R/issues/$N3/dependencies/blocked_by/$D1"
wr 201 admin POST "/repos/$R/issues/$N3/dependencies/blocked_by" "$(j --argjson s "$D1" '{issue_id:$s}')"
gm admin closeIssue "issue { number state stateReason }" "$(j --arg i "$G4" --arg d "$G1" '{issueId:$i, stateReason:"DUPLICATE", duplicateIssueId:$d}')"
gm admin unmarkIssueAsDuplicate "clientMutationId" "$(j --arg i "$G4" --arg d "$G1" '{duplicateId:$i, canonicalId:$d}')"
gm admin closeIssue "issue { number state stateReason }" "$(j --arg i "$G4" --arg d "$G1" '{issueId:$i, stateReason:"DUPLICATE", duplicateIssueId:$d}')"

note "comments, a pinned comment, a deleted one, reactions, mentions and cross-references"
wr 201 bravo POST "/repos/$R/issues/$N1/comments" '{"body":"A comment by a collaborator."}'
C1=$(idof)
CG1=$(nodeof)
wr 201 admin POST "/repos/$R/issues/$N1/comments" '{"body":"A comment by the owner, mentioning @ghtwin-bravo."}'
wr 201 bravo POST "/repos/$R/issues/$N1/comments" '{"body":"A comment that is deleted."}'
C3=$(idof)
wr 200 bravo PATCH "/repos/$R/issues/comments/$C1" '{"body":"A comment by a collaborator, edited."}'
wr 200 bravo PATCH "/repos/$R/issues/comments/$C1" '{"body":"A comment by a collaborator, edited twice."}'
wr 200,204,201 admin PUT "/repos/$R/issues/comments/$C1/pin"
wr 204 admin DELETE "/repos/$R/issues/comments/$C1/pin"
wr 200,204,201 admin PUT "/repos/$R/issues/comments/$C1/pin"
wr 204 bravo DELETE "/repos/$R/issues/comments/$C3"
gm admin minimizeComment "minimizedComment { isMinimized minimizedReason }" "$(j --arg i "$CG1" '{subjectId:$i, classifier:"OFF_TOPIC"}')"
gm admin unminimizeComment "unminimizedComment { isMinimized }" "$(j --arg i "$CG1" '{subjectId:$i}')"
wr 201 bravo POST "/repos/$R/issues/$N1/reactions" '{"content":"+1"}'
wr 201 admin POST "/repos/$R/issues/$N1/reactions" '{"content":"heart"}'
wr 201 bravo POST "/repos/$R/issues/comments/$C1/reactions" '{"content":"rocket"}'
wr 201 admin POST "/repos/$R/issues/comments/$C1/reactions" '{"content":"eyes"}'
wr 201 bravo POST "/repos/$R/issues/$N2/comments" "$(j --arg b "Refers to #$N1 and mentions @ghtwin-admin." '{body:$b}')"
wr 201 admin POST "/repos/$R/issues/$N3/comments" "$(j --arg b "Refers to $R#$N1." '{body:$b}')"
wr 201 admin PUT "/repos/$R/contents/cap-fld.txt" "$(j --arg m "Fix #$N1 in a commit on the default branch" --arg c "$(printf 'capture fields\n' | base64 | tr -d '\n')" '{message:$m, content:$c}')"

note "a pull request that closes the rich issue (connected), then does not (disconnected)"
rd 200 admin GET "/repos/$R/git/ref/heads/main"
BASE_SHA=$(last -r '.object.sha // ""')
wr 201 admin POST "/repos/$R/git/refs" "$(j --arg s "$BASE_SHA" '{ref:"refs/heads/fld-branch", sha:$s}')"
wr 201 admin PUT "/repos/$R/contents/fld-branch.txt" "$(j --arg c "$(printf 'branch\n' | base64 | tr -d '\n')" '{message:"A change on a branch", content:$c, branch:"fld-branch"}')"
wr 201 admin POST "/repos/$R/pulls" "$(j --arg b "Closes #$N1." '{title:"A pull request that closes the rich issue", head:"fld-branch", base:"main", body:$b}')"
PN=$(num)
wr 200 admin PATCH "/repos/$R/pulls/$PN" '{"body":"No longer closes anything."}'

note "subscriptions: the viewer's own watch, ignore and unsubscribe"
gm bravo updateSubscription "subscribable { ... on Issue { number viewerSubscription } }" "$(j --arg i "$G1" '{subscribableId:$i, state:"IGNORED"}')"
gm bravo updateSubscription "subscribable { ... on Issue { number viewerSubscription } }" "$(j --arg i "$G1" '{subscribableId:$i, state:"SUBSCRIBED"}')"
gm admin updateSubscription "subscribable { ... on Issue { number viewerSubscription } }" "$(j --arg i "$G1" '{subscribableId:$i, state:"UNSUBSCRIBED"}')"
gm charlie updateSubscription "subscribable { ... on Issue { number viewerSubscription } }" "$(j --arg i "$G1" '{subscribableId:$i, state:"SUBSCRIBED"}')"

note "transfer an issue (the transferred event)"
gm admin transferIssue "issue { number url repository { name } }" "$(j --arg i "$G5" --arg r "$REPO2_ID" '{issueId:$i, repositoryId:$r}')"
TRANSFERRED=$(last -r '.data.transferIssue.issue.number // 1')

note "the field-by-field reads"
rd 200 admin GET "/repos/$R/issues/$N1/timeline?per_page=100"
SEARCH="repo:$R is:issue"
QUERIES=$(cd "$here/../.." && go run ./cmd/scope queries 2)
echo "$QUERIES" | jq -r '.Type' | tr '\n' ' ' >&2
echo >&2
READS=0
while IFS= read -r line; do
  type=$(jq -r .Type <<<"$line")
  query=$(jq -r .Query <<<"$line")
  n=$NAME
  num=$N1
  if [ "$type" = TransferredEvent ]; then
    n=$NAME2
    num=$TRANSFERRED
  fi
  vars=$(jq -nc --arg o "$O" --arg n "$n" --argjson num "$num" --arg q "$SEARCH" --arg rid "$REPO_ID" '{o:$o, n:$n, num:$num, q:$q, rid:$rid}')
  for p in $(jq -r '.Personas[]' <<<"$line"); do
    [ "$p" != alpha ] || [ "$ALPHA" = 1 ] || continue
    [ "$p" != reader-app ] || [ "$READER_APP" = 1 ] || continue
    OPNAME="FieldsOf$type" gql "$p" "$query" "$vars"
    limited
    READS=$((READS + 1))
    # An error is warned about: GitHub should answer every field of the type
    # (the twin answers 'not implemented' for the few it can't yet).
    if jq -e '.errors' "$CAPTURE_LAST" >/dev/null 2>&1; then
      echo "WARN errors reading $type as $p in $CAPTURE_FILE: $(jq -c '[.errors[] | {path, message}]' "$CAPTURE_LAST" 2>/dev/null | cut -c1-240)" >&2
      BAD=$((BAD + 1))
    fi
    sleep 1
  done
done <<<"$QUERIES"

echo "captured $CAPTURE_DIR; $BAD unexpected answers; $WRITES writes at one every ${WRITE_GAP}s; $READS field reads" >&2
