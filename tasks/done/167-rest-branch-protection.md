# 167: REST branch protection

Depends on: 166

In parallel with: nothing (168 to 172 build on its REST file).

## Goal

An admin, or an App with `administration:write`, reads, sets and removes a branch's protection with `GET`, `PUT` and `DELETE /repos/{o}/{r}/branches/{b}/protection`, and reads, changes and removes its review part. The lab's rules come from the recorded requests, not a seed.

## Context

[Reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules): who gets which answer, the answers that aren't a rule, what `PUT` replaces and keeps, wildcards. The six operations: `repos/get-`, `update-` and `delete-branch-protection`, `repos/get-`, `update-` and `delete-pull-request-review-protection`. [Adding an operation](../../docs/rest-codegen.md); [writes](../../docs/event-log.md#writes). Recorded answers in both versions: `PUT` 200 (`merge-gate` 002, `merge-ok` 002, `review-decision` 002, `git-rest` 252, 260, 579, 587), `PATCH` 200 (`review-decision` 072, 096), `DELETE` 204 (`merge-gate` 155, `merge-ok` 077, `review-decision` 137, `git-rest` 262, 589). `captures/` has the bodies sent.

## In scope

- The six operations over both REST versions, in one new file each for reads and writes, with a row each in `internal/github/optable/pulls.txt` (App column: served, `administration=read` or `write`; scopes `""`, captured). An App's token is judged as [App writers](../../docs/app-writers.md#three-separate-questions) says.
- The whole object rendered: every switch as `{enabled}`, in the captured key order, absent parts absent. One function renders a rule; one builds a `ProtectionRule` from a body. Cards 169, 173 to 175 and 179 only add to them.
- A body that turns on a setting the domain still refuses is the named 501, and nothing changes. A switch sent as `false` or null is fine.
- `required_status_checks`: `checks` with an `app_id`, `-1`, or left out for a name no run in the repository has had (any source). Left out with a run on record: named 501 until 168. `contexts` the same.
- Wildcards: reads show the effective rule, `PUT` makes the exact rule, `DELETE` and the review part's writes on a wildcard's branch are named 501s (B23).
- **The replay**: these operations claim the three event types, so `merge-gate`, `merge-ok` and `review-decision` send their recorded protection writes ([writes in the replay](../../docs/fidelity.md#writes)). `git-rest`'s second half of each pass (260 to 262, 587 to 589, `enforce_admins` false) replays too: shrink `causeBranchProtection` in `declarations_051_milestone3.go` to what still needs 169 and 173, and correct its text.
- The agreement suite: a rule written over REST, read back over both APIs.

## Out of scope

The other 27 operations (168, 169, 174, 175). Any new effect.

## Done when

- [x] Every row of "who" and "the answers that aren't a rule" is a test, on a public and a private repository, on Free and Team.
- [x] Workflow test `TestConsumerProtectsABranch` in `internal/server` (an admin protects `main` over REST with one approval and a check; a writer's merge is refused; approved and green it merges; the rule is removed and `GET` is a 404), registered in `cmd/contracts` with its limits.
- [x] Docs: [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules) and the build state; `docs/server.md` where it says protection isn't served.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** An admin, or an App with `administration`, reads, sets and removes a branch's protection over REST, whole and by its review part, in both versions.

- **REST**: [service_protection.go](../../internal/github/rest/service_protection.go) (`protected` answers who may ask and every case that isn't a rule; `protectionObj` renders a rule, `reviewsObj` and `requiredChecksObj` its parts) and [service_protection_write.go](../../internal/github/rest/service_protection_write.go) (`ruleFrom` builds a rule from a body with `reviewsFrom` and `checksFrom`; `writeRule` records it; `wrongType` is the 422 for a body of the wrong shape).
- **Reads under it**: [read_protection.go](../../internal/projection/prproj/read_protection.go) (a branch's effective rule with every setting and list, and whether an App ever reported a check) and `orgproj`'s `OrgPlanName`. `prdomain.CheckPlan` is exported, so the API and the domain ask one plan rule.
- **Generator**: `protectionBody` in `trim.go` lets a `PUT` leave out `contexts` and send a switch as null.
- **Tests**: who, the answers that aren't a rule, both plans, Apps, exact bodies, events, unbuilt settings, refused bodies, checks and wildcards in `service_protection_test.go`; `TestConsumerProtectsABranch`, registered as a contract.

**The replay.** `merge-gate`, `merge-ok` and `review-decision` now send their protection writes, and all eight match GitHub in full. The total stays 95.8%, of 562,809 values instead of 562,834 (a 501's extra keys are gone), with 122 fewer diverging and 0 unexplained.

**`git-rest`'s second halves are sent but don't match, though this card expected them to.** GitHub refused the deletion at 258 and 585. The twin makes it, because the refs API doesn't ask about protection until [173](../ready/173-protected-branch-updates.md), so 260 to 263 and 587 to 590 find no branch. 169 alone won't fix them: they need 169 and 173. `causeBranchProtection` now covers 255 to 263 and 582 to 590 and says so. 253, 254, 580 and 581 have a cause of their own, `causeEnforceAdmins`, which goes with 169.

**A step where a served write still refuses.** The replay failed on any 501 from an operation in the table, and 252 and 579 ask for `enforce_admins`. `RefusedWrites` in `writes.go` lists such steps with why, and fails once the twin answers one, so 169 has to take them out ([the replay's writes](../../docs/fidelity.md#writes)).

**Decisions**, in [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules), all believed: the order the questions are asked in; the words of a part that is off and of a wrong type or count; `{}` as reviews with one approval; a write that changes nothing records nothing; `contexts` optional beside `checks`; `enforcement_level` left out.

**Existing tests and fixtures changed:**

- `TestWriteEffects` and `unimplementedEffects` used `repos/update-branch-protection` as their unimplemented write. They use `repos/create-release`.
- `unsupported.txt` loses `git-rest` 260, 262, 587 and 589 and all of `merge-gate`, `merge-ok` and `review-decision`. The four `git-rest` steps are now served and wrong (404), not unsupported.
- `internal/world/stories/app-reviewer.jsonl` was stale on the base commit: it still had 166's deleted `review_rule_set`. `mise run gen` rewrote that one line.

**Agreement suite.** One new writes test, `TestProtectionRESTWritesReadBackAcrossAPIs`, and two lines in `gitRESTUnmatched` for the two reads, which only that test compares. No entity, sample or skip changed.

**Found to be wrong**: `docs/server.md` never said protection isn't served. `docs/app-writers.md` and `docs/checks.md` did, and are corrected.

**For later cards:**

- [168](../ready/168-rest-required-checks.md): `checkApp` is the refusal to replace, `AppReported` the read behind it. It counts commit statuses by a bot as well as check runs.
- [169](../ready/169-admin-merge-bypass.md): `reviewsObj` refuses to render `bypassers` (`unshown`) and `ruleFrom` already refuses a `PUT` that leaves a list out. Take 252 and 579 out of `RefusedWrites` and `unsupported.txt`.
- [173](../ready/173-protected-branch-updates.md), [175](../ready/175-push-restriction-lists.md), [179](../ready/179-strict-review-rules.md): every switch is read, written and rendered already. Taking one off `ProtectionRule.unbuilt` is enough; a list also needs its objects in place of `unshown`.
- [164](164-scope-branch-protection.md) links to this card in `ready/`.
