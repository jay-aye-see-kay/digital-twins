# 157: Write and resolve review threads as Apps

Depends on: 155

## Goal

A bot can participate in a diff discussion and consumers can see the same blocking or resolved thread.

## Context

Reuse [GraphQL review mutations](../done/122-graphql-review-mutations.md), existing REST diff positions, thread events and `docs/app-writers.md`.

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Cover standalone inline comments, pending review threads, replies, supported edits and deletions, and GraphQL resolve/unresolve. Preserve real diff validation and outdated anchors on push.
- Exercise bot-created and human-created threads with separate authors and resolvers. Distinguish permission to reply from permission to resolve; do not invent REST equivalents or guess unsupported cross-actor rules.

## Out of scope

New diff formats, team request semantics and automatic merge policy.

## Done when

- [x] REST comments and GraphQL threads agree on authors, replies, review linkage and positions. GraphQL reports resolution state and resolver where supported.
- [x] Own, other actor, read-only and invalid-anchor cases have explicit expectations; denied writes leave replay unchanged. Human thread behaviour still passes.

## Outcome

An App's installation token takes part in review threads over both APIs. [App writers](../../docs/app-writers.md#inline-comments-and-threads) has the contract.

- **`resolvedBy` first.** One thread resolved by a bot nulled the whole pull request for every viewer. It now reads as GitHub shows it (observed): a `User` with the bot's `BOT_` ID, its `[bot]` login and that login's page. The `User` fields a `Bot` hasn't are refused by name for a bot, as what GitHub answers isn't known.
- **Open.** REST, in both versions: `pulls/create-review-comment`, `create-reply-for-review-comment`, `update-review-comment` and `delete-review-comment`, and `comments` in `pulls/create-review`. GraphQL: `addPullRequestReviewThread`, `addPullRequestReviewThreadReply`, `addPullRequestReviewComment`, `updatePullRequestReviewComment`, `deletePullRequestReviewComment`, `resolveReviewThread`, `unresolveReviewThread`, and `threads` and `comments` in `addPullRequestReview`. All but resolving need `pull_requests:write` alone.
- **Resolving** needs `contents:write` too, on the token and the installation, and a thread the App started, by its first comment's author. Another actor's is refused by name (`reviewwrite.AppResolution`), one the App replied in included.
- **A verdict with threads** passes `AppVerdict` like any other, sent at once or submitted from a draft.
- **`addPullRequestReviewComment`** isn't in the contract's table. It is open for what the twin does for people: a reply, and a comment by position in a pending review. Without one it stays refused, as for people.
- **Viewer fields.** On a review comment `viewerCanUpdate`, `viewerCannotUpdateReasons` and `viewerCanDelete`, and a thread's three, ask their mutations' own gate and guards for an App. Refusals still lose the node in a list, so an App finds its own threads by the first comment's `viewerDidAuthor`; `TestAppReadsThreads` pins that a list asking no `viewerCan*` returns every thread.

`app_thread_workflow_test.go` runs it over the public server, comparing both REST versions with GraphQL: comments, ranges, the old side, drafts submitted and discarded, replies between people and Apps, edits, deletions, resolution, a push, refusals, people's own answers, and replay with the writing tokens revoked. Breaking each key guard one at a time (ownership, contents for each mutation, the verdict check on each path, pending visibility, another actor's comment, reach) failed it.

People's answers are unchanged. The `internal/server` tests took 62 s before and 72 s after.

For later cards: 158 isn't made wrong. Its blocking thread and resolution need `mender`; `gate` can start a thread and not resolve it. Pins, reactions, minimizing and viewed files stay closed to Apps.

Every App rule here is inferred but `resolvedBy`'s shape, which was observed; nothing is recorded. New backlog idea: [what to capture](../backlog/app-thread-captures.md). Agreement selection, sampling and skipping are unchanged.
