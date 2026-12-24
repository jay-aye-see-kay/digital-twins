#!/usr/bin/env bash
# What somebody else's merge queue shows, to one ordinary account. Needs no
# organisation, no App and no write anywhere.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan reads "A public repository's merge queue, as a stranger"
needs outsider CAPTURE_QUEUE_REPO
wants "CAPTURE_QUEUE_REPO is anybody's public repository that merges to CAPTURE_QUEUE_BRANCH through a queue, best while something is queued"
budget 20 0
start
X=/repos/$CAPTURE_QUEUE_REPO
MAIN=${CAPTURE_QUEUE_BRANCH:-main}
VARS=$(j --arg o "${CAPTURE_QUEUE_REPO%/*}" --arg n "${CAPTURE_QUEUE_REPO#*/}" --arg b "$MAIN" '{o: $o, n: $n, b: $b}')

step a "Q20" "the queue and its entries, each with its pull request's merge state"
askq outsider 'query Queue($o: String!, $n: String!, $b: String!) { repository(owner: $o, name: $n) { mergeQueue(branch: $b) {
  id url resourcePath nextEntryEstimatedTimeToMerge configuration { checkResponseTimeout maximumEntriesToBuild maximumEntriesToMerge mergeMethod mergingStrategy minimumEntriesToMerge minimumEntriesToMergeWaitTime }
  entries(first: 10) { totalCount nodes { id position state solo jump enqueuedAt estimatedTimeToMerge enqueuer { __typename login }
    headCommit { oid } baseCommit { oid } pullRequest { number mergeStateStatus isInMergeQueue isMergeQueueEnabled } } } } } }' "$VARS"

step b "W36" "a group's branch and commit: who made it, and for which Apps there is a suite"
ask outsider GET "$X/git/matching-refs/heads/gh-readonly-queue/"
if pick '.[0].object.sha'; then
  GROUP=$PICK
  ask outsider GET "$X/commits/$GROUP"
  ask outsider GET "$X/commits/$GROUP/check-suites"
  ask outsider GET "$X/commits/$GROUP/status"
fi

step c "Q19 Q22 Q83" "the timelines of what the queue merged last: who added, removed and merged, and what became of auto-merge"
askq outsider 'query Landed($o: String!, $n: String!, $b: String!) { repository(owner: $o, name: $n) {
  pullRequests(first: 5, states: MERGED, baseRefName: $b, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes { number mergedAt mergedBy { __typename login } autoMergeRequest { enabledAt }
    timelineItems(last: 30, itemTypes: [ADDED_TO_MERGE_QUEUE_EVENT, REMOVED_FROM_MERGE_QUEUE_EVENT, MERGED_EVENT, CLOSED_EVENT, AUTO_MERGE_ENABLED_EVENT, AUTO_MERGE_DISABLED_EVENT]) { nodes { __typename
      ... on AddedToMergeQueueEvent { createdAt actor { __typename login } enqueuer { login } mergeQueue { id } }
      ... on RemovedFromMergeQueueEvent { createdAt reason actor { __typename login } enqueuer { login } mergeQueue { id } beforeCommit { oid } }
      ... on MergedEvent { createdAt actor { __typename login } commit { oid } }
      ... on ClosedEvent { createdAt actor { __typename login } }
      ... on AutoMergeEnabledEvent { createdAt actor { __typename login } }
      ... on AutoMergeDisabledEvent { createdAt reason reasonCode actor { __typename login } } } } } } } }' "$VARS"
NUMBERS=$(last -r '[.data.repository.pullRequests.nodes[]?.number][:2][]' 2>/dev/null || true)
for n in $NUMBERS; do ask outsider GET "$X/issues/$n/timeline?per_page=100"; done

step d "Q6" "the queue's own App and its bot"
ask outsider GET "/users/github-merge-queue%5Bbot%5D"
ask outsider GET /apps/github-merge-queue

step e "Q2" "the queue's rule, as the branch has it"
ask outsider GET "$X/rules/branches/$MAIN"
