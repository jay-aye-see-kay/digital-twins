# 128: A pull request's timeline over GraphQL

Depends on: 127

## Goal

`PullRequest.timelineItems` (and the legacy `timeline`) serve every pull request event the twin models, in GitHub's order and with its cursors and `itemTypes`/`since`/`skip` filters, with the event types' fields: merged, review requested and removed, review dismissed, ready for review, convert to draft, base ref changed, head and base ref force-pushed, head ref deleted and restored, the revision marker, plus the issue events milestone 2 already serves.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)): after cards 120 to 127 every REST operation and every mutation is implemented or refused by name, but 263 of its 522 GraphQL fields still answer `NOT_IMPLEMENTED` (list them: compare the milestone 4 `in` lines of `docs/scope/graphql.txt` with `internal/github/graphql/fields.txt`; `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` shows what recordings select). The approach is pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from the pinned schema, docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model (answer `NOT_IMPLEMENTED` and say why); leave concrete capture tasks in `backlog/`. No live GitHub calls. Reuse what milestone 2 built for issues wherever the same field exists on `Issue` (card 089 to 101 in `done/`).

Card 100 built the issue timeline over GraphQL: extend it. Events the twin cannot cause yet (auto-merge, auto-squash and auto-rebase enabled/disabled, automatic base change succeeded/failed, base ref deleted if no write deletes a base) are in the schema's union: an `itemTypes` filter naming only them returns an empty connection only if the twin can prove none happened; otherwise answer `NOT_IMPLEMENTED`. Decide and document which. Check REST's `issues/list-events-for-timeline` on pull requests agrees (metamorphic test), extending it if it lacks these events.

## Done when

- [ ] The timeline fields and event types implemented, agreement with REST's timeline tested, an HTTP workflow test registered as a contract, docs updated, fidelity 0 unexplained, milestone 4 row updated.
