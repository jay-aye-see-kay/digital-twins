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

- [x] A table test over actor × setting × block, through both APIs' merges: writer, admin, admin under `enforce_admins`, a listed user, a team's member, a listed App, an unlisted App with `administration:write`. (The Apps at the domain only: neither API lets one merge until 171.)
- [x] Workflow test `TestConsumerCannotBypassWithAdminsIncluded` in `internal/server` (an owner's merge passes a missing approval, `POST enforce_admins`, the next is a 405 with GitHub's words, a listed bypasser on another rule merges), registered in `cmd/contracts`.
- [x] Docs: [who gets past](../../docs/domain-branch-protection.md#who-gets-past); the build state; `docs/domain-pull-requests.md#mergeability`'s sentence on admins links there.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** Who gets past a rule is decided in one place, and a rule may include admins and name bypassers, from a seed and over REST.

- **The function**: `prdomain.WhoPasses(actor, rule, block)` in [bypass.go](../../internal/eventlog/prdomain/bypass.go). It covers every block in the doc's table, the unbuilt ones too, and answers `Applies`, `Skipped`, or one of two cases that aren't known: `AdminApp` (B13) and `EnforcedBypasser` (B12). `Domain.held` turns that into nil, the refusal or `ErrProtectionUnmodelled`, and `prproj.Reader.RuleFor` gives an API the same actor and rule. The review and checks blocks, the contents writes, `merge-async`, `viewerCanMergeAsAdmin` and `viewerCanEditFiles` ask it.
- **REST**: the three `enforce_admins` operations, and `bypass_pull_request_allowances` written and shown. The 501 for a `PUT` that leaves a list out now names the list.
- **Tests**: `TestWhoPasses` (15 actors, both settings, 12 blocks); `TestMergePastProtection` (7 actors, both settings, 3 blocks); `TestWhoMergesPastARule` (people, through REST, GraphQL and `merge-async`); `TestContentsWritesPastProtection` and `TestCommitsPastARule`; `TestProtectionEnforceAdmins`, `TestProtectionBypassList`, `TestProtectionUnknownBypassers`, `TestProtectionSecretBypassers`; `TestConsumerCannotBypassWithAdminsIncluded`, registered as a contract.
- **Apps are tested at the domain only**, since neither API lets one merge until [171](../ready/171-app-pull-merges.md).

**Decisions**, in [who gets past](../../docs/domain-branch-protection.md#who-gets-past) and [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules), all believed:

- A listed team covers its child teams' members. Whoever makes a team is in it, so an owner who lists a team they made is a listed bypasser, and under `enforce_admins` meets B12's refusal, not the 405.
- A bypasser may commit over the contents APIs under a rule that requires no checks. With checks they are refused by name.
- `merge-async` without `bypass_rules` by a bypasser is refused by name, as an admin's is.
- A list naming a team the viewer can't see is refused by name, to read or to write.
- The branch summary's `enforcement_level` is `everyone` when the rule includes admins. It said `non_admins` for any rule with checks, which would now be wrong. The value is from GitHub's earlier docs of the field, not from the pinned description, which lists no values.

**Existing tests changed:**

- `TestUnbuiltProtectionSettings` and `TestProtectionUnbuilt`: the rows for `enforce_admins` and the bypass list are gone, as both are built.
- `protectionCalls` has the three operations too, so who may, the plan, the missing rule and wildcards are tested for all sixteen.
- `TestBranchRequiredStatusChecks` also reads the summary with admins included. Nothing it expected before changed.

**Fidelity**: 95.8% before and after, 0 unexplained. 23,632 values diverge, from 23,694; 562,801 are compared, from 562,809.

- `RefusedWrites` is empty: `git-rest` 252 and 579 are answered, and match. `unsupported.txt` loses its `git-rest` line.
- `causeEnforceAdmins` is gone, with 253, 254, 580 and 581. `causeBranchProtection` (card 173) keeps its steps, 255 to 263 and 582 to 590, with a new reason: the rule is there now, but the refs API doesn't ask about it, so the deletion at 258 succeeds and what follows finds no branch.
- No recording changed.

**Agreement suite.** `TestProtectionRESTWritesReadBackAcrossAPIs` makes three more writes and compares `enforce_admins` with the whole after each. One more line in `gitRESTUnmatched`, for that read, and one more `restOnly` field on the protection entity, the bypass list, until [176](../ready/176-graphql-protection-reads.md). No sample or skip changed.

**For later cards:**

- [170](../ready/170-conversation-resolution-gate.md): in `PRMerged.check`, when threads are open, return `d.held(ev, a, pr.base, BlockConversations, refusal)`. `asyncBypass` needs the block too.
- [171](../ready/171-app-pull-merges.md): `ErrProtectionUnmodelled` from a merge is already the named 501 and `NOT_IMPLEMENTED`. `BotLevel` makes an App with `administration:write` an admin, so the domain lets it merge without `contents:write`: the API's grant check has to refuse that. Add the App rows to `TestWhoMergesPastARule`.
- [173](../ready/173-protected-branch-updates.md): replace `CommitsPast` (used by the contents writes and `canPushHead`) with the update function, over the same `WhoPasses`. `BlockForcePush` and `BlockDeletion` hold admins too; whether the rule allows them to everyone is the caller's to ask first. If the deletion at `git-rest` 258 is refused before contents writes have GitHub's words, 259 and 586 need a `RefusedWrites` entry.
- [175](../ready/175-push-restriction-lists.md) and [179](../ready/179-strict-review-rules.md): `actorsObj` shows a list, and `showable` must ask about theirs too.
- [164](164-scope-branch-protection.md) and [167](167-rest-branch-protection.md) link this card in `ready/`.
