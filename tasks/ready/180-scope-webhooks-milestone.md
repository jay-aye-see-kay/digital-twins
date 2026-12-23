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

- [ ] `go run ./cmd/scope summary` counts milestone 7, `MILESTONE=7 go run ./cmd/fidelity` runs, and the scope tests pass.
- [ ] Milestones 1 to 6 keep their `in` lists; what moved out of milestone 1's `later` is said in the Outcome.
- [ ] No workflow test or contract: nothing is served.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 181 (no shared files).
