# 131: Check milestone 4

Depends on: 130, 130b, 132, 133, 133b, 133c, 134, 134b, 135, 136, 137

Needs test org: for the recaptures the check finds it needs; the offline part does not.

## Goal

Milestone 4 reads MET in `mise run fidelity`, as [milestone scopes](../../docs/milestones-scope.md#how-a-milestone-is-scored) defines it, or this card's Progress names each shortfall with its owner, as cards 084, 103 and 115 do for milestones 1 to 3.

## In scope

- Offline: audit milestone 4's declarations and fixable divergences, fix what the twin can, declare the rest by root cause; gather every milestone 4 capture task left in `backlog/` by cards 120 to 137 into one runbook section in [test org](../../docs/test-org.md), grouped into as few sittings and personas as possible (accounts get flagged: prefer read-only probes of existing fixtures and one throwaway repository).
- Update milestones.md's row and AGENTS.md if the domain's shape changed.

## Done when

- [ ] Offline part done: 0 unexplained, every shortfall owned, the capture runbook ready to run.
- [ ] `mise run verify` passes.
