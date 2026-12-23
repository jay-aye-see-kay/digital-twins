# 180: Scope milestone 7, webhooks

Depends on: 165, and the branch protection card (166–179) that adds milestone 6 to `internal/scope`

## Goal

Milestone 7 is in the scope rules, so its operations are counted, listed and scored like every other milestone's.

## Context

[Webhooks](../../docs/webhooks.md) has the design. Card 165 left `internal/scope` alone because milestone 6 was being added at the same time. Precedent: [138](../done/138-scope-checks-milestone.md), the scope part.

## In scope

- `scope.Milestones` becomes 7, and the milestone list in the head of `internal/scope/rest.rules` names it.
- Rules: `apps/webhooks` is `7 in`, its viewer profile `app` (the JWT). `repos/webhooks`, `orgs/webhooks` and `activity/events` are `7 later`, each with its reason ([configuration](../../docs/webhooks.md#configuration)). GraphQL has nothing for an App's hook: say so in the section.
- `docs/scope/` regenerated, a "Milestone 7: webhooks" section and the counts in [milestone scopes](../../docs/milestones-scope.md), and what MET means for deliveries, which aren't operations: a payload is evidence only when a recorded delivery matched it.
- `tasks/milestones.md` row 7: carded, 180–192.

## Out of scope

Any behaviour: the operations still answer 501.

## Done when

- [x] `go run ./cmd/scope summary` counts milestone 7, `MILESTONE=7 go run ./cmd/fidelity graphql-coverage` runs, and the scope tests pass.
- [x] Milestones 2 to 6 keep their `in` lists; what moved out of milestone 1's `in` and `later` is said in the Outcome.
- [x] No workflow test or contract here: the five operations are served, and the cards that built them (181, 189) have both.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 181 (no shared files).

## Outcome

Milestone 7 is scoped: 5 REST operations in, 0 out, 32 later, and nothing in GraphQL ([milestone 7](../../docs/milestones-scope.md#milestone-7-webhooks)). No behaviour changed.

**What moved, all from milestone 1**, whose REST counts go from 144 in, 72 out, 125 later to 139, 72 and 93:

- The five of `apps/webhooks` from its `in`: `get-webhook-config-for-app`, `update-webhook-config-for-app`, `list-webhook-deliveries`, `get-webhook-delivery` and `redeliver-webhook-delivery`. 181 and 189 had put them there as a stopgap; before them they were its `later`. The stopgap's rules are gone: one line says it all, `7 in apps/webhooks viewers=app`.
- 32 from its `later`: `orgs/webhooks` (11), `repos/webhooks` (12) and `activity/events` (9). Milestone 7 has each as `later`, with a reason.

Milestones 2 to 6 are as they were.

**The card's premises that no longer hold**

- "The operations still answer 501" and "nothing is served": all five are served since 181 and 189, whose workflow tests and contracts cover them. So this card adds none.
- "Milestones 1 to 6 keep their `in` lists": milestone 1's loses the five.
- `MILESTONE=7 go run ./cmd/fidelity` on its own is the usage error it is for every milestone: the variable belongs to `graphql-coverage`, which has nothing to list here.

**What MET means here**: a delivery isn't an operation, so the block can't count one. The scope section says that MET would cover the five operations alone, and that a payload is evidence only when a recorded delivery matched it.

**Tests changed**: the two "a milestone is 1 to 6" cases of `TestRuleErrors` are "1 to 7", and the first tries milestone 8, as 7 is valid now. `TestGraphQLCoverageCommand` used 7 as its invalid milestone; it uses one past `scope.Milestones` now, so the next milestone won't touch it.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained. The report has one more block, milestone 7 (5 operations, all implemented, none recorded), and milestone 1's counts 139 operations where it had 144.

**Agreement suite**: nothing it selects, samples or skips changed.
