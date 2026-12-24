#!/usr/bin/env bash
# Capture: milestone 2's GraphQL for plain issues (card 050, part 1), in
# throwaway public repositories of its own (cap-gqli-<run> and a second to
# transfer an issue to): the issue mutations as a permitted and a denied
# viewer, and the reads (Repository.issues with its arguments, Issue and what
# hangs off it, timeline items, search, node) as each viewer. GraphQL has no
# version header, so this runs once.
#
# Viewers: admin (the owner), bravo (a collaborator with write), charlie (the
# flagged non-member), anon (refused outright), alpha (a plain org member with
# read: the read-only member's stand-in, if she is one when the script starts)
# and the reader App's installation (reads, and the mutations it is refused).
# No outside collaborator or writer App (card 046's personas can't be made:
# tasks/backlog/new-personas.md).
#
# The permitted cases card 050's part 1 could not record use bravo's issues and
# comments, which the others can see (charlie's, and admin's, were hidden from
# every other viewer): closeIssue as a duplicate, unmarkIssueAsDuplicate,
# reopenIssue, minimizeComment and unminimizeComment. createIssueType needs
# admin's token to carry admin:org (or write:org), which it checks first.
#
# An answer the script did not expect is warned about and kept, except a rate
# limit, which stops the run. An EXIT trap deletes both repositories.
#
# Writes and the secondary limit (docs/test-org.md, "Budgeting the writes"):
# every write waits WRITE_GAP seconds (default 6, so at most 10 a minute), the
# script counts its writes and prints the count. READER_APP=0 leaves the reader
# App out (it needs 1Password unlocked).
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-issues-graphql"
O=$CAPTURE_ORG
LOW=$(printf '%s' "$RUN" | tr 'A-Z' 'a-z')
NAME=cap-gqli-$LOW
NAME2=cap-gqli2-$LOW
R=$O/$NAME
BAD=0
CREATED=()
WRITES=0
WRITE_GAP=${WRITE_GAP:-6}
READER_APP=${READER_APP:-1}

gh_admin() { gh_as admin "$@"; }
undo() {
  set +e
  local r
  for r in ${CREATED[@]+"${CREATED[@]}"}; do gh_admin api -X DELETE "/repos/$O/$r" >/dev/null 2>&1; done
  _capture_cleanup
}
trap undo EXIT

limited() {
  [ "$(jq -r .persona "$CAPTURE_FILE")" != anon ] || return 0
  if jq -e '[.. | strings] | any(test("rate limit"; "i"))' "$CAPTURE_LAST" >/dev/null 2>&1 || [ "$CAPTURE_STATUS" = 429 ]; then
    echo "RATE LIMITED at $CAPTURE_FILE: stopping" >&2
    exit 1
  fi
}
# gq <persona> <ok|err> <query> [vars]: one query, warned about if it has
# errors and ok was meant, or none and err was. An answer that isn't a 200
# (anon's 403, which has a message and no errors) is an error too.
gq() {
  gql "$1" "$3" "${4:-}"
  limited
  local has
  has=$(jq -r 'if (.errors // null) then "err" else "ok" end' "$CAPTURE_LAST" 2>/dev/null || echo "?")
  [ "$CAPTURE_STATUS" = 200 ] || has=err
  if [ "$has" != "$2" ]; then
    echo "WARN $has (wanted $2, status $CAPTURE_STATUS) in $CAPTURE_FILE: $(jq -c '.errors // .message // .' "$CAPTURE_LAST" 2>/dev/null | cut -c1-200)" >&2
    BAD=$((BAD + 1))
  fi
  sleep "${GQ_GAP:-1}"
}
# gm <persona> <ok|err> <mutation> <selection> <input-json>: one mutation.
gm() {
  local op
  op="$(printf '%s' "${3:0:1}" | tr 'a-z' 'A-Z')${3:1}"
  WRITES=$((WRITES + 1))
  GQ_GAP=$WRITE_GAP gq "$1" "$2" "mutation $op(\$i: ${op}Input!) { $3(input: \$i) { $4 } }" "$(jq -nc --argjson i "$5" '{i: $i}')"
}
j() { jq -nc "$@"; }
rid() { last -r "$1 // \"\""; }

ISSUE_Q='id databaseId number title body bodyText state stateReason closed closedAt createdAt updatedAt lastEditedAt locked activeLockReason url
  author { __typename login } authorAssociation viewerCanUpdate viewerCanReact viewerDidAuthor viewerSubscription
  comments { totalCount } labels(first: 10) { totalCount nodes { id name color } }
  assignees(first: 10) { totalCount nodes { login } } milestone { number title state }
  issueType { name } reactions { totalCount } reactionGroups { content reactors { totalCount } }
  subIssuesSummary { total completed percentCompleted } parent { number } participants { totalCount } isPinned'

note "setup: two public repositories, bravo with write, a label and a milestone"
# admin's token must carry admin:org or write:org for createIssueType.
gh_admin api -i /user | tr -d '\r' | sed -n 's/^[Xx]-[Oo][Aa]uth-[Ss]copes: //p' | tr -d ' ' | tr ',' '\n' | grep -qxE 'admin:org|write:org' || {
  echo "admin's token lacks admin:org (or write:org), which createIssueType needs: GH_CONFIG_DIR=~/.config/gh-ghtwin/admin gh auth refresh -h github.com -s admin:org" >&2
  exit 1
}
# alpha is the read-only member's stand-in, if she is a plain member now.
ALPHA=0
rest admin GET "/orgs/$O/memberships/ghtwin-alpha"
if [ "$(last -r '.role // ""')" = member ] && [ "$(last -r '.state // ""')" = active ]; then
  ALPHA=1
else
  echo "alpha is not a plain active member (run restore-org.sh): her steps are left out" >&2
fi
wrest() { # a REST write of the setup, paced and counted
  rest "$@"
  WRITES=$((WRITES + 1))
  sleep "$WRITE_GAP"
}
wrest admin POST "/orgs/$O/repos" "$(j --arg n "$NAME" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository for the issues GraphQL capture"}')"
CREATED+=("$NAME")
wrest admin POST "/orgs/$O/repos" "$(j --arg n "$NAME2" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository to transfer to"}')"
CREATED+=("$NAME2")
REPO2_NODE=$(last -r '.node_id')
wrest admin PUT "/repos/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'
wrest admin PUT "/repos/$O/$NAME2/collaborators/ghtwin-bravo" '{"permission":"push"}'
rest admin GET "/repos/$R"
REPO=$(last -r '.node_id')
wrest admin POST "/repos/$R/milestones" '{"title":"Milestone one","description":"First","due_on":"2027-01-31T00:00:00Z"}'
MS=$(last -r '.node_id')
gq admin ok 'query Ids($o: String!, $n: String!) { organization(login: $o) { id issueTypes(first: 10) { nodes { id name } } } repository(owner: $o, name: $n) { labels(first: 100) { nodes { id name } } } bravo: user(login: "ghtwin-bravo") { id } admin: user(login: "ghtwin-admin") { id } }' "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
ORG=$(rid .data.organization.id)
BRAVO=$(rid .data.bravo.id)
ADMIN=$(rid .data.admin.id)
BUG=$(last -r '.data.repository.labels.nodes[] | select(.name == "bug") | .id')
DOC=$(last -r '.data.repository.labels.nodes[] | select(.name == "documentation") | .id')
TASK=$(last -r '.data.organization.issueTypes.nodes[] | select(.name == "Task") | .id')
BUGT=$(last -r '.data.organization.issueTypes.nodes[] | select(.name == "Bug") | .id')
gq charlie ok 'query Me { viewer { id } }'
CHARLIE=$(rid .data.viewer.id)

C='clientMutationId'
I="issue { $ISSUE_Q }"

note "createIssue: as each kind of author"
gm bravo ok createIssue "$C $I" "$(j --arg r "$REPO" --arg b "$BUG" --arg u "$BRAVO" --arg m "$MS" '{repositoryId:$r, title:"Bravo'"'"'s issue", body:"Opened by a collaborator.\n\nMentions @ghtwin-admin.", labelIds:[$b], assigneeIds:[$u], milestoneId:$m, clientMutationId:"cap-1"}')"
I1=$(rid .data.createIssue.issue.id)
gm charlie ok createIssue "$C $I" "$(j --arg r "$REPO" '{repositoryId:$r, title:"Charlie'"'"'s issue", body:"Opened by a flagged non-member."}')"
I2=$(rid .data.createIssue.issue.id)
gm admin ok createIssue "$C $I" "$(j --arg r "$REPO" --arg t "$TASK" '{repositoryId:$r, title:"Admin'"'"'s issue with a type", issueTypeId:$t}')"
I3=$(rid .data.createIssue.issue.id)
gm bravo ok createIssue "$C $I" "$(j --arg r "$REPO" '{repositoryId:$r, title:"Bravo'"'"'s second issue, to close as a duplicate", body:"A duplicate of the first."}')"
IB=$(rid .data.createIssue.issue.id)
if [ "$ALPHA" = 1 ]; then
  gm alpha ok createIssue "$C $I" "$(j --arg r "$REPO" '{repositoryId:$r, title:"Alpha'"'"'s issue, opened by a member with read", body:"Opened by a member with read."}')"
  IA=$(rid .data.createIssue.issue.id)
fi
for n in 4 5 6 7; do
  gm admin ok createIssue "$C $I" "$(j --arg r "$REPO" --arg t "Plain issue $n" '{repositoryId:$r, title:$t}')"
  if [ "$n" = 4 ]; then I4=$(rid .data.createIssue.issue.id); fi
done
gm admin err createIssue "$C" "$(j --arg r "$REPO" '{repositoryId:$r, title:""}')"
gm admin err createIssue "$C" '{"repositoryId":"R_not_a_node","title":"x"}'
gm admin err createIssue "$C" "$(j --arg r "$REPO" '{repositoryId:$r, title:"x", milestoneId:"MI_nope"}')"

note "updateIssue and its bump"
gm bravo ok updateIssue "$I" "$(j --arg i "$I1" '{id:$i, title:"Bravo'"'"'s issue, retitled"}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I1" '{id:$i, body:"Edited body."}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I1" '{id:$i, body:"Edited body."}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I1" --arg d "$DOC" '{id:$i, labelIds:[$d]}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I1" --arg u "$ADMIN" '{id:$i, assigneeIds:[$u]}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I1" '{id:$i, milestoneId:null}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I1" --arg t "$BUGT" '{id:$i, issueTypeId:$t}')"
gm charlie ok updateIssue "$I" "$(j --arg i "$I2" '{id:$i, title:"Charlie'"'"'s issue, retitled by its author"}')"
gm charlie err updateIssue "$I" "$(j --arg i "$I1" '{id:$i, title:"charlie edits"}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I3" '{id:$i, state:"CLOSED"}')"
gm bravo ok updateIssue "$I" "$(j --arg i "$I3" '{id:$i, state:"OPEN"}')"
gm bravo err updateIssue "$I" "$(j --arg i "$I1" '{id:$i, title:""}')"

note "closeIssue and reopenIssue"
gm admin ok closeIssue "$I" "$(j --arg i "$I3" '{issueId:$i}')"
gm admin ok closeIssue "$I" "$(j --arg i "$I3" '{issueId:$i, stateReason:"NOT_PLANNED"}')"
gm admin ok reopenIssue "$I" "$(j --arg i "$I3" '{issueId:$i}')"
gm admin ok closeIssue "$I" "$(j --arg i "$I3" '{issueId:$i, stateReason:"COMPLETED"}')"
gm admin ok closeIssue "$I" "$(j --arg i "$IB" --arg d "$I1" '{issueId:$i, stateReason:"DUPLICATE", duplicateIssueId:$d}')"
gm admin ok unmarkIssueAsDuplicate "$C" "$(j --arg i "$IB" --arg d "$I1" '{duplicateId:$i, canonicalId:$d}')"
gm admin ok reopenIssue "$I" "$(j --arg i "$IB" '{issueId:$i}')"
gm admin ok closeIssue "$I" "$(j --arg i "$IB" --arg d "$I1" '{issueId:$i, stateReason:"DUPLICATE", duplicateIssueId:$d}')"
gm bravo ok reopenIssue "$I" "$(j --arg i "$IB" '{issueId:$i}')"
gm admin ok reopenIssue "$I" "$(j --arg i "$I2" '{issueId:$i}')"
gm charlie err closeIssue "$C" "$(j --arg i "$I1" '{issueId:$i}')"
gm charlie ok closeIssue "$I" "$(j --arg i "$I2" '{issueId:$i}')"
gm admin err closeIssue "$C" '{"issueId":"I_nope"}'

note "lockLockable and unlockLockable"
gm admin ok lockLockable "$C lockedRecord { ... on Issue { locked activeLockReason updatedAt } }" "$(j --arg i "$I1" '{lockableId:$i, lockReason:"OFF_TOPIC"}')"
gm admin ok lockLockable "$C lockedRecord { ... on Issue { locked activeLockReason } }" "$(j --arg i "$I1" '{lockableId:$i, lockReason:"TOO_HEATED"}')"
gm charlie err addComment "$C" "$(j --arg i "$I1" '{subjectId:$i, body:"charlie on a locked issue"}')"
gm bravo ok addComment "$C" "$(j --arg i "$I1" '{subjectId:$i, body:"a collaborator comments on a locked issue"}')"
gm charlie err unlockLockable "$C" "$(j --arg i "$I1" '{lockableId:$i}')"
gm admin ok unlockLockable "$C unlockedRecord { ... on Issue { locked activeLockReason updatedAt } }" "$(j --arg i "$I1" '{lockableId:$i}')"
gm admin ok unlockLockable "$C" "$(j --arg i "$I1" '{lockableId:$i}')"
gm admin ok lockLockable "$C" "$(j --arg i "$I1" '{lockableId:$i}')"
gm admin ok unlockLockable "$C" "$(j --arg i "$I1" '{lockableId:$i}')"

COMMENT='commentEdge { cursor node { id databaseId body bodyText createdAt updatedAt lastEditedAt url author { login } authorAssociation isMinimized minimizedReason viewerCanUpdate viewerCanDelete viewerCanMinimize reactions { totalCount } issue { number } } }'
note "comments: add, update, minimize, pin, delete"
gm bravo ok addComment "$C $COMMENT subject { ... on Issue { number comments { totalCount } updatedAt } }" "$(j --arg i "$I1" '{subjectId:$i, body:"A comment by a collaborator."}')"
K1=$(rid .data.addComment.commentEdge.node.id)
gm charlie ok addComment "$C $COMMENT" "$(j --arg i "$I1" '{subjectId:$i, body:"A comment by a flagged non-member."}')"
K2=$(rid .data.addComment.commentEdge.node.id)
gm admin ok addComment "$C $COMMENT" "$(j --arg i "$I1" '{subjectId:$i, body:"A comment by the owner."}')"
K3=$(rid .data.addComment.commentEdge.node.id)
gm admin err addComment "$C" "$(j --arg i "$I1" '{subjectId:$i, body:""}')"
gm bravo ok updateIssueComment "issueComment { id body lastEditedAt updatedAt }" "$(j --arg i "$K1" '{id:$i, body:"An edited comment."}')"
gm charlie err updateIssueComment "$C" "$(j --arg i "$K1" '{id:$i, body:"charlie edits bravo"}')"
gm admin ok minimizeComment "minimizedComment { isMinimized minimizedReason }" "$(j --arg i "$K1" '{subjectId:$i, classifier:"SPAM"}')"
gm admin ok unminimizeComment "unminimizedComment { isMinimized }" "$(j --arg i "$K1" '{subjectId:$i}')"
gm admin ok minimizeComment "minimizedComment { isMinimized minimizedReason }" "$(j --arg i "$K1" '{subjectId:$i, classifier:"OFF_TOPIC"}')"
gm admin ok unminimizeComment "unminimizedComment { isMinimized }" "$(j --arg i "$K1" '{subjectId:$i}')"
gm admin ok minimizeComment "minimizedComment { isMinimized minimizedReason }" "$(j --arg i "$K2" '{subjectId:$i, classifier:"SPAM"}')"
gm admin ok unminimizeComment "unminimizedComment { isMinimized }" "$(j --arg i "$K2" '{subjectId:$i}')"
gm charlie err minimizeComment "$C" "$(j --arg i "$K1" '{subjectId:$i, classifier:"SPAM"}')"
gm admin ok pinIssueComment "issueComment { id isPinned }" "$(j --arg i "$K1" '{issueCommentId:$i}')"
gm admin ok unpinIssueComment "issueComment { id isPinned }" "$(j --arg i "$K1" '{issueCommentId:$i}')"
gm charlie err pinIssueComment "$C" "$(j --arg i "$K1" '{issueCommentId:$i}')"
gm bravo ok deleteIssueComment "$C" "$(j --arg i "$K3" '{id:$i}')"
gm bravo err deleteIssueComment "$C" "$(j --arg i "$K3" '{id:$i}')"
gm charlie ok deleteIssueComment "$C" "$(j --arg i "$K2" '{id:$i}')"
gm bravo ok addComment "$C $COMMENT" "$(j --arg i "$I1" '{subjectId:$i, body:"A comment that stays."}')"
K1=$(rid .data.addComment.commentEdge.node.id)

note "labels"
gm admin ok createLabel "label { id name color description isDefault url }" "$(j --arg r "$REPO" '{repositoryId:$r, name:"gql-a", color:"fbca04", description:"A capture label"}')"
LA=$(rid .data.createLabel.label.id)
gm admin err createLabel "$C" "$(j --arg r "$REPO" '{repositoryId:$r, name:"gql-a", color:"fbca04"}')"
gm charlie err createLabel "$C" "$(j --arg r "$REPO" '{repositoryId:$r, name:"charlie", color:"fbca04"}')"
gm admin ok updateLabel "label { id name color description }" "$(j --arg i "$LA" '{id:$i, name:"gql-a-renamed", color:"c5def5", description:"renamed"}')"
gm admin ok addLabelsToLabelable "labelable { ... on Issue { number updatedAt labels(first: 10) { nodes { name } } } }" "$(j --arg i "$I3" --arg a "$LA" --arg b "$BUG" '{labelableId:$i, labelIds:[$a, $b]}')"
gm admin ok removeLabelsFromLabelable "labelable { ... on Issue { labels(first: 10) { nodes { name } } } }" "$(j --arg i "$I3" --arg a "$LA" '{labelableId:$i, labelIds:[$a]}')"
gm admin ok clearLabelsFromLabelable "labelable { ... on Issue { labels(first: 10) { totalCount } } }" "$(j --arg i "$I3" '{labelableId:$i}')"
gm charlie err addLabelsToLabelable "$C" "$(j --arg i "$I3" --arg b "$BUG" '{labelableId:$i, labelIds:[$b]}')"
gm admin ok addLabelsToLabelable "$C" "$(j --arg i "$I1" --arg a "$LA" '{labelableId:$i, labelIds:[$a]}')"
gm admin ok deleteLabel "$C" "$(j --arg i "$LA" '{id:$i}')"
gm admin err deleteLabel "$C" "$(j --arg i "$LA" '{id:$i}')"

note "assignees"
gm admin ok addAssigneesToAssignable "assignable { ... on Issue { number updatedAt assignees(first: 10) { nodes { login } } } }" "$(j --arg i "$I4" --arg a "$ADMIN" --arg b "$BRAVO" '{assignableId:$i, assigneeIds:[$a, $b]}')"
gm admin ok removeAssigneesFromAssignable "assignable { ... on Issue { assignees(first: 10) { nodes { login } } } }" "$(j --arg i "$I4" --arg b "$BRAVO" '{assignableId:$i, assigneeIds:[$b]}')"
gm admin ok replaceActorsForAssignable "assignable { ... on Issue { assignees(first: 10) { nodes { login } } } }" "$(j --arg i "$I4" --arg b "$BRAVO" '{assignableId:$i, actorIds:[$b]}')"
# a user who can't be assigned is NOT_FOUND (20261203T150556Z-issues-graphql 088)
gm admin err addAssigneesToAssignable "$C" "$(j --arg i "$I4" --arg c "$CHARLIE" '{assignableId:$i, assigneeIds:[$c]}')"
gm charlie err addAssigneesToAssignable "$C" "$(j --arg i "$I4" --arg c "$CHARLIE" '{assignableId:$i, assigneeIds:[$c]}')"

note "reactions"
RX='reaction { id content user { login } } subject { ... on Issue { number reactions { totalCount } } ... on IssueComment { id reactions { totalCount } } } reactionGroups { content reactors { totalCount } }'
gm bravo ok addReaction "$RX" "$(j --arg i "$I1" '{subjectId:$i, content:"THUMBS_UP"}')"
gm bravo ok addReaction "$C" "$(j --arg i "$I1" '{subjectId:$i, content:"THUMBS_UP"}')"
gm charlie ok addReaction "$RX" "$(j --arg i "$I1" '{subjectId:$i, content:"HEART"}')"
gm admin ok addReaction "$RX" "$(j --arg i "$K1" '{subjectId:$i, content:"ROCKET"}')"
gm admin err addReaction "$C" "$(j --arg i "$I1" '{subjectId:$i, content:"BOGUS"}')"
gm bravo ok removeReaction "$C subject { ... on Issue { reactions { totalCount } } }" "$(j --arg i "$I1" '{subjectId:$i, content:"THUMBS_UP"}')"
# a reaction already taken back is FORBIDDEN (097)
gm bravo err removeReaction "$C" "$(j --arg i "$I1" '{subjectId:$i, content:"THUMBS_UP"}')"
gm charlie ok removeReaction "$C" "$(j --arg i "$I1" '{subjectId:$i, content:"HEART"}')"

note "sub-issues, blocked-by, pinned issues"
gm admin ok addSubIssue "issue { number subIssuesSummary { total } } subIssue { number parent { number } }" "$(j --arg i "$I1" --arg s "$I4" '{issueId:$i, subIssueId:$s}')"
gm admin ok addSubIssue "$C" "$(j --arg i "$I1" --arg s "$I3" '{issueId:$i, subIssueId:$s}')"
gm admin err addSubIssue "$C" "$(j --arg i "$I1" --arg s "$I3" '{issueId:$i, subIssueId:$s}')"
gm admin ok reprioritizeSubIssue "issue { number subIssues(first: 10) { nodes { number } } }" "$(j --arg i "$I1" --arg s "$I3" --arg a "$I4" '{issueId:$i, subIssueId:$s, beforeId:$a}')"
gm charlie err addSubIssue "$C" "$(j --arg i "$I1" --arg s "$I3" '{issueId:$i, subIssueId:$s}')"
gm admin ok removeSubIssue "issue { subIssuesSummary { total } }" "$(j --arg i "$I1" --arg s "$I4" '{issueId:$i, subIssueId:$s}')"
gm admin ok removeSubIssue "$C" "$(j --arg i "$I1" --arg s "$I3" '{issueId:$i, subIssueId:$s}')"
gm admin ok addBlockedBy "issue { number blockedBy(first: 10) { nodes { number } } } blockingIssue { number blocking(first: 10) { nodes { number } } }" "$(j --arg i "$I4" --arg b "$I1" '{issueId:$i, blockingIssueId:$b}')"
gm admin err addBlockedBy "$C" "$(j --arg i "$I4" --arg b "$I1" '{issueId:$i, blockingIssueId:$b}')"
gm admin ok removeBlockedBy "issue { number }" "$(j --arg i "$I4" --arg b "$I1" '{issueId:$i, blockingIssueId:$b}')"
gm admin ok pinIssue "issue { number isPinned }" "$(j --arg i "$I1" '{issueId:$i}')"
gm admin ok unpinIssue "issue { number isPinned }" "$(j --arg i "$I1" '{issueId:$i}')"
gm charlie err pinIssue "$C" "$(j --arg i "$I1" '{issueId:$i}')"

note "issue types"
gm admin ok createIssueType "issueType { id name description color isEnabled }" "$(j --arg o "$ORG" '{ownerId:$o, name:"Gql type", description:"A capture type", color:"BLUE", isEnabled:true}')"
IT=$(rid .data.createIssueType.issueType.id)
gm bravo err createIssueType "$C" "$(j --arg o "$ORG" '{ownerId:$o, name:"bravo type", isEnabled:true}')"
gm admin ok updateIssueType "issueType { id name description color }" "$(j --arg i "$IT" '{issueTypeId:$i, name:"Gql type", description:"Described again", color:"GREEN", isEnabled:true}')"
gm admin ok updateIssueIssueType "issue { number issueType { name } updatedAt }" "$(j --arg i "$I4" --arg t "$IT" '{issueId:$i, issueTypeId:$t}')"
gm admin ok updateIssueIssueType "issue { number issueType { name } }" "$(j --arg i "$I4" '{issueId:$i, issueTypeId:null}')"
gm admin ok deleteIssueType "$C" "$(j --arg i "$IT" '{issueTypeId:$i}')"
gm admin err deleteIssueType "$C" "$(j --arg i "$IT" '{issueTypeId:$i}')"

if [ "$ALPHA" = 1 ]; then
  note "alpha, a member with read: what she may do, and what she is refused"
  gm alpha ok updateIssue "$I" "$(j --arg i "$IA" '{id:$i, title:"Alpha'"'"'s issue, retitled by its author"}')"
  gm alpha err updateIssue "$I" "$(j --arg i "$I1" '{id:$i, title:"alpha edits bravo'"'"'s issue"}')"
  gm alpha err closeIssue "$C" "$(j --arg i "$I1" '{issueId:$i}')"
  gm alpha ok closeIssue "$I" "$(j --arg i "$IA" '{issueId:$i}')"
  gm alpha ok reopenIssue "$I" "$(j --arg i "$IA" '{issueId:$i}')"
  gm alpha err lockLockable "$C" "$(j --arg i "$I1" '{lockableId:$i}')"
  gm alpha err addLabelsToLabelable "$C" "$(j --arg i "$I1" --arg b "$BUG" '{labelableId:$i, labelIds:[$b]}')"
  gm alpha err createLabel "$C" "$(j --arg r "$REPO" '{repositoryId:$r, name:"alpha", color:"fbca04"}')"
  gm alpha err pinIssue "$C" "$(j --arg i "$I1" '{issueId:$i}')"
  gm alpha err minimizeComment "$C" "$(j --arg i "$K1" '{subjectId:$i, classifier:"SPAM"}')"
  gm alpha ok addComment "$C $COMMENT" "$(j --arg i "$I1" '{subjectId:$i, body:"A comment by a member with read."}')"
  KA=$(rid .data.addComment.commentEdge.node.id)
  gm alpha ok updateIssueComment "issueComment { id body }" "$(j --arg i "$KA" '{id:$i, body:"Edited by its author."}')"
  gm alpha err updateIssueComment "$C" "$(j --arg i "$K1" '{id:$i, body:"alpha edits bravo"}')"
  gm alpha ok addReaction "$RX" "$(j --arg i "$I1" '{subjectId:$i, content:"EYES"}')"
  gm alpha ok removeReaction "$C" "$(j --arg i "$I1" '{subjectId:$i, content:"EYES"}')"
  gm alpha ok deleteIssueComment "$C" "$(j --arg i "$KA" '{id:$i}')"
  gq alpha ok "query Issue { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 1) { $ISSUE_Q } } }"
  gq alpha ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, states: [OPEN, CLOSED]) { totalCount edges { cursor node { number title state } } } } }"
fi
if [ "$READER_APP" = 1 ]; then
  note "the reader App's installation: reads, and the mutations it is refused"
  gq reader-app ok "query Issue { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 1) { $ISSUE_Q } } }"
  gq reader-app ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, states: [OPEN, CLOSED]) { totalCount edges { cursor node { number title state } } } } }"
  gm reader-app err createIssue "$C" "$(j --arg r "$REPO" '{repositoryId:$r, title:"reader app"}')"
  gm reader-app err updateIssue "$C" "$(j --arg i "$I1" '{id:$i, title:"reader app"}')"
  gm reader-app err addComment "$C" "$(j --arg i "$I1" '{subjectId:$i, body:"reader app"}')"
  gm reader-app err addReaction "$C" "$(j --arg i "$I1" '{subjectId:$i, content:"HEART"}')"
fi

note "reads: Repository.issues and what hangs off it, as each viewer"
LIST='totalCount pageInfo { hasNextPage hasPreviousPage startCursor endCursor } edges { cursor node { number title state stateReason updatedAt } }'
for p in admin bravo charlie; do
  gq $p ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100) { $LIST } } }"
done
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, states: [OPEN, CLOSED]) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, states: [CLOSED], orderBy: {field: UPDATED_AT, direction: DESC}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, orderBy: {field: COMMENTS, direction: DESC}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, orderBy: {field: CREATED_AT, direction: ASC}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, filterBy: {createdBy: \"ghtwin-bravo\"}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, filterBy: {assignee: \"ghtwin-bravo\"}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, filterBy: {mentioned: \"ghtwin-admin\"}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, filterBy: {labels: [\"bug\"]}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, filterBy: {since: \"2099-01-01T00:00:00Z\"}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 100, filterBy: {viewerSubscribed: true}) { $LIST } } }"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 2, states: [OPEN, CLOSED]) { $LIST } } }"
CUR=$(last -r '.data.repository.issues.pageInfo.endCursor')
gq admin ok "query Issues(\$c: String) { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 2, after: \$c, states: [OPEN, CLOSED]) { $LIST } } }" "$(j --arg c "$CUR" '{c:$c}')"
gq admin ok "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(last: 2, states: [OPEN, CLOSED]) { $LIST } } }"
gq admin err "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 101) { $LIST } } }"
gq admin err "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues { $LIST } } }"
gq admin err "query Issues(\$c: String) { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 2, after: \$c) { $LIST } } }" '{"c":"not-a-cursor"}'
gq anon err "query Issues { repository(owner: \"$O\", name: \"$NAME\") { issues(first: 3) { $LIST } } }"
for p in admin bravo charlie; do
  gq $p ok "query Issue { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 1) { $ISSUE_Q } } }"
done
gq admin err "query Issue { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 9999) { number } } }"
gq admin ok "query Issue { repository(owner: \"$O\", name: \"$NAME\") { issueOrPullRequest(number: 1) { __typename ... on Issue { number } } } }"
# issue(number:) of a pull request is NOT_FOUND (147)
gq admin err "query Issue { repository(owner: \"$O\", name: \"sandbox-a\") { issueOrPullRequest(number: 1) { __typename ... on PullRequest { number } } issue(number: 1) { number } } }"
gq admin ok "query Comments { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 1) { comments(first: 2) { totalCount pageInfo { hasNextPage endCursor } nodes { id databaseId body createdAt updatedAt author { login } authorAssociation reactions { totalCount } } } } } }"
gq charlie ok "query Comments { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 1) { comments(last: 1) { nodes { id body } } } } }"
TL='totalCount pageInfo { hasNextPage endCursor } nodes { __typename ... on LabeledEvent { createdAt actor { login } label { name } } ... on UnlabeledEvent { createdAt label { name } } ... on AssignedEvent { createdAt assignee { ... on User { login } } } ... on UnassignedEvent { createdAt } ... on ClosedEvent { createdAt stateReason actor { login } } ... on ReopenedEvent { createdAt stateReason } ... on LockedEvent { createdAt lockReason } ... on UnlockedEvent { createdAt } ... on MilestonedEvent { createdAt milestoneTitle } ... on DemilestonedEvent { milestoneTitle } ... on RenamedTitleEvent { previousTitle currentTitle } ... on IssueComment { id body } ... on IssueTypeAddedEvent { createdAt } ... on SubIssueAddedEvent { createdAt } ... on BlockedByAddedEvent { createdAt } ... on PinnedEvent { createdAt } ... on MarkedAsDuplicateEvent { createdAt } ... on CommentDeletedEvent { createdAt } ... on ReferencedEvent { createdAt } ... on MentionedEvent { createdAt } ... on SubscribedEvent { createdAt } }'
gq admin ok "query Timeline { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 1) { timelineItems(first: 100) { $TL } } } }"
gq bravo ok "query Timeline { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 3) { timelineItems(first: 3, itemTypes: [CLOSED_EVENT, REOPENED_EVENT]) { $TL } } } }"
gq admin ok "query Timeline { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 3) { timelineItems(last: 2) { $TL } } } }"
gq admin ok "query Labels { repository(owner: \"$O\", name: \"$NAME\") { labels(first: 5, orderBy: {field: NAME, direction: ASC}) { totalCount pageInfo { hasNextPage endCursor } nodes { id name color description isDefault } } milestones(first: 5, states: [OPEN, CLOSED]) { totalCount nodes { id number title description state dueOn closed progressPercentage issues(first: 5) { totalCount } } } issueTypes(first: 10) { nodes { id name isEnabled color } } label(name: \"bug\") { name issues(first: 3) { totalCount } } milestone(number: 1) { title } }  }"
gq anon err "query Labels { repository(owner: \"$O\", name: \"$NAME\") { labels(first: 2) { totalCount } } }"
gq admin ok "query Search { search(type: ISSUE, query: \"repo:$R is:issue\", first: 5) { issueCount pageInfo { hasNextPage endCursor } nodes { __typename ... on Issue { number title state } } } }"
gq charlie ok "query Search { search(type: ISSUE, query: \"repo:$R is:issue is:open label:bug\", first: 5) { issueCount nodes { ... on Issue { number } } } }"
gq admin ok 'query Viewer { viewer { issues(first: 3, states: [OPEN, CLOSED]) { totalCount nodes { number repository { nameWithOwner } } } } }'
gq bravo ok "query Org { organization(login: \"$O\") { issueTypes(first: 10) { nodes { name } } } repository(owner: \"$O\", name: \"$NAME\") { issueTypes(first: 10) { nodes { name } } } }"
gq admin ok 'query Node($id: ID!) { node(id: $id) { __typename ... on Issue { number title } } }' "$(j --arg id "$I1" '{id:$id}')"
gq charlie ok 'query Nodes($ids: [ID!]!) { nodes(ids: $ids) { __typename ... on Issue { number title } ... on IssueComment { body } } }' "$(j --arg a "$I1" --arg b "$K1" '{ids:[$a,$b]}')"
gq admin ok "query Private { repository(owner: \"$O\", name: \"private-sandbox\") { issues(first: 3) { totalCount } } }"
gq charlie err "query Private { repository(owner: \"$O\", name: \"private-sandbox\") { issues(first: 3) { totalCount } } }"

note "transferIssue and deleteIssue"
gm admin ok transferIssue "issue { number url repository { name } }" "$(j --arg i "$I4" --arg r "$REPO2_NODE" '{issueId:$i, repositoryId:$r}')"
gq admin ok "query Gone { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 4) { number } } moved: repository(owner: \"$O\", name: \"$NAME2\") { issue(number: 1) { number title } } }"
gm charlie err deleteIssue "$C" "$(j --arg i "$I3" '{issueId:$i}')"
gm bravo err deleteIssue "$C" "$(j --arg i "$I3" '{issueId:$i}')"
gm admin ok deleteIssue "$C repository { name }" "$(j --arg i "$I3" '{issueId:$i}')"
gq admin err "query Deleted { repository(owner: \"$O\", name: \"$NAME\") { issue(number: 3) { number } } }"
gm admin err deleteIssue "$C" "$(j --arg i "$I3" '{issueId:$i}')"

echo "captured $CAPTURE_DIR; $BAD unexpected answers; $WRITES writes at one every ${WRITE_GAP}s" >&2
