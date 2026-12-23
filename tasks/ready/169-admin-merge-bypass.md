# 169: Admins included, and the bypass list

Depends on: 167

In parallel with: 176 (GraphQL reads). Not with 170 or 171: all change the merge.

## Goal

Who gets past a protected base at the merge is what the rule says: admins unless `enforce_admins` is on, and the people, teams and Apps in `bypass_pull_request_allowances`.

## Context

[Who gets past](../../docs/domain-branch-protection.md#who-gets-past) has the table, its sources and the two named refusals (B12, B13). Today `reviewGate` and `mergeChecks` in [merge.go](../../internal/eventlog/prdomain/merge.go) and [gate.go](../../internal/eventlog/prdomain/gate.go) each let an admin through, `asyncBypass` ([pullwrite](../../internal/github/pullwrite/merge.go)) handles the asynchronous merge, and `viewerCanMergeAsAdmin` is any admin.

## In scope

- One pure function in `prdomain`: an actor (role, bot or person, teams, installation grants), a rule and a block in, "applies", "skipped" or "not modelled" out. Every block asks it, and later cards (170, 173 to 175, 179) do too. A bot is never an admin here: with `administration:write`, a block an admin would skip is `ErrProtectionUnmodelled` (B13).
- `enforce_admins` and `bypassers` off the refused list. A bypasser skips the review block (and code owners and last push when they come), not checks or up to date. Both settings on, and the bypasser held by a review: refused by name.
- REST: `repos/get-`, `set-` and `delete-admin-branch-protection`; `bypass_pull_request_allowances` in `PUT` and `PATCH` and rendered (users, teams, apps as the spec's objects; a list that is empty isn't there). `PUT` with the key left out over a rule that has a list: named 501 (B21).
- `mergeStateStatus` is the same for every viewer (`BLOCKED`, for an admin too, as captured). `viewerCanMergeAsAdmin` is false under `enforce_admins`. `merge-async`'s own admin bypass follows the same function.
- The contents writes' own check (`events_contents.go`: a writer refused by name, an admin let through) asks the function too, so an admin under `enforce_admins` is refused by name until 173 gives GitHub's words.

## Out of scope

Direct updates of the branch (173), push restrictions (175), GraphQL (177).

## Done when

- [ ] A table test over actor × setting × block, through both APIs' merges: writer, admin, admin under `enforce_admins`, a listed user, a team's member, a listed App, an unlisted App with `administration:write`.
- [ ] Workflow test `TestConsumerCannotBypassWithAdminsIncluded` in `internal/server` (an owner's merge passes a missing approval, `POST enforce_admins`, the next is a 405 with GitHub's words, a listed bypasser on another rule merges), registered in `cmd/contracts`.
- [ ] Docs: [who gets past](../../docs/domain-branch-protection.md#who-gets-past); the build state; `docs/domain-pull-requests.md#mergeability`'s sentence on admins links there.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
