# Capture: a pull request's timeline

> Record where GitHub puts a pull request's timeline items, so card 128's believed rules become observed.

Card 128 serves `PullRequest.timelineItems` and REST's `issues/list-events-for-timeline` on a pull request from the model, with these rules believed (no capture lists a pull request's timeline). Record, on `ghtwin-lab/sandbox-a` (never as the admin persona), one pull request taken through a review request (user and team), a review, a comment, a push, a force push of the head and of the base, a base change, draft and ready, a merge and the head branch's deletion, read over both APIs:

- Where a review sits (at its submission, before or after the same second's events) and where a commit sits (at the push that brought it, after the force-push event); whether replaced commits stay listed after a force push.
- REST's `reviewed` item: the state's case (`APPROVED` or `approved`; the spec's example is upper case), and whether it has `updated_at`, `body_html`, `body_text` and the Copilot fields.
- REST's `committed` item: its `node_id` and whether it has `verification` and `html_url` as the Git Data API's commit does.
- `head_ref_force_pushed` and `base_ref_force_pushed` over REST: `commit_id` (the twin answers null) and anything else; and over GraphQL: `beforeCommit`, `afterCommit`, `ref` once the branch is gone.
- `base_ref_changed` over REST (its fields) and `BaseRefChangedEvent`'s `previousRefName` and `currentRefName`.
- The node ID prefixes of `BaseRefChangedEvent`, `HeadRefForcePushedEvent` and `BaseRefForcePushedEvent` (the twin believes BRCE, HRFPE and BRFPE).
- A review thread (card 128b): where `PullRequestReviewThread` and REST's `line-commented` sit (the twin: just after its root comment's review, threads in their root comments' order), what `line-commented` holds (the twin: `event`, the thread's `node_id`, `comments` as `pulls/list-review-comments` gives them, replies included) and whether it has an `id`, `actor` or `created_at`; a reply in a later review: does the thread move?
- The viewer's own pending review and its threads: listed or not (the twin: listed, to its author only, at the cause that started it), and their REST `state`.
- An approval dismissed as stale by a push under a rule that dismisses them (card 128b): its `review_dismissed` event's actor (the twin: who pushed), message (null), `created_at` (the dismissal, after the push's lag), place (with the push), REST `commit_id` (the twin: null) and `dismissed_review.dismissal_commit_id` (the twin: the new head), and GraphQL's `pullRequestCommit`.
- `ReviewDismissedEvent.dismissalMessageHTML` for a message with Markdown; `itemTypes: []` (every type, or none?); `PullRequestTimelineItemsConnection.updatedAt` (the pull request's `updatedAt`, or its latest item's?). The twin answers NOT_IMPLEMENTED for the last two.
- `MergedEvent.mergeRef` and `HeadRefDeletedEvent.headRef` after the branch is deleted; an event's `url`.

Then turn each believed rule in docs/domain-pull-requests.md#the-timeline into a replayed recording, or fix the twin.
