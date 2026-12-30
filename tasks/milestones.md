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
| 6 | [Branch protection](../docs/milestones-scope.md#milestone-6-branch-protection), then rulesets and the merge queue | Protection, [rulesets](../docs/rulesets.md) and the [merge queue](../docs/merge-queue.md) implemented, all believed, not MET | Captures, which need admin ([protection](backlog/capture-branch-protection.md), [rulesets](backlog/capture-rulesets.md), [merge queue](backlog/capture-merge-queue.md)) | [The check](backlog/milestone-six-check.md); done [166](done/166-branch-rule-model.md) to [179](done/179-strict-review-rules.md), [auto-merge](done/222-auto-merge.md), [224](done/224-ruleset-model.md) to [238](done/238-rulesets-end-to-end.md), merge queue [248](done/248-design-merge-queue.md) and [254](done/254-log-deadlines.md) to [262](done/262-protection-merge-queue.md) |
| 7 | [Webhooks](../docs/milestones-scope.md#milestone-7-webhooks): deliveries to Apps, then to repository and organisation hooks | Implemented for Apps and for a repository's and an organisation's own webhooks, with the [events feed](../docs/events-feed.md), all believed, not MET | The events with no cause here, and captures | [180](done/180-scope-webhooks-milestone.md) to [192](done/192-example-reviewer-app.md), [250](done/250-issue-webhooks.md) to [253](done/253-repository-event-webhooks.md), [263](done/263-organisation-webhooks.md) to [267](done/267-issue-link-webhooks.md); backlog [webhooks](backlog/webhooks.md) |
| 8 | [Packages](../docs/milestones-scope.md#milestone-8-packages): REST and the registries, container first, then npm | [Implemented](../docs/packages.md) for containers and npm, mostly believed, not MET | Captures | [218](done/218-probe-public-registries.md) to [220](ready/220-milestone-eight-check.md), [280](done/280-registry-replay.md); backlog [package registries](backlog/package-registries.md) |
| 9 | [Actions](../docs/milestones-scope.md#milestone-9-actions): runs and jobs, webhooks, writes, workflow files, then logs, tokens and artifacts | Built from the documentation, not MET: [what is built](../docs/actions.md#what-is-built) is believed until captured | Captures, and [what is refused by name](../docs/actions.md#refusals) | [Actions cards](backlog/actions-cards.md); done [296](done/296-actions-run-plans.md) to [393](done/393-job-waits-for-its-environment.md) |
| 10 | [Releases](../docs/milestones-scope.md#milestone-10-releases): a repository's releases, their tags, then assets, webhooks and GraphQL | Built from the documentation, [all believed](../docs/domain-releases.md), not MET | [Captures](backlog/capture-releases.md) | done [357](done/357-release-model-rest.md) to [362](done/362-example-generates-notes.md) |
| 11 | [One state](../docs/one-state.md): the event log goes, then snapshots and `/__control` | Done, once 415 has merged it | [What the reviews leave](ready/415-one-state-review.md) | [394](done/394-engine-and-npm.md) to [415](ready/415-one-state-review.md) |

Later, not planned yet: Copilot data. The [Buildkite](../docs/buildkite.md) and [npm](../docs/npm.md) twins have no milestones: each design says what is built.

**Order now.** One state (11) was alone on the way from 2026-12-30, cards [394](done/394-engine-and-npm.md) to [421](ready/421-the-tests-time.md); the last is [415](ready/415-one-state-review.md), the merge. After it, no order is set, and it is Jack's to set:

- **What waits for him**: [422](ready/422-read-traces.md), and the [questions of 414](ready/414-one-state-check.md#for-jack).
- **What waits for the test org**, which only his machine reaches, and for the lab's admin: the captures and checks of 1 to 5 ([046](ready/046-test-org-personas.md) to [148](ready/148-milestone-five-check.md)), [219](ready/219-capture-private-packages.md), [220](ready/220-milestone-eight-check.md).
- **What any machine can do**: [149](ready/149-attest-release-artifacts.md), and [backlog](backlog/) lists such as [npm's second slice](backlog/npm-cards.md) and [Slack's twin](backlog/slack-cards.md).

**Decisions.** Jack set the plan and the order of 1 to 4 on 2026-12-03 ([writes now](../docs/writes-now.md)). 6 was decided on 2026-12-20. 7 and 8 were decided on 2026-12-21: webhooks before packages, since they cut across every domain.

## Evidence and readiness

Track readiness per scenario, separately from the milestones. [Contract examples](../docs/contracts.md) can be completed offline against documented behaviour, and a believed implementation can proceed without waiting for a missing viewer (including the writer App) or an unrelated recording: those are prerequisites of their own capture and check cards only. No offline pass promotes a milestone to MET; only real evidence closes a verification gap.

`MILESTONE=N go run ./cmd/fidelity graphql-coverage` lists the coordinates with no capture. Prefer targeted read-only runs on existing fixtures.

Captures need the test org's credentials, which only Jack's personal machine has, so each milestone's are made as one batch and everything else can run anywhere. Cards that need the org say so in a `Needs test org:` line.
