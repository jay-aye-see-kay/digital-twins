# 199: Scope milestone 8, packages

Depends on: 198

## Goal

Milestone 8 is in the scope rules, so its operations are counted, listed and scored like every other milestone's.

## Context

[The design](../../docs/packages.md). Precedent: [180](../done/180-scope-webhooks-milestone.md).

## In scope

- `scope.Milestones` becomes 8, and `internal/scope/rest.rules` names it: the `packages` category `8 in`, but for the three Docker migration lists, with a reason; GraphQL's package fields `8 later` with theirs.
- `docs/scope/` regenerated, a "Milestone 8: packages" section in [milestone scopes](../../docs/milestones-scope.md) that says what MET means for a registry's protocol, which isn't an operation in GitHub's description.
- `tasks/milestones.md` row 8.

## Out of scope

Any behaviour.

## Done when

- [ ] `go run ./cmd/scope summary` counts milestone 8 and the scope tests pass.
- [ ] Milestones 1 to 7 keep their `in` lists, or the Outcome says what moved.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.
