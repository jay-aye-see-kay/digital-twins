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

- [x] `docs/actions.md` exists, is linked from AGENTS.md's index, and states its decisions as proposals for the owner.
- [x] `tasks/backlog/actions-cards.md` lists the cards.
- [x] `mise run verify` passes.

## Outcome

[GitHub Actions](../../docs/actions.md) is the design, and [17 cards](../backlog/actions-cards.md) in four slices build it; the first five give `workflow_run` and `workflow_job`. No behaviour changed.

**Proposed, for the owner to decide** ([with reasons and what was rejected](../../docs/actions.md#decisions-to-make)):

1. The twin plays GitHub's half of Actions (queues, skips, completes, cancels), never the runner's.
2. A run is one event with its jobs planned in it, by who triggered it, whether told or started by the twin.
3. A job stays a check run; the twin queues it as a follow-up.
4. Workflow files are read in the third slice, and then by default.
5. A runner finds work through GitHub's own API and webhooks, and reports through `/_twin/events`. None is bundled.
6. A re-run is a new attempt in the same check suite: the least certain.
7. A milestone of its own; environments and deployments need a design of their own.

**Size.** 208 REST operations, the same in both versions, of which the 30 for workflows, runs and jobs were `later` in milestone 5; three webhook events with 8 payloads; little in GraphQL. The scope lists aren't changed: card 1 moves them.

**Found**

- What is built can't tell a run that is over from one between two jobs, as a suite's state looks only at the jobs that exist. The webhooks need that, hence the plan.
- A run's event is by the bot, so nothing says who triggered it, which the payloads require.
- Both mean that stories and the base world that tell Actions runs change in the first card, and the IDs after them.

**Evidence.** Only the pinned specs, read offline. Everything else is from memory and labelled M, to be read again by the card that uses it. Nothing is captured. 20 open questions; A1 to A4 can go with card 147's sitting C, which needs no admin.

**For later cards**: 147's sitting C could also keep the runs and jobs API's answers, which its scripts now use only to drive the fixture. 249 has the seams a Buildkite twin would share.
