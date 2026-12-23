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

- [x] `fields.txt` has every in-scope field of milestone 6 but the three payloads'; `go run ./cmd/scope` agrees.
- [x] Workflow test `TestConsumerAuditsProtection` in `internal/server` (an owner lists a repository's rules with patterns, conflicts and matching refs, paging by one; a writer reads `refUpdateRule`), registered in `cmd/contracts`.
- [x] Docs: the GraphQL half of [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules); the build state.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** 78 of milestone 6's 83 GraphQL fields, all but the three payloads' five. All of it is believed: no capture has a rule or a `refUpdateRule`.

- Every setting of a rule and its `creator`. Those the domain still refuses read false.
- `branchProtectionRuleConflicts`: one per branch for each other rule that matches it, listed by the winner and the loser.
- The four allowance connections, and each allowance by node ID (`internal/ids/ids_rule.go`).
- `Ref.refUpdateRule` for whoever sees the branch, with `viewerCanPush` from `prdomain.Violations`.

**Still refused by name**

- `requiredDeploymentEnvironments`, and `matchingRefs(query:)`, as refs' `query` isn't known either.
- An allowance's `actor` that is a team the viewer can't see.
- `viewerCanPush` where who gets past isn't known (B12, B13), and for someone the owner blocked.
- `viewerAllowedToDismissReviews` under a rule that names dismissers, and for an App wherever its dismissal is refused.

**Decisions**, in [the domain doc](../../docs/domain-branch-protection.md#reading-and-writing-rules):

- `viewerCanPush` is about the viewer, not a commit: it assumes a fast-forward whose checks passed, signed, without a merge commit.
- Access to the rule itself is as it was: a writer, a reader and a non-member of a public repository read all of it. That now includes its lists, where REST answers 404. New open question B28.
- `refUpdateRule` needs no grant of an App.

**Tests that changed, and why**

- `TestBranchProtectionRuleUnprotectedAndUnsupported` used `lockBranch` as its field that isn't implemented. That is served now, so it uses `requiredDeploymentEnvironments`.
- `TestAppReviewGate` also reads `requiresConversationResolution` over GraphQL, as 172 asked.
- `registry` in `cmd/contracts` passed the linter's 60 lines, so it has a `//nolint:funlen`.

No seed, fixture, recording, declaration or event type changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** Only `TestProtectionRESTWritesReadBackAcrossAPIs` changed. It compares 23 more columns (the switches in the rule and in `refUpdateRule`, and the bypass list by kind), and its five `restOnly` entries that waited for this card are gone. It makes one more write, every switch on, and its bypass list names an App too. One reason in `gitRESTUnmatched` is reworded. What the suite samples or skips didn't change.

**For later cards**

- [177](../ready/177-graphql-protection-mutations.md): `branchRuleModel` is the payloads' rule, `ruleOf` finds one by node ID, and the five payload fields go in `fields.txt`. A `force_pushers` list, which only a seed can write today, already reads back.
- [175](../ready/175-push-restriction-lists.md): `pushAllowances`, `restrictsPushes` and `blocksCreations` read the rule already. `TestRuleSettingsNoRuleHasYet` builds one straight in the projection, and can use an event then.
- [179](../ready/179-strict-review-rules.md): the same for its three settings, and `ViewerAllowedToDismissReviews` has a refusal to replace.
- [The capture list](../backlog/capture-branch-protection.md) should add B28 to its first step: a rule and an allowance by node ID as each viewer, and `viewerCanPush` under a required pull request and under checks alone.
- 164, 169 and 172 link this card in `ready/`.
