# 132: Change a pull request's base over REST and GraphQL

Depends on: 128b

## Goal

REST's `pulls/update` with `base` and GraphQL's `updatePullRequest(baseRefName:)` change a pull request's base branch, append the `base_ref_changed` timeline item card 128 models, and recompute commits, files and mergeability.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `pull-base-change-writes` (folded in here):

> Let REST's pulls/update and GraphQL's updatePullRequest change the base branch, now that the timeline models `base_ref_changed`.

Card 128 models the `base_ref_changed` event of a `pr_edited` with a new base, but REST's `pulls/update` with another `base` and `updatePullRequest(baseRefName:)` still answer not implemented. Before lifting them, decide (from GitHub's docs, believed until captured, see `capture-graphql-pull-lifecycle`): the refusals (a base equal to the head, a base that doesn't exist, a closed pull request, a base in another repository), whether a base change dismisses approvals or marks threads outdated, and the permissions. Then serve both and test through both APIs and the agreement suite's `pull request timeline` entity.

## Done when

- [ ] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.
