# 148: Check milestone 5

Depends on: 139, 140, 141, 142, 143, 144, 145, 146, 147

Needs test org: for the recaptures the check finds it needs; the offline part does not.

## Goal

Milestone 5 reads MET in `mise run fidelity`, as [milestone scopes](../../docs/milestones-scope.md#how-a-milestone-is-scored) defines it, or this card's Progress names each shortfall with its owner, as cards 084, 103, 115 and 131 do for milestones 1 to 4.

## In scope

- Offline: audit milestone 5's declarations and fixable divergences, fix what the twin can, declare the rest by root cause; gather the capture tasks cards 139 to 147 left in `backlog/` into the runbook in [test org](../../docs/test-org.md), with what waits for the writer App or admin.
- Check the consumer workflows end to end: gh `pr view`, `pr checks`, `pr status` and the CI-gating pipeline, against the base world and the lab world.
- Update milestones.md's row and AGENTS.md if the domain's shape changed.

## Done when

- [ ] Offline part done: 0 unexplained, every shortfall owned, the capture runbook ready to run.
- [ ] `mise run verify` passes.
