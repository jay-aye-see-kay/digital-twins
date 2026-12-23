# 145: The checks merge gate

Depends on: 144

## Goal

Required checks gate merging as on GitHub: `mergeStateStatus` and REST's `mergeable_state` gain `BLOCKED` for a required context missing, pending or failing, `UNSTABLE` for a failing optional one and `BEHIND` under a strict rule, and the merge endpoint and mutation refuse a blocked merge. A CI-gating pipeline works end to end.

## Context

[Mergeability](../../docs/domain-pull-requests.md#mergeability) computes `UNKNOWN`, `DIRTY`, `BLOCKED` (the review rule) and `CLEAN` in the tick; the new states read the rollup ([checks domain: derived state](../../docs/domain-checks.md#derived-state)). Every rule here is believed (C7): the captures hold only the review rule's `BLOCKED`. `BEHIND` needs a test of whether the head contains the base's head, which `prgit` can answer.

## In scope

- `mergeStateStatus` and `mergeable_state` from the rollup and the rule, recomputed in the tick of a status, a check run change, a push to either branch, and a rule change; the existing `mergeable` delay applies.
- REST `pulls/merge` and GraphQL `mergePullRequest` refusals, with an admin's merge past the rule as the review rule allows today.
- The `status:` search qualifier (`success`, `failure`, `pending`) on issues and pull requests.
- Not here: auto-merge waiting for checks ([auto-merge](../ready/222-auto-merge.md), milestone 6), the merge queue.

## Done when

- [x] Workflow test `TestConsumerGatesMergeOnChecks` (a pipeline polls the combined status and check runs of a pull request's head, merges when green, and is refused while a required check is pending or failing; `mergeStateStatus` through each state), registered in `cmd/contracts`.
- [x] Docs: domain-pull-requests.md's mergeability, `docs/checks.md`, rest-pull-requests.md; milestones row 5.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Outcome

The projection and the write domain share `prdomain.Gate`. Missing or non-passing required reports block a merge; strict rules require the base tip in the head, and optional non-passing reports give `UNSTABLE`. REST and GraphQL refuse blocked merges for writers, while admins can bypass the rule. The consumer contract polls statuses and check runs, checks both refusals and the unchanged base, updates a behind head, and merges after fresh CI passes.

Issue search matches `status:success`, `failure` and `pending` on the current pull request head. Unmodelled rollups are explicit errors. Capture the `error`-only case against both `status:failure` and `-status:failure`; the treatment of optional pending checks and message precedence are also believed (C7). No change to agreement selection, sampling or skips.
