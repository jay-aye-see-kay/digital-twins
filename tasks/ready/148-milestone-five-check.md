# 148: Check milestone 5

Depends on: 139, 140, 141, 142, 143, 144, 145, 146, 147

Needs test org: for the recaptures the check finds it needs; the offline part does not.

## Goal

Milestone 5 reads MET in `mise run fidelity`, as [milestone scopes](../../docs/milestones-scope.md#how-a-milestone-is-scored) defines it, or this card's Progress names each shortfall with its owner, as cards 084, 103, 115 and 131 do for milestones 1 to 4.

## In scope

- Offline: audit milestone 5's declarations and fixable divergences, fix what the twin can, declare the rest by root cause; gather the capture tasks cards 139 to 147 left in `backlog/` into the runbook in [test org](../../docs/test-org.md), with what waits for the writer App or admin.
- Check the consumer workflows end to end: gh `pr view`, `pr checks`, `pr status` and the CI-gating pipeline, against the base world and the lab world.
- Update [milestones.md](../milestones.md) if the milestone's status changed, and the domain's doc if its shape did.

## Done when

- [x] Offline part done: 0 unexplained, every shortfall owned, the capture runbook ready to run.
- [x] `mise run verify` passes.

## Progress

Full verification passed with the pinned gh required. All 51 registered examples passed. The base world exercises populated `gh pr view`, `pr checks` and `pr status` and an end-to-end CI gate. The existing lab differential agrees without a `pr status` exception. `TestConsumerGatesMergeOnChecks` and its lab-seeded counterpart exercise refusals and a successful merge; the lab test adds a disposable PR and a rule locally, without changing recordings.

The offline audit after cards 143–146 found **no missing implementations in the revised scope**, but milestone 5 is **not MET**. `mise run fidelity` reports:

| Surface           | Implemented | Recorded                 |
| ----------------- | ----------- | ------------------------ |
| REST              | 15/15       | 0 in each pinned version |
| GraphQL fields    | 171/171     | 0                        |
| GraphQL mutations | 5/5         | 0                        |

No scenario belongs to milestone 5 yet. There are no recorded divergences to fix or declare for it; the full replay has zero unexplained differences. No recording, baseline or scoring condition was relaxed.

**Scope reconciliation.** Added annotation IDs and suite web links. The original 177 fields included six inherited fields on `WorkflowRunConnection` and `WorkflowRunEdge`. The pinned schema reaches those wrappers only through `Workflow.runs`, already deferred to Actions. As in [130b](../done/130b-graphql-pull-last-fields.md), [the rules](../../internal/scope/graphql.rules) explicitly defer the wrappers with their parent, not credit them as implemented. This leaves 171 fields, with field-query coverage in `cmd/scope queries 5`.

**Evidence owners.** [147](147-capture-checks.md) owns all missing recordings, lab chapters and replay fixes. The [runbook](../../docs/test-org.md#runbook-milestone-5s-captures) assigns empty reads to A, status writes and refusals to B, Actions jobs, steps, reruns and populated CLI comparisons to C, and App writes, preferences and branch protection to D. Jack owns the workflow grant, writer App installation and restored admin access. Keep unsupported cases explicit, including Actions reruns, until observations settle them. Re-run this audit after importing captures with `Milestone: 5`; a successful offline workflow cannot substitute for that evidence.
