#!/usr/bin/env bash
# Capture: what each cause does to a pull request's updatedAt and its
# children's times (domain-pull-requests.md P1, P2, P5, P7), plus reviews with
# no rule requiring them (P4 rule 4), mergeable right after opening and a push
# (P8), and commits with old dates (P15).
#
# One PR on sandbox-a by alpha; bravo and admin review. Before each cause it
# waits into a new second, then probes the PR every way a sync reads it.
# Writes to the test org: a branch, a PR (merged at the end), a milestone and
# a label (deleted). See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/bumps-$RUN
FILE=capture/bumps-$RUN.txt
ALPHA_EMAIL=362317378+ghtwin-alpha@users.noreply.github.com
capture_start "$RUN-pr-bumps"

b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
step() { # <label> : pause, note, then the caller acts and probes
  pause
  note "$1"
}
p() { probe alpha "$REPO" "$PR"; }

# Mergeable right after a change: read the single PR at once, then backing off.
mergeable_series() {
  local d
  for d in 0 1 2 4 8; do
    sleep "$d"
    rest alpha GET "/repos/$REPO/pulls/$PR"
  done
}

note "setup"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
MAIN_SHA=$(last -r .object.sha)
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$MAIN_SHA" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 $'one\ntwo\nthree\nfour\nfive\n')" '{message: "Add the bumps file", branch: $b, content: $c}')"
expect 201
rest admin POST "/repos/$REPO/milestones" "$(jq -nc --arg t "capture $RUN" '{title: $t}')"
expect 201
MILESTONE=$(last .number)
LABEL=capture-$RUN
rest admin POST "/repos/$REPO/labels" "$(jq -nc --arg n "$LABEL" '{name: $n, color: "ededed"}')"
expect 201

step "pr opened"
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: bump rules", head: $h, base: "main", body: "Opened by the capture script."}')"
expect 201
PR=$(last .number)
mergeable_series
p

step "title edited"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"title":"Capture: bump rules (edited)"}'
expect 200
p

step "body edited"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"body":"Opened by the capture script. Edited."}'
expect 200
p

step "labeled"
rest alpha POST "/repos/$REPO/issues/$PR/labels" "$(jq -nc --arg l "$LABEL" '{labels: [$l, "bug"]}')"
expect 200
p

step "unlabeled bug"
rest alpha DELETE "/repos/$REPO/issues/$PR/labels/bug"
expect 200
p

step "label renamed"
rest admin PATCH "/repos/$REPO/labels/$LABEL" "$(jq -nc --arg n "$LABEL-renamed" '{new_name: $n}')"
expect 200
p

step "label deleted"
rest admin DELETE "/repos/$REPO/labels/$LABEL-renamed"
expect 204
p

step "milestoned"
rest alpha PATCH "/repos/$REPO/issues/$PR" "$(jq -nc --argjson m "$MILESTONE" '{milestone: $m}')"
expect 200
p

step "demilestoned"
rest alpha PATCH "/repos/$REPO/issues/$PR" '{"milestone":null}'
expect 200
p

step "assigned"
rest alpha POST "/repos/$REPO/issues/$PR/assignees" '{"assignees":["ghtwin-bravo"]}'
expect 201
p

step "unassigned"
rest alpha DELETE "/repos/$REPO/issues/$PR/assignees" '{"assignees":["ghtwin-bravo"]}'
expect 200
p

step "review requested"
rest alpha POST "/repos/$REPO/pulls/$PR/requested_reviewers" '{"reviewers":["ghtwin-bravo"]}'
expect 201
p

step "review request removed"
rest alpha DELETE "/repos/$REPO/pulls/$PR/requested_reviewers" '{"reviewers":["ghtwin-bravo"]}'
expect 200
p
PR_NODE=$(last -r .data.repository.pullRequest.id)

step "converted to draft"
gql alpha 'mutation ToDraft($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { pullRequest { isDraft updatedAt } } }' "$(jq -nc --arg id "$PR_NODE" '{id: $id}')"
last -e '.errors == null' >/dev/null
p

step "ready for review"
gql alpha 'mutation Ready($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft updatedAt } } }' "$(jq -nc --arg id "$PR_NODE" '{id: $id}')"
last -e '.errors == null' >/dev/null
p

step "locked"
rest alpha PUT "/repos/$REPO/issues/$PR/lock" '{"lock_reason":"resolved"}'
expect 204
p

step "unlocked"
rest alpha DELETE "/repos/$REPO/issues/$PR/lock"
expect 204
p

step "pushed (contents API)"
rest alpha GET "/repos/$REPO/contents/$FILE?ref=$BRANCH"
expect 200
FILE_SHA=$(last -r .sha)
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg s "$FILE_SHA" --arg c "$(b64 $'one\ntwo\nthree\nfour\nfive\nsix\n')" '{message: "Add six", branch: $b, sha: $s, content: $c}')"
expect 200
mergeable_series
p

step "pushed a commit with 2021 dates (fast-forward)"
rest alpha GET "/repos/$REPO/git/ref/heads/$BRANCH"
HEAD_SHA=$(last -r .object.sha)
rest alpha GET "/repos/$REPO/git/commits/$HEAD_SHA"
TREE=$(last -r .tree.sha)
rest alpha POST "/repos/$REPO/git/commits" "$(jq -nc --arg t "$TREE" --arg p "$HEAD_SHA" --arg e "$ALPHA_EMAIL" \
  '{message: "Old dates, same tree", tree: $t, parents: [$p],
    author: {name: "ghtwin-alpha", email: $e, date: "2021-03-04T05:06:07Z"},
    committer: {name: "ghtwin-alpha", email: $e, date: "2021-03-04T05:06:08Z"}}')"
expect 201
OLD_SHA=$(last -r .sha)
rest alpha PATCH "/repos/$REPO/git/refs/heads/$BRANCH" "$(jq -nc --arg s "$OLD_SHA" '{sha: $s}')"
expect 200
p

step "force pushed a commit with 2020 dates"
rest alpha POST "/repos/$REPO/git/commits" "$(jq -nc --arg t "$TREE" --arg p "$HEAD_SHA" --arg e "$ALPHA_EMAIL" \
  '{message: "Rewritten with old dates", tree: $t, parents: [$p],
    author: {name: "ghtwin-alpha", email: $e, date: "2020-01-02T03:04:05Z"},
    committer: {name: "ghtwin-alpha", email: $e, date: "2020-01-02T03:04:06Z"}}')"
expect 201
FORCE_SHA=$(last -r .sha)
rest alpha PATCH "/repos/$REPO/git/refs/heads/$BRANCH" "$(jq -nc --arg s "$FORCE_SHA" '{sha: $s, force: true}')"
expect 200
p

step "issue comment posted (bravo)"
rest bravo POST "/repos/$REPO/issues/$PR/comments" '{"body":"A comment from bravo."}'
expect 201
COMMENT=$(last .id)
p

step "issue comment edited"
rest bravo PATCH "/repos/$REPO/issues/comments/$COMMENT" '{"body":"A comment from bravo, edited."}'
expect 200
p

step "reaction on issue comment (alpha)"
rest alpha POST "/repos/$REPO/issues/comments/$COMMENT/reactions" '{"content":"+1"}'
expect 201
REACTION=$(last .id)
p

step "same reaction again"
rest alpha POST "/repos/$REPO/issues/comments/$COMMENT/reactions" '{"content":"+1"}'
expect 200 201
p

step "reaction on issue comment removed"
rest alpha DELETE "/repos/$REPO/issues/comments/$COMMENT/reactions/$REACTION"
expect 204
p

step "reaction on the PR (bravo)"
rest bravo POST "/repos/$REPO/issues/$PR/reactions" '{"content":"rocket"}'
expect 201
PR_REACTION=$(last .id)
p

step "reaction on the PR removed"
rest bravo DELETE "/repos/$REPO/issues/$PR/reactions/$PR_REACTION"
expect 204
p

step "review COMMENTED with an inline comment (bravo)"
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" "$(jq -nc --arg f "$FILE" '{event: "COMMENT", body: "Review body.", comments: [{path: $f, line: 3, side: "RIGHT", body: "On line three."}, {path: $f, line: 5, side: "RIGHT", body: "On line five."}]}')"
expect 200
REVIEW1=$(last .id)
p
THREAD=$(last -r '.data.repository.pullRequest.reviewThreads.nodes[0].id')
RC=$(last '.data.repository.pullRequest.reviewThreads.nodes[0].comments.nodes[0].databaseId')

step "reply to the review comment (alpha)"
rest alpha POST "/repos/$REPO/pulls/$PR/comments/$RC/replies" '{"body":"A reply from alpha."}'
expect 201
REPLY=$(last .id)
p

step "reaction on the review comment (alpha)"
rest alpha POST "/repos/$REPO/pulls/comments/$RC/reactions" '{"content":"heart"}'
expect 201
RC_REACTION=$(last .id)
p

step "reaction on the review comment removed"
rest alpha DELETE "/repos/$REPO/pulls/comments/$RC/reactions/$RC_REACTION"
expect 204
p

step "review comment edited (bravo)"
rest bravo PATCH "/repos/$REPO/pulls/comments/$RC" '{"body":"On line three, edited."}'
expect 200
p

step "review body edited (bravo)"
rest bravo PUT "/repos/$REPO/pulls/$PR/reviews/$REVIEW1" '{"body":"Review body, edited."}'
expect 200
p

step "thread resolved (alpha)"
gql alpha 'mutation Resolve($id: ID!) { resolveReviewThread(input: {threadId: $id}) { thread { isResolved } } }' "$(jq -nc --arg id "$THREAD" '{id: $id}')"
last -e '.errors == null' >/dev/null
p

step "thread unresolved (alpha)"
gql alpha 'mutation Unresolve($id: ID!) { unresolveReviewThread(input: {threadId: $id}) { thread { isResolved } } }' "$(jq -nc --arg id "$THREAD" '{id: $id}')"
last -e '.errors == null' >/dev/null
p

step "reply deleted (alpha)"
rest alpha DELETE "/repos/$REPO/pulls/comments/$REPLY"
expect 204
p

step "approved (bravo), no rule requires reviews"
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"APPROVE"}'
expect 200
p
APPROVAL_NODE=$(last -r '[.data.repository.pullRequest.reviews.nodes[] | select(.state == "APPROVED")][0].id')

step "author approves own PR (alpha)"
rest alpha POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"APPROVE"}'
p

step "reaction on a review (alpha, GraphQL)"
gql alpha 'mutation React($id: ID!) { addReaction(input: {subjectId: $id, content: HOORAY}) { reaction { content } } }' "$(jq -nc --arg id "$APPROVAL_NODE" '{id: $id}')"
last -e '.errors == null' >/dev/null
p

step "changes requested (admin)"
rest admin POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"REQUEST_CHANGES","body":"Changes, please."}'
expect 200
CHANGES=$(last .id)
p

step "commented after requesting changes (admin)"
rest admin POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"COMMENT","body":"Just a comment."}'
expect 200
p

step "change request dismissed (admin)"
rest admin PUT "/repos/$REPO/pulls/$PR/reviews/$CHANGES/dismissals" '{"message":"Dismissed by the capture script.","event":"DISMISS"}'
expect 200
p

step "issue comment deleted (bravo)"
rest bravo DELETE "/repos/$REPO/issues/comments/$COMMENT"
expect 204
p

step "closed"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
p

step "reopened"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"open"}'
expect 200
mergeable_series
p

step "merged (squash)"
for _ in 1 2 3 4 5; do
  rest alpha PUT "/repos/$REPO/pulls/$PR/merge" '{"merge_method":"squash"}'
  [ "$CAPTURE_STATUS" = 200 ] && break
  sleep 3
done
expect 200
p

step "head branch deleted"
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
p

step "issue comment after merge (bravo)"
rest bravo POST "/repos/$REPO/issues/$PR/comments" '{"body":"A comment after the merge."}'
expect 201
p

note "cleanup"
rest admin DELETE "/repos/$REPO/milestones/$MILESTONE"
expect 204
echo "captured PR $PR into $CAPTURE_DIR"
