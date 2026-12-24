# 271: Design the Actions domain

## Goal

A design doc, `docs/actions.md`, for modelling GitHub Actions in the twin: enough that `workflow_run` and `workflow_job` webhooks, the Actions REST reads and the checks Actions makes have a cause. Design only: no behaviour changes. The owner reads it before any of it is built.

## Context

Webhooks' last unserved payloads are `workflow_run` and `workflow_job`, which need an Actions model ([the backlog](../backlog/webhooks.md)). The models to follow are [the ruleset design](../../docs/rulesets.md) and [the merge queue design](../../docs/merge-queue.md) with its card list: decisions stated with their reasons, what is refused by name, open questions numbered, and a list of cards in dependency order. A Buildkite twin is a separate, later design (card 249): don't design it here, but say where an Actions runner and a Buildkite twin would meet the same seams.

## In scope

- What GitHub's pinned REST description, GraphQL schema and webhook schemas have for Actions, sized: operations, fields, events and actions.
- The central decision: the twin does not run workflows. Who reports a run's and a job's progress (the harness or a consumer acting as a runner, as checks are reported for the merge queue), what the events are as causes, and what the twin derives (the check suite and runs Actions makes, statuses, `workflow_run` conclusions, re-runs, cancellation).
- What a workflow file in the repository means to the twin (which triggers are read from it, or none), and what is refused by name.
- Slices in order, as a card list in `tasks/backlog/actions-cards.md`, the first slice being what `workflow_run` and `workflow_job` need.
- Open questions numbered A1 onward, each with what would settle it (a doc, a capture).

## Out of scope

Any code. Buildkite. Running workflows, artifacts' contents, caches, self-hosted runner protocol, unless the design says why one is needed.

## Done when

- [ ] `docs/actions.md` exists, is linked from AGENTS.md's index, and states its decisions as proposals for the owner.
- [ ] `tasks/backlog/actions-cards.md` lists the cards.
- [ ] `mise run verify` passes.
