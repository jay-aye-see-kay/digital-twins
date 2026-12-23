# 176: GraphQL reads of protection rules

Depends on: 166

In parallel with: 169.

## Goal

Every in-scope field of `BranchProtectionRule` is served, with its conflicts and its allowance connections, and `Ref.refUpdateRule` tells a viewer who isn't an admin what guards a branch.

## Context

[GraphQL is per rule](../../docs/domain-branch-protection.md#reading-and-writing-rules). Milestone 5 serves 12 fields from [resolver_rule.go](../../internal/github/graphql/resolver_rule.go); [adding a field](../../docs/graphql-codegen.md). `docs/scope/graphql.txt`, milestone 6, is the list: 83 fields with connections, edges and payloads.

## In scope

- The settings as they are in the rule: `allowsDeletions`, `allowsForcePushes`, `blocksCreations`, `isAdminEnforced`, `lockBranch`, `lockAllowsFetchAndMerge`, `requireLastPushApproval`, `requiresCodeOwnerReviews`, `requiresCommitSignatures`, `requiresConversationResolution`, `requiresLinearHistory`, `restrictsPushes`, `restrictsReviewDismissals`. A setting the domain still refuses reads false, truthfully: no rule can have it. `requiresDeployments` is false for the same reason; `requiredDeploymentEnvironments` stays not implemented.
- `creator`; `branchProtectionRuleConflicts` and its type; `matchingRefs(query:)` if refs' `query` is known by then, else it stays refused.
- `pushAllowances`, `bypassPullRequestAllowances`, `bypassForcePushAllowances`, `reviewDismissalAllowances`: connections over the rule's actor lists, `actor` a user, team or App as the viewer may see it, each allowance a node by ID. Empty until a card allows the setting; test them on the projection with a rule built in the test.
- `Ref.refUpdateRule` for anyone who sees the ref: the effective rule's switches, `viewerCanPush` and `viewerAllowedToDismissReviews` from 169's function if it is there, else a refusal by name where a rule has an exemption. `viewerCanPush` under a required pull request is false for a writer (believed).
- Access as it stands today for `branchProtectionRules` and `node`, tested for an admin, a writer, a reader, an App with and without `administration:read`.
- The agreement suite: REST's rendered rule against these fields, if 167 is done.

## Out of scope

The mutations (177).

## Done when

- [ ] `fields.txt` has every in-scope field of milestone 6 but the three payloads'; `go run ./cmd/scope` agrees.
- [ ] Workflow test `TestConsumerAuditsProtection` in `internal/server` (an owner lists a repository's rules with patterns, conflicts and matching refs, paging by one; a writer reads `refUpdateRule`), registered in `cmd/contracts`.
- [ ] Docs: the GraphQL half of [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules); the build state.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
