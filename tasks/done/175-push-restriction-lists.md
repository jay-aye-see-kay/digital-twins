# 175: Push restrictions and block creations

Depends on: 173, 174 (both change the update function)

In parallel with: 179.

## Goal

A rule can say who may push to a branch and who may create one that matches, and REST reads and edits those lists of users, teams and Apps.

## Context

[Who gets past](../../docs/domain-branch-protection.md#who-gets-past): an admin, and an App with `administration:write`, is always past a restriction, `enforce_admins` or not; everyone else must be listed, and still needs the pull request and the checks. [What a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch) for creations: only `block_creations` with restrictions stops one, tested by a third party in five cases.

## In scope

- `pushers` and `block_creations` off the refused list. The restricted violation on updates and creations (`ref_created`, a first `commits_pushed`, `createCommitOnBranch`, `commit_reverted`'s new branch, a rename's new name if a rule matches it), first after the lock; the restricted block on a merge by someone not listed (B6: `mergeStateStatus` doesn't move). A creation refused over `POST /git/refs`: a named 501 (B15); over `git push`, the GH006 lines.
- `block_creations` without restrictions is taken and reads back false.
- `restrictions` in `PUT` and in the rendered rule (`url`, `users_url`, `teams_url`, `apps_url` and the lists, in the spec's objects), null to turn it off.
- The 14 operations under `/restrictions`: get and delete it; get, add, set and remove `users`, `teams` and `apps`, each answering the whole list. Read [the spec's bodies](../../docs/domain-branch-protection.md#reading-and-writing-rules): `teams` takes a bare array too. An unknown login, someone without write, an App that isn't installed with `contents:write`, more than 100 in all: a 422 if the spec's description says it, else refused by name.
- `restrictions/apps` for an App: listing itself doesn't grant it anything it hasn't.

## Out of scope

GraphQL's `pushAllowances` (176 and 177 read and write what this enforces).

## Done when

- [x] Table tests: writer listed, not listed, by team, an App listed and not, an admin with `enforce_admins`, for an update, a creation and a merge; with and without a pull request required.
- [x] Workflow test `TestConsumerReleaseBranchesAreRestricted` in `internal/server` (a release App alone may create and push `release/*`; a writer's push and branch creation are refused; the lists are edited over REST and it follows), registered in `cmd/contracts`. Its rule is a wildcard: made by a seeded event, or GraphQL if 177 is done.
- [x] Docs: the restriction rows of [who gets past](../../docs/domain-branch-protection.md#who-gets-past) and of what a rule does to a branch; the build state.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** A rule says who may push (`pushers`) and make a branch (`block_creations`), and the twin holds everyone else to it: at a push, an API write, a creation and a merge. REST has `restrictions` in the whole rule and all 14 operations under it, and GraphQL's settings for it, which 176 and 177 left refused, are served. All of it is believed: no capture has a rule with a restriction. The rules are in [who gets past](../../docs/domain-branch-protection.md#who-gets-past), [what a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch) and [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules).

- **The domain**: [pushers.go](../../internal/eventlog/prdomain/pushers.go) has who a list may name and the merge's gate; `Violations` has the restricted violation; `checkCreation` is asked by every event that makes a branch. `ProtectionRule.Kept` is what drops `block_creations` without a restriction, wherever a rule is stored or compared.
- **REST**: [service_protection_pushers.go](../../internal/github/rest/service_protection_pushers.go). One function each reads and changes the three lists; `namesFrom` (was `contextsFrom`) reads their bodies.
- **Webhooks**: a rule that lets only users push is delivered, with their logins. One that names a team or an App, or did before the edit, is still withheld (W65).
- **Tests**: `TestRestrictedChanges`, `TestMergeIntoARestrictedBranch`, `TestBranchesMadeAskTheRule`, `TestWhomARuleLetsPush`, `TestAPusherWhoLostWrite`, `TestBlockCreationsNeedsARestriction` (domain); `TestProtectionRestrictions`, `TestProtectionPlaceOfRestrictions`, `TestRestrictionLists`, `TestRestrictionListsRefused`, `TestTooManyPushers`, `TestRestrictionsPartlyShown`, `TestRestrictionsUnderAWildcard`, `TestRestrictedDoors` (REST); `TestBlocksCreationsReverts` (GraphQL); `TestPushRestricted` (git); `TestDoorsUnderARestriction`, `TestMergesUnderARestriction`, `TestBranchesMadeUnderARestriction` and `TestConsumerReleaseBranchesAreRestricted`, registered as a contract. The workflow's branches are `releases/*`, not `release/*`: the story's repository has a branch called `release`, beside which git can't have one.

**Refused by name**, as no document gives GitHub's answer: a creation the rule refuses, over REST or GraphQL (B15); letting someone push who isn't there, can't write or is an App without `contents:write`, and more than 100 in all, a limit the description states without its answer (B31); taking off someone who isn't on the list (B32); the list of teams on its own when one of them has child teams (B33); a `PUT` that leaves out `apps` when the rule has some (B21); a write to a list of a wildcard's (B23).

**Decisions**, all believed:

- All three lists take a bare array as well as an object. The description says so for teams alone; go-github sends an array for all three.
- Turning the restriction off takes `block_creations` along, over both APIs.
- Someone on the list who loses write stays on it through later edits, and can't push.
- A deletion the rule allows isn't held by the restriction.
- An admin's asynchronous merge past a restriction isn't refused for want of `bypass_rules`, unlike past the rest of a rule: an admin is always let push.

**Tests that changed, and why**, each because the setting is served now:

- `TestUnbuiltProtectionSettings` lost its rows `pushers` and `block_creations`; `TestProtectionUnbuilt` its two bodies with `block_creations` and `restrictions`; `TestRuleRefusals` its three rows, now in `TestCreateRuleInputs`.
- `protectionCalls`, which the tests of who may ask go through, has the 14 operations too.
- `TestProtectionRuleWebhooks` has three more steps and reads the logins; `TestProtectionRuleWebhooksWithheld` has three more.
- Three contract descriptions in `cmd/contracts` said restrictions were refused.

No seed, fixture, recording, declaration or event type changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** The four new reads are in `gitRESTUnmatched`, as the other parts of the rule are: `TestProtectionRESTWritesReadBackAcrossAPIs` compares them, with 12 more writes. The protection entity, which only the writes tests compare, has four more columns: restricted or not, and the users, teams and Apps who may push. `TestProtectionMutationsReadBackAcrossAPIs` has two more steps. What the suite samples or skips didn't change.

**For [179](../ready/179-strict-review-rules.md)**

- Taking a line off `unbuilt` serves the setting over GraphQL and lets it be written over REST. `protectionObj` refuses to show dismissers through `unshown`, which then goes.
- A list to show: `actorsObj`, with `showable` asking about it before a write. `hiddenActor` is the refusal for someone the viewer can't see.
- `checkRule` is given the rule as it was, so a list can keep someone who has since lost what it asks for, as `checkPushers` does. Whom `dismissal_restrictions` may name is 179's to settle.
- `RefUpdateRule.viewerAllowedToDismissReviews` is refused by name under a rule with dismissers, and `TestRuleSettingsNoRuleHasYet` expects it.
- The webhook's `require_code_owner_review`, `require_last_push_approval` and `authorized_dismissal_actors_only` already follow the rule.
