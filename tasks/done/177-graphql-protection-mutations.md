# 177: GraphQL protection mutations

Depends on: 168, 169, 176

In parallel with: 173 or 174.

## Goal

An admin, or an App with `administration:write`, makes, edits and deletes rules by pattern over GraphQL: the only API that can write a wildcard.

## Context

[GraphQL is per rule](../../docs/domain-branch-protection.md#reading-and-writing-rules): what each mutation takes, keeps and refuses (B2, B21). [Mutations](../../docs/event-log.md#writes): `mutationWrites` and `fields.txt`; `pinChecks` is 168's, the actor function 169's.

## In scope

- `createBranchProtectionRule`, `updateBranchProtectionRule`, `deleteBranchProtectionRule`, each one event. Update keeps what isn't sent; `pattern` moves the rule, keeping its ID and place in the order; an update that changes nothing appends nothing and answers the rule (I).
- Inputs: `requiredStatusChecks` (`appId` a node ID, `"any"`, or left out as REST's) and `requiredStatusCheckContexts`; the four actor ID lists, resolving user, team and App node IDs, an unknown one `NOT_FOUND`; `restrictsPushes` without actors is a rule nobody but admins passes; turning a parent off drops its children.
- `bypassForcePushActorIds` (173 built its effect; if it isn't there yet the domain's refusal answers).
- Settings the domain still refuses: `NOT_IMPLEMENTED` by name, nothing changed. `requiresDeployments: true` and `requiredDeploymentEnvironments`: the same.
- Refusals: a pattern in use, an empty or invalid pattern, counts outside 0 to 6, a viewer without admin, a private repository without the plan, an App without the grant.
- `mutationWrites` rows with `administration=write`, open to Apps; rows in the operations table claiming the three event types beside REST's.
- The agreement suite: rules written here read back over both APIs.

## Out of scope

Rulesets. Deployments.

## Done when

- [x] Each input and each refusal is tested; an edit by REST after a GraphQL create keeps the settings REST can't express (B21).
- [x] Workflow test `TestConsumerProtectsReleases` in `internal/server` (create `release/*` with checks and an approval; a new `release/2.0` is guarded at once; edit the pattern; `branchProtectionRuleConflicts` names an exact rule; delete), registered in `cmd/contracts`.
- [x] Milestone 6's 83 fields and 3 mutations all implemented in `mise run fidelity`'s block.
- [x] Docs: the mutations in [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules); the build state.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** `createBranchProtectionRule`, `updateBranchProtectionRule` and `deleteBranchProtectionRule`, open to Apps with `administration:write`: milestone 6's GraphQL is whole, 83 fields and 3 mutations. All of it is believed: no capture sends one, or has a rule over GraphQL. The rules are in [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules).

- **The mutations**: [mutation_protection.go](../../internal/github/graphql/mutation_protection.go). `ruleWith` is a rule with what an input sends changed and the rest kept; a creation is the same on a rule with nothing on. `ruleToWrite` finds the rule an ID names and asks who may write it.
- **Shared with REST**: a new package, [rulewrite](../../internal/github/rulewrite/rulewrite.go), has what the two lists of required checks come to, and which event a write causes, none when nothing changes. REST's `checksFrom` and `writeRule` call it now, with the same answers as before.
- **Read under it**: `prproj.Reader.ProtectionByRule`, a rule with every setting by its ID.
- **Tests**: `TestCreateRuleInputs`, `TestUpdateRule`, `TestMovedRuleKeepsItsPlace`, `TestRuleRefusals` (over both mutations), `TestWhoWritesRules`, `TestSettingsOfACreation`; `TestRESTKeepsWhatGraphQLWrote` (B21); `TestConsumerProtectsReleases`, registered as a contract, which reads the App's `branch_protection_rule` deliveries too.

**Refused by name**: push restrictions and block creations (175); code owners, last push and dismissers (179), all by the domain's own list; deployments; `requiresApprovingReviews` with no count (B21); a setting of a part that is off (B30); a check whose App isn't settled (B22); a pattern no branch can have, a count outside 0 to 6, a blank context and an archived repository (B29).

**Decisions**, all believed:

- **`requiresApprovingReviews` now reads true with a count of 0.** It read false, so a client that sent `true` and 0 would have been answered `false`, and one that sent back what it read would have taken the review part off. REST shows the part, and the webhook its level, already.
- A setting of a part that is off is refused only when it asks for something. Off, 0 or an empty list is accepted, so a client that sends every input works. That covers an empty `requiredDeploymentEnvironments` too.
- `lockBranch: false` leaves `lockAllowsFetchAndMerge` alone, as REST has them: two switches.
- An App the viewer can't see is `NOT_FOUND`, in a list or as a check's `appId`, as `updateCheckSuitePreferences` has it. REST takes the same App by slug or ID.
- An App registered without its homepage is refused by name in a list, before the write, as it couldn't be shown there.
- New questions B29 and B30, in the [capture list](../backlog/capture-branch-protection.md) too.

**Tests that changed, and why**

- `TestAppReviewGateRefusals/the-rule-without-administration` also tries the three mutations, which weren't served.
- A comment in `TestProtectionRuleWebhooks` said only a seed can write a wildcard.

No expectation was removed or loosened, and no seed, fixture, recording, declaration or event type changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** One new test, `TestProtectionMutationsReadBackAcrossAPIs`, which sends the three mutations, compares the rule on three branches and the branch list after each. The protection entity, which only the writes tests compare, has one more column, `reviews on`. What the suite samples or skips didn't change.

**For later cards**

- [175](../ready/175-push-restriction-lists.md): `restrictsPushes`, `pushActorIds` and `blocksCreations` already make the rule's `Pushers` and `BlockCreations`; taking the lines off `unbuilt` serves them. `restrictsPushes: true` alone is an empty list, not nil. `restrictsPushes: false` drops the list and leaves `blocksCreations` as it is, so what that reads back as is 175's to decide. Its rows in `TestRuleRefusals` go, and get one in `TestCreateRuleInputs`.
- [179](../ready/179-strict-review-rules.md): the same for `requiresCodeOwnerReviews`, `requireLastPushApproval`, `restrictsReviewDismissals` and `reviewDismissalActorIds`.
