# 144: Required status checks and gh pr checks

Depends on: 142

## Goal

A branch can require status checks, and the reads that show it work: `isRequired(pullRequestId:)` on `StatusContext` and `CheckRun`, `Ref.branchProtectionRule` and `Repository.branchProtectionRules` with the fields milestone 5 scopes, REST's `required` on a combined status entry, so `gh pr checks` (with `--required`) and `gh pr status` work against the twin.

## Context

[Checks domain](../../docs/domain-checks.md#causes): the rule is seeded (story and `/_twin/events`), not written through the API; protection's REST and GraphQL writes are milestone 6 ([scope](../../docs/milestones-scope.md#milestone-5-checks-and-statuses)). It joins `review_rule_set` ([pull request events](../../docs/domain-pull-requests.md)) as one branch rule: a `BranchProtectionRule` shows both, and its review fields come from the existing rule. gh's queries are in `cmd/github-twin/gh_test.go` (`pr checks`, `pr status` in `notImplementedCases`); `pr status` also needs the `review-requested:` search qualifier, now declared in `gh_differential_test.go`.

## In scope

- Event `branch_checks_rule_set` (admin; branch, required contexts each with an optional App, strict), and the rule's node ID (`BPR_`, believed), database ID and `pattern` (the branch name: the twin's rules are per branch, not glob patterns, and a pattern is refused by name).
- `isRequired` by `pullRequestId` or `pullRequestNumber` (false without one, believed); `BranchProtectionRule`'s milestone 5 fields (`requiresStatusChecks`, `requiresStrictStatusChecks`, `requiredStatusCheckContexts`, `requiredStatusChecks { app context }`, `requiresApprovingReviews`, `requiredApprovingReviewCount`, `dismissesStaleReviews`, `matchingRefs`, `repository`); every other field stays not implemented (milestone 6).
- REST: the combined status entries' `required` (open question C6: implement what the doc decides, and say it's believed).
- The `review-requested:` search qualifier for issues and pull requests, with `user-review-requested:` if it is the same rule ([search extras](../backlog/search-extras.md) for the rest).
- gh: `pr checks`, `pr checks --required` and `pr status` move to works; re-run the gh differential and shrink `declaredGhDiffs`.

## Out of scope

The merge gate and `mergeStateStatus` (145); protection writes and the rest of `BranchProtectionRule` (milestone 6).

## Done when

- [x] Workflow test `TestConsumerRunsGhPrChecks` (gh `pr checks` and `pr status` on a pull request with required and optional contexts, both passing and failing, exit codes as gh documents), registered in `cmd/contracts`.
- [x] Docs: `docs/checks.md`, domain-checks.md, server.md's gh table; milestones row 5.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Outcome

The seeded branch rule combines review requirements with required contexts, optional App pins and strictness. Both APIs read the rule: GraphQL exposes the scoped branch protection fields and `isRequired`, REST the branch summary and combined statuses by branch. Clearing, renaming and replacing rules are covered, including rejecting ambiguous renames before append. Protected Contents writes now compare permission levels rather than permission names.

Search understands `review-requested:` and viewer-relative `author:@me`; direct-only and team-only qualifiers remain separate work. The pinned CLI contract checks required versus optional results and exit codes, authored PRs and requested reviews. The recorded `pr status` difference is removed. Populated results and policy are believed pending [147](../ready/147-capture-checks.md). The agreement bump test now covers the new rule event. The checks shard compares required statuses on a branch with `isRequired` on its PR; the git shard compares branch protection. These add selected entities; sampling and trace skips are unchanged.
