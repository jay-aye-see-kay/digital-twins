# 255: The rule, entries and groups

## Goal

Merge queue card 2 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number and registers a [contract](../../docs/contracts.md) if it serves a workflow. Everything about the merge queue is believed, not captured. A ruleset with the `merge_queue` rule stays refused until card 3 (256), so this card is tested beneath that gate.

## In scope

Depends on: none.

The rule's parameters in the ruleset model and in both APIs, with GitHub's 422s, still on the refused list. `pr_enqueued` and `pr_dequeued`, readiness from the layers, the pure plan: which entries have a group, on which parent, `ALLGREEN`, conflicts, failures, positions and states. The groups' commits by the queue's method, and their branches. Projection tables; the story builder's `Queue` with a way to report on a group without knowing its SHA. What is held while queued: pushes to the head (GH006), and Q13's by name.

Done when: a table test of the plan has each of the docs' three worked examples; the domain and the projection agree after every event; a clone has the group's branch, at the commit the API gives.

Files: `prdomain` (new files, `ruleset*.go`), `prproj` (new files, `ruleset*`), `rulewrite`, `story`, `gitmodel` if a merge there can't take a parent.

## Out of scope

What the list gives to another card.

## Done when

- [x] What "Done when" above says.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 254 with 255.

## Outcome

**Built**

- `merge_queue` as a rule of the ruleset model ([`ruleset_queue.go`](../../internal/eventlog/prdomain/ruleset_queue.go)): seven parameters, their ranges, where a queue can be. Both APIs read and show it, and answer GitHub's two 422s. Still on `refusedParts()`.
- `pr_enqueued` and `pr_dequeued` ([`events_queue.go`](../../internal/eventlog/prdomain/events_queue.go)). Ready is what every layer holds a merge for, by the merge's own gates, with nobody getting past any; `EnqueueRefusal` has GitHub's words for GraphQL's card.
- `prdomain.PlanQueue` ([`queue.go`](../../internal/eventlog/prdomain/queue.go)), the one function that says who has a group, on what, in what state and who is thrown out, and `BuildGroup`, a hand merge's commits on another parent. The domain's `runQueues` and the projection's `merge_queue` system both call them.
- A group's branch, in clones and the refs APIs. The story builder's `Queue(branch)`, with `Report` for a check on an entry's group.
- What is held while queued: a push to the head (GH006 in git, by name over the APIs), and the rest of Q13 by name.

| Case | Now |
| --- | --- |
| A ruleset with the rule | Refused by name until card 256 |
| Wildcard; a user's repository, or a private one not on Enterprise Cloud | Refused in GitHub's words |
| A maximum of 0 (Q1), `~ALL` (Q2), two queues that differ (Q3), about tags (R151), `HEADGREEN` | Refused by name |
| Enqueuing: queued already, another head, a conflict, a rule unmet | Refused in the reported words |
| Enqueuing: a draft, closed, no queue (Q17), `jump` (Q7), can't be rebased (Q41), auto-merge enabled (Q42), a method that is off (Q43) | Refused by name |
| Dequeuing one not queued, or one's own without write | Refused by name (Q15) |
| A client's branch under `gh-readonly-queue/` | Refused by name (Q8) |
| Another default branch while entries wait | Refused by name (Q40) |

**Decisions**

- The gate is lifted for tests by `Domain.AllowMergeQueue`, through `domains.WithMergeQueue` or a twin's `Config.MergeQueue`. Nothing a user can reach sets it. Card 256 removes all three with the refused line.
- The plan doesn't depend on the clock: no check run is read stale on a group. Asked again with its own answer it answers the same, so it runs after every event.
- An entry that conflicts with one ahead takes none of `max_entries_to_build`.
- A removed entry's row goes. `QueuePlan.Removed` has the reason and the last group, which nothing keeps yet.
- A push of a group's branch is `Withheld` in the webhooks until card 258, and `MovesRefs` doesn't tell of one.

**Contracts and the agreement suite.** No contract: no workflow is served while the rule is refused. What the suite selects, samples or skips hasn't changed: `MergeQueueParameters` is served, but no ruleset in its worlds can have one, so its fields aren't among those it compares yet. Card 256 adds them to `agreement/ruleset_parameters.go`. The bump rules' test there has two cases more, in a world of its own that lets the rule in.

**No new concurrent code**, so nothing needed `-race`.
