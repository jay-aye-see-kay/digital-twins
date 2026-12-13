# Proposed 115: Check milestone 3

Depends on: 106 to 114, and card 051's remaining recordings

Needs test org: yes, for any recapture this check finds it needs.

## Goal

Milestone 3 reads MET in `mise run fidelity`, as [milestone scopes](../../docs/milestones-scope.md#how-a-milestone-is-scored) defines it. `causeM3`'s scenario-wide blanket (`declarations_051_milestone3.go`) is gone, and what it covered is fixed or declared by its causes, as card 103 did for milestone 2.

## In scope

- Remove `causeM3` and declare what is left by root cause.
- Every milestone 3 REST operation is recorded in both versions, or the gap has a note saying why.
- Update [milestones.md](../milestones.md)'s row and AGENTS.md if the domain's shape changed.

## Done when

- [ ] Milestone 3 reads MET, or the card's Progress names each shortfall with its owner.
- [ ] `mise run verify` passes.
