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
| 6 | [Branch protection](../docs/milestones-scope.md#milestone-6-branch-protection), then rulesets and the merge queue | Protection, [rulesets](../docs/rulesets.md) and the [merge queue](../docs/merge-queue.md) implemented, all believed, not MET | Captures, which need admin ([protection](backlog/capture-branch-protection.md), [rulesets](backlog/capture-rulesets.md), [merge queue](backlog/capture-merge-queue.md)) | [The check](backlog/milestone-six-check.md); done [166](done/166-branch-rule-model.md) to [179](done/179-strict-review-rules.md), [auto-merge](done/222-auto-merge.md), [224](done/224-ruleset-model.md) to [238](done/238-rulesets-end-to-end.md), merge queue [248](done/248-design-merge-queue.md) and [254](done/254-log-deadlines.md) to [261](done/261-merge-queue-end-to-end.md); backlog [protection's own queue](backlog/merge-queue-cards.md#9-protections-own-queue) |
| 7 | [Webhooks](../docs/milestones-scope.md#milestone-7-webhooks): deliveries to Apps, then to repository and organisation hooks | Implemented for Apps and for a repository's and an organisation's own webhooks, with the [events feed](../docs/events-feed.md), all believed, not MET | A test push, the events with no cause here, and captures | [180](done/180-scope-webhooks-milestone.md) to [192](done/192-example-reviewer-app.md), [250](done/250-issue-webhooks.md) to [253](done/253-repository-event-webhooks.md), [263](done/263-organisation-webhooks.md) to [267](done/267-issue-link-webhooks.md); backlog [webhooks](backlog/webhooks.md) |
| 8 | [Packages](../docs/milestones-scope.md#milestone-8-packages): REST and the registries, container first, then npm | [Implemented](../docs/packages.md) for containers and npm, mostly believed, not MET | A replay of the registries, and captures | [218](done/218-probe-public-registries.md) to [220](ready/220-milestone-eight-check.md), [280](done/280-registry-replay.md); backlog [package registries](backlog/package-registries.md) |
| 9 | [Actions](../docs/milestones-scope.md#milestone-9-actions): runs and jobs, webhooks, writes, workflow files, then logs, tokens and artifacts | Built from the documentation, not MET: [what is built](../docs/actions.md#what-is-built) is believed until captured | Captures, and [what is refused by name](../docs/actions.md#refusals) | [Actions cards](backlog/actions-cards.md); done [296](done/296-actions-run-plans.md) |
| 10 | [Releases](../docs/milestones-scope.md#milestone-10-releases): a repository's releases, their tags, then assets, webhooks and GraphQL | Built from the documentation, [all believed](../docs/domain-releases.md), not MET | Assets, webhooks, GraphQL, and [captures](backlog/capture-releases.md) | done [357](done/357-release-model-rest.md) |
| 11 | [One state](../docs/one-state.md): the write log goes, then snapshots and `/__control` | Planned | All of it | [394](done/394-engine-and-npm.md) to [415](ready/415-one-state-review.md) |

Later, not planned yet: Copilot data. The Buildkite twin is planned [with Actions](../docs/ci-plan.md).

**Order now (Jack, 2026-12-30): [one state](../docs/one-state.md), and nothing else** until [415](ready/415-one-state-review.md) is done, on the branch `one-state`, by [up to four subagents](../docs/one-state.md#who-does-it). Every other card waits, whatever its number.

| Step | Cards | At once |
| --- | --- | --- |
| The engine | [394](done/394-engine-and-npm.md) with npm's twin | 1 |
| GitHub's twin on it, then one thin path whole; Buildkite's beside them | [395](done/395-github-on-the-engine.md), then [396](done/396-github-thin-path.md); [397](done/397-buildkite-on-the-engine.md) | 2 |
| GitHub's areas, the longest first | [399](done/399-repositories-apps-tokens.md), [401](done/401-git-and-releases.md), [405](done/405-rules-merges-queue.md) merging and [406](done/406-actions-runs.md) Actions; then [403](done/403-pull-requests-and-reviews.md), [400](done/400-issues-and-comments.md), [398](done/398-people-and-organisations.md), [402](done/402-checks-and-deployments.md), [404](done/404-packages-and-harness.md). Beside them went [407](done/407-all-state-as-rows.md), all state as rows | up to 4 |
| All green, the log gone, and the speed back | [408](done/408-delete-the-log.md), [416](done/416-speed.md) | 2 |
| The control plane | [409](done/409-control-path.md), then [410](done/410-snapshots.md) snapshots, [411](done/411-github-control.md) GitHub's, [412](done/412-buildkite-npm-control.md) the others' | 3 |
| The end | [413](done/413-no-more-events.md) no more writes, [417](ready/417-names.md) names, [418](done/418-a-fault-leaves-nothing.md) to [421](ready/421-the-tests-time.md) what the reviews found, [414](ready/414-one-state-check.md) the check, [415](ready/415-one-state-review.md) two reviews and what they find | 1 to 4 |

**Before that (Jack, 2026-12-23).** The CODEOWNERS follow-up (194 to 197), then milestone 8's container slice and npm, with [auto-merge](done/222-auto-merge.md) and [rulesets](backlog/ruleset-cards.md) alongside. The capture and check cards of 1 to 5 wait on the lab's admin.

**Decisions.** Jack set the plan and the order of 1 to 4 on 2026-12-03 ([writes now](../docs/writes-now.md)). 6 was decided on 2026-12-20. 7 and 8 were decided on 2026-12-21: webhooks before packages, since they cut across every domain.

## Evidence and readiness

Track readiness per scenario, separately from the milestones. [Contract examples](../docs/contracts.md) can be completed offline against documented behaviour, and a believed implementation can proceed without waiting for a missing viewer (including the writer App) or an unrelated recording: those are prerequisites of their own capture and check cards only. No offline pass promotes a milestone to MET; only real evidence closes a verification gap.

`MILESTONE=N go run ./cmd/fidelity graphql-coverage` lists the coordinates with no capture. Prefer targeted read-only runs on existing fixtures.

Captures need the test org's credentials, which only Jack's personal machine has, so each milestone's are made as one batch and everything else can run anywhere. Cards that need the org say so in a `Needs test org:` line.
