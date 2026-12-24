#!/usr/bin/env bash
# What a webhook is told of reviews, threads and comments, each beside what
# REST says.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of a review"
needs owner author reviewer CAPTURE_HOOK_URL
budget 100 25
creates "2 branches, a pull request with reviews and comments, and a webhook"
leaves "a closed pull request"
start

step base "" "a webhook, and a pull request"
branch owner reviews || exit 0
open_pull author reviews-head "$BRANCH" || exit 0
hook issue_comment pull_request_review pull_request_review_comment pull_request_review_thread || exit 0
P=$R/pulls/$PR

step a "W29 W33" "a review with a comment in it, a bare approval, a reply, and a comment made alone"
ask reviewer POST "$P/reviews" "$(j --arg f "$TAG/reviews-head.txt" '{event: "COMMENT", body: "A review", comments: [{path: $f, line: 1, side: "RIGHT", body: "In the review"}]}')"
must 200 || exit 0
REVIEW=$(last .id)
ask reviewer GET "$P/reviews/$REVIEW"
ask reviewer GET "$P/reviews/$REVIEW/comments"
COMMENT=$(last '.[0].id')
ask reviewer POST "$P/reviews" '{"event": "APPROVE"}'
BARE=$(last '.id // 0')
ask author POST "$P/comments/$COMMENT/replies" '{"body": "A reply"}'
ask author POST "$P/comments" "$(j --arg f "$TAG/reviews-head.txt" --arg s "$SHA" '{path: $f, line: 1, side: "RIGHT", commit_id: $s, body: "Alone"}')"
ask author GET "$P/reviews"
heard

step b "W21 W31" "a body given to the bare approval; a comment and a review edited to the text they had"
ask reviewer PUT "$P/reviews/$BARE" '{"body": "A body after all"}'
ask reviewer PUT "$P/reviews/$REVIEW" '{"body": "A review"}'
ask reviewer PATCH "$R/pulls/comments/$COMMENT" '{"body": "In the review"}'
heard

step c "W32" "the thread resolved, and unresolved"
askq author 'query Threads($o: String!, $n: String!, $pr: Int!) { repository(owner: $o, name: $n) { pullRequest(number: $pr) { reviewThreads(first: 1) { nodes { id } } } } }' \
  "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --argjson pr "$PR" '{o: $o, n: $n, pr: $pr}')"
if pick '.data.repository.pullRequest.reviewThreads.nodes[0].id'; then
  THREAD=$PICK
  askq author 'mutation Resolve($id: ID!) { resolveReviewThread(input: {threadId: $id}) { thread { isResolved } } }' "$(j --arg id "$THREAD" '{id: $id}')"
  askq author 'mutation Unresolve($id: ID!) { unresolveReviewThread(input: {threadId: $id}) { thread { isResolved } } }' "$(j --arg id "$THREAD" '{id: $id}')"
fi
heard

step d "W30" "the issue in a comment's payload, as the first is made and as it is deleted"
ask author POST "$R/issues/$PR/comments" '{"body": "The first"}'
if must 201; then
  FIRST=$(last .id)
  ask author GET "$R/issues/$PR"
  ask author DELETE "$R/issues/comments/$FIRST"
  ask author GET "$R/issues/$PR"
fi
heard
