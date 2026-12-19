# 128: A pull request's timeline over GraphQL

Depends on: 127

## Goal

`PullRequest.timelineItems` (and the legacy `timeline`) serve every pull request event the twin models, in GitHub's order and with its cursors and `itemTypes`/`since`/`skip` filters, with the event types' fields: merged, review requested and removed, review dismissed, ready for review, convert to draft, base ref changed, head and base ref force-pushed, head ref deleted and restored, the revision marker, plus the issue events milestone 2 already serves.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)): after cards 120 to 127 every REST operation and every mutation is implemented or refused by name, but 263 of its 522 GraphQL fields still answer `NOT_IMPLEMENTED` (list them: compare the milestone 4 `in` lines of `docs/scope/graphql.txt` with `internal/github/graphql/fields.txt`; `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` shows what recordings select). The approach is pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from the pinned schema, docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model (answer `NOT_IMPLEMENTED` and say why); leave concrete capture tasks in `backlog/`. No live GitHub calls. Reuse what milestone 2 built for issues wherever the same field exists on `Issue` (card 089 to 101 in `done/`).

Card 100 built the issue timeline over GraphQL: extend it. Events the twin cannot cause yet (auto-merge, auto-squash and auto-rebase enabled/disabled, automatic base change succeeded/failed, base ref deleted if no write deletes a base) are in the schema's union: an `itemTypes` filter naming only them returns an empty connection only if the twin can prove none happened; otherwise answer `NOT_IMPLEMENTED`. Decide and document which. Check REST's `issues/list-events-for-timeline` on pull requests agrees (metamorphic test), extending it if it lacks these events.

## Done when

- [x] The timeline fields and event types implemented, agreement with REST's timeline tested, an HTTP workflow test registered as a contract, docs updated, fidelity 0 unexplained, milestone 4 row updated.

## Outcome

Done 2026-12-20 ([the timeline](../../docs/domain-pull-requests.md#the-timeline), [GraphQL](../../docs/graphql-pull-requests.md#the-timeline), [REST](../../docs/rest-pull-requests.md#the-timeline)). `PullRequest.timelineItems` resolves, with `itemTypes`, `since`, `skip`, keyed cursors and every event type the twin models, and REST's `issues/list-events-for-timeline` serves pull requests with the same items.

- Projection (`prproj`): the issue timeline is extended with reviews (keyed by their submitting tick, before that cause's events) and commits (keyed by their arrival, after the cause's events; new `pull_commit_arrivals` table, `reviews.submitted_seq`). New derived events `base_ref_changed`, `head_ref_force_pushed` and `base_ref_force_pushed` (`apply_pull_timeline.go`, believed). A head ref can't be deleted while it is any pull request's base.
- GraphQL: `resolver_pull_timeline.go` and a shared `timelineConverter`. About 130 fields were added to `fields.txt`; milestone 4's GraphQL count went from 259 to 386 of 522.
- REST: `reviewed` and `committed` items, plus the force-push kinds (`commit_id` null, believed).
- Decisions: union members the twin can't cause (auto-merge, auto-squash, auto-rebase, the automatic base change, base ref deleted) answer an empty connection when `itemTypes` names only them, because the twin can prove none happened.
- `NOT_IMPLEMENTED`, by name, for:
  - a timeline with review threads (where they sit isn't modelled);
  - a pending review;
  - an approval a push dismissed as stale (the event isn't written);
  - an empty or unknown `itemTypes`;
  - the legacy `timeline`;
  - the connection's `updatedAt`;
  - `dismissalMessageHTML`;
  - `pullRequestCommit`.
- Tests:
  - `pull_timeline_test.go` (GraphQL and REST) and `TestPullTimelineStaleDismissal`.
  - An agreement entity, "pull request timeline", in the `pullparts` shard, plus `TestPullTimelineWritesReadBackAcrossAPIs`.
  - The workflow `TestConsumerSyncsPullRequestTimeline`, registered as a contract (29 pass).
- What the agreement suite selects changed: it has one new entity in `pullparts`. Mutants were not run (the lead runs them).
- Backlog: [captures](../backlog/capture-pull-timeline.md), [base-change writes](../backlog/pull-base-change-writes.md).
- Fidelity: 0 unexplained, total 95.7%, writes 98.1%, `pr-bumps` 400 diverged, all unchanged. Milestone 4: REST 34 of 34 (29 recorded), GraphQL 386 of 522 fields (128 recorded), 30 of 30 mutations; values 62 of 69 matched.
