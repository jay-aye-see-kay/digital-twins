# 139: Commit statuses over REST and GraphQL

Depends on: 138

## Goal

A CI system without an App can post commit statuses to the twin and a pipeline can gate on them: `POST /statuses/{sha}`, the statuses list, the combined status, and GraphQL's `Commit.status` (`Status`, `StatusContext`), reads and the write together.

## Context

The first slice of milestone 5 ([scope](../../docs/milestones-scope.md#milestone-5-checks-and-statuses), [model](../../docs/domain-checks.md)): statuses need no App, so they are the cheapest consumer workflow and the one gh's rollup will build on (card 142). Follow the write pattern of cards 120 to 137 ([event log: writes](../../docs/event-log.md#writes)) and the domain pattern of [pull request events](../../docs/pull-request-events.md). Everything is believed until card 147 records it.

## In scope

- The `status_posted` event in a checks domain (a new `internal/eventlog/checksdomain` beside `prdomain`, or a file of `prdomain` if the shared git store makes that simpler: decide and record it in the doc): write needed, the SHA a commit of the repository, the 1000-per-context limit as a 422, the state and the default `default` context validated; its projection table and story builder method (`w.Repo("acme/api").Status(sha, "ci/build").By("alice").Pending()`).
- REST `repos/create-commit-status`, `repos/list-commit-statuses-for-ref` (newest first; `ref` a SHA, branch or tag) and `repos/get-combined-status-for-ref` (latest per context, the combined `state`, `pending` with none), both API versions, with the refusals of [visibility](../../docs/domain-checks.md#visibility-and-errors). An App's token with `statuses:write` may post.
- GraphQL `Commit.status` (null with no status), `Status.state`, `contexts`, `context(name:)`, `commit`, `id`, and `StatusContext`'s fields but `isRequired` (card 144). `Status.combinedContexts` is the rollup's connection: leave it to card 142.
- The agreement suite compares a commit's statuses over both APIs ([api agreement](../../docs/api-agreement.md)); say in the Outcome that it changes what the suite selects.
- A few statuses in the base world (on `acme/api#3`'s head: a passing and a failing context, one context superseded), and a lab world chapter if card 147's scripts will need one.

## Out of scope

Check runs (140 onwards), the rollup (142), `isRequired` (144), search's `status:` (145).

## Done when

- [ ] Workflow test `TestConsumerGatesOnCommitStatus` (a CI posts pending then success and failure on two contexts; the gate reads the combined state and the newest-first list, REST and GraphQL agreeing), registered in `cmd/contracts`.
- [ ] Docs: domain-checks.md's rules marked as built; a REST and GraphQL section for checks (a new `docs/checks.md`, linked from AGENTS.md) started here and extended by later cards; milestones row 5.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained.
