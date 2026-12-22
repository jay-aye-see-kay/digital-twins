# Milestones

> Where the twin is heading, 100% fidelity for reads and writes over REST (both API versions), GraphQL and git. Ship supported workflows across domains while independent verification continues.

A milestone is at 100% when its block in `mise run fidelity` reads MET ([how it is scored](../docs/milestones-scope.md#how-a-milestone-is-scored)). That report prints the scores, `go run ./cmd/scope summary` the counts, and the check cards list each shortfall with its owner, so none of them are copied here. Edit this file only when a milestone's status changes, not when a card finishes.

| # | Milestone | Status | What is left | Next cards |
| --- | --- | --- | --- | --- |
| 0 | Foundations: engine, codegen, replay, read-only organisations and pull requests | Done | Nothing (not scoped: predates the plan) | — |
| 1 | [Organisations and users](../docs/milestones-scope.md#milestone-1-organisations-and-users) | Implemented, not MET | Recapturing `org-lifecycle` (waits on the flagged admin), reads that trail a write, `language:` in user search | [049](ready/049-capture-organisations.md), [084](ready/084-milestone-one-check.md) |
| 2 | [Issues](../docs/milestones-scope.md#milestone-2-issues) | Implemented, not MET | Four capture sittings, and Jack's answer on admin's hidden issues (in 103) | [046](ready/046-test-org-personas.md), [050](ready/050-capture-issues.md), [103](ready/103-milestone-two-check.md) |
| 3 | [Git database](../docs/milestones-scope.md#milestone-3-the-git-database): objects and refs over REST, git over HTTP, not SSH | Implemented but for 115's shortfalls, not MET | GraphQL fields and captures | [051](ready/051-capture-git-database.md), [115](ready/115-milestone-three-check.md) |
| 4 | [Pull requests](../docs/milestones-scope.md#milestone-4-pull-requests), to 100% | Implemented, mostly believed, not MET | [Captures](../docs/test-org.md#runbook-milestone-4s-captures) | [131](ready/131-milestone-four-check.md) |
| 5 | [Checks and statuses](../docs/milestones-scope.md#milestone-5-checks-and-statuses) | Implemented, all believed, not MET | [Captures](../docs/test-org.md#runbook-milestone-5s-captures) | [147](ready/147-capture-checks.md), [148](ready/148-milestone-five-check.md) |
| 4–5 | [App writers](../docs/app-writers.md): pull request automation by an installation | Implemented, all believed | Captures, which need the writer App ([open questions](../docs/app-writers.md#open-questions)) | [046](ready/046-test-org-personas.md) |
| 6 | Branch protection and rulesets, then auto-merge and the merge queue (they wait on required checks and reviews) | Not carded | Scope | backlog [auto-merge](backlog/auto-merge.md) |
| 7 | Webhooks: delivery from the event stream, signatures, retries and redelivery on the simulated clock, the webhooks REST category, the payloads of every domain built so far | Not carded | Scope | backlog [webhooks](backlog/webhooks.md) |
| 8 | Package registries: the REST `packages` category and the registries, container registry first | Not carded | Scope | backlog [package registries](backlog/package-registries.md) |

Later, not planned yet: Actions (running workflows; whether to bundle or link a runner such as nektos/act, which needs Docker, is to be planned carefully), Copilot data, the Buildkite twin.

**Decisions.** Jack set the plan and the order of 1 to 4 on 2026-12-03 ([writes now](../docs/writes-now.md)). 6 was decided on 2026-12-20. 7 and 8 were decided on 2026-12-21: webhooks before packages, since they cut across every domain.

## Evidence and readiness

Track readiness per scenario, separately from the milestones. [Contract examples](../docs/contracts.md) can be completed offline against documented behaviour, and a believed implementation can proceed without waiting for a missing viewer (including the writer App) or an unrelated recording: those are prerequisites of their own capture and check cards only. No offline pass promotes a milestone to MET; only real evidence closes a verification gap.

`MILESTONE=N go run ./cmd/fidelity graphql-coverage` lists the coordinates with no capture. Prefer targeted read-only runs on existing fixtures.

Captures need the test org's credentials, which only Jack's personal machine has, so each milestone's are made as one batch and everything else can run anywhere. Cards that need the org say so in a `Needs test org:` line.
