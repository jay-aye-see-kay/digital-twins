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

- [ ] Each input and each refusal is tested; an edit by REST after a GraphQL create keeps the settings REST can't express (B21).
- [ ] Workflow test `TestConsumerProtectsReleases` in `internal/server` (create `release/*` with checks and an approval; a new `release/2.0` is guarded at once; edit the pattern; `branchProtectionRuleConflicts` names an exact rule; delete), registered in `cmd/contracts`.
- [ ] Milestone 6's 83 fields and 3 mutations all implemented in `mise run fidelity`'s block.
- [ ] Docs: the mutations in [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules); the build state.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
