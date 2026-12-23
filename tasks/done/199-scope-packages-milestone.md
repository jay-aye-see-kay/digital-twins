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

- [x] `go run ./cmd/scope summary` counts milestone 8 and the scope tests pass.
- [x] Milestones 1 to 7 keep their `in` lists, or the Outcome says what moved.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

## Outcome

Milestone 8 is scoped: 24 REST operations in, 0 out, 3 later; in GraphQL 55 fields and 1 mutation later, none in ([milestone 8](../../docs/milestones-scope.md#milestone-8-packages)). No behaviour changed: every one still answers "not implemented".

**What moved**

- 3 fields from milestone 1's `later`, 262 to 259: `Organization.packages`, `User.packages` and `Repository.packages`, which follow their return type.
- From no milestone: the 27 operations of `packages/packages` (675 to 648) and `deletePackageVersion` (132 to 131).
- No milestone's `in` list changed.

**Decided**

- The three `docker/conflicts` lists are `later`, not `out`: the design lists the legacy registry they belong to under Later.
- What MET leaves unsaid: a registry's requests aren't operations, so the block can't count them. The scope section asks for each request the design has `in`, recorded from the real registry as a viewer who may and one who may not, and for recorded `registry_package` deliveries. A client that works against the twin isn't evidence.

**Tests changed**: `TestRuleErrors` tries one past `scope.Milestones`, so the next milestone won't touch it. `Repository.packages` joins the GraphQL cases.

**Found in later cards**, not edited:

- Nothing replays a registry's recording. `internal/fidelity` speaks to one origin, the API's; 218 says "no replay yet", and neither 219 nor 220 builds it. The milestone's evidence needs a card for it.
- 219 and 220 have an empty "Done when" (the formatter dropped their trailing blank line here, nothing else).

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained. The report has one more block, milestone 8 (24 operations, none implemented or recorded).

**Agreement suite**: nothing it selects, samples or skips changed.
