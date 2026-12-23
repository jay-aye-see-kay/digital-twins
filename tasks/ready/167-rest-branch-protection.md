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

- [ ] Every row of "who" and "the answers that aren't a rule" is a test, on a public and a private repository, on Free and Team.
- [ ] Workflow test `TestConsumerProtectsABranch` in `internal/server` (an admin protects `main` over REST with one approval and a check; a writer's merge is refused; approved and green it merges; the rule is removed and `GET` is a 404), registered in `cmd/contracts` with its limits.
- [ ] Docs: [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules) and the build state; `docs/server.md` where it says protection isn't served.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
