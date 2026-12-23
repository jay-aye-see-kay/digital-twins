# 171: An App merges a pull request

Depends on: 169

In parallel with: 178 (CODEOWNERS). Not with 170 or 179.

## Goal

An App's installation token merges a pull request and updates its branch, over both APIs, under the base's rule like any writer.

## Context

[An App that merges](../../docs/domain-branch-protection.md#an-app-that-merges): the grants, settled from GitHub's permission table, and who the bot is in the result. [App writers](../../docs/app-writers.md): the three questions a write by an App passes, the refusals' names, `openToApps` for testing before opening. Today `pulls/merge`, `merge-async` and `update-branch` are `unmodelled` in `internal/github/optable/pulls.txt`, and `mergePullRequest` and `updatePullRequestBranch` ask for `pull_requests=write` in `mutationWrites` ([mutation.go](../../internal/github/graphql/mutation.go)).

## In scope

- **Grants.** Merge: `contents=write` in both APIs (fix `mutationWrites`). Update branch: `pull_requests=write`, then `contents:write` and reach on the head's repository (fix the optable row, so `X-Accepted-GitHub-Permissions` is right too); a fork's head the installation doesn't reach is no-grant. The token as narrowed is what counts, and the domain checks the installation.
- Open `pulls/merge`, `pulls/merge-async`, `pulls/update-branch`, `mergePullRequest` and `updatePullRequestBranch` to Apps, with reach checked before anything is appended.
- **The result.** `merged_by`, `mergedBy`, the timeline's `merged`, `head_ref_deleted` under `delete_branch_on_merge`, the merge commit's author and a squash's: the bot, as [who wrote it](../../docs/app-writers.md#who-wrote-it) has bots. `viewerCanUpdateBranch` and the other `viewerCan*` a merge or update answers follow; `viewerCanMergeAsAdmin` is false.
- **Protection.** 169's function: a writer; held, or refused by name with `administration:write` (B13). An App may merge on its own counting approval. Where `reviewDecision` turns on an unknown verdict the merge stays refused by name.
- GraphQL's batch append must answer `prdomain.ErrAppPermission` as `FORBIDDEN`: today only its single append does ([162's Outcome](../done/162-shared-write-commands.md), found and left), and a merge appends a batch.
- Auto-merge, `revertPullRequest`, retargets and edits by an App stay refused.

## Out of scope

`POST /repos/{o}/{r}/merges` and refs by an App. Changing whose verdict counts.

## Done when

- [x] The access tables (`TestAppConversationAccess`, `TestAppConversationReach` and their GraphQL twins, or ones like them) cover the five writes: no grant, narrowed, not reached, private and public.
- [x] Workflow test `TestAppMergesPull` in `internal/server`: an App with `contents:write` is refused while a check is missing, reports it, approves and merges; one without is refused with no-grant; both APIs, both REST versions; a clone has the merge commit with the bot as author. Registered in `cmd/contracts`.
- [x] `TestAppReviewGateRefusals` no longer lists the merge as unsupported.
- [x] Docs: [App writers](../../docs/app-writers.md), a section "Merges" and the "not supported" line; the build state here.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** An App's installation token merges a pull request and updates its branch, over REST (both versions, `merge-async` too) and GraphQL. All of it is believed but the grants, which GitHub's permission table documents (read 2026-12-23).

- **Grants**: `contents=write` for a merge, `pull_requests=write` for an update in [pulls.txt](../../internal/github/optable/pulls.txt) and `mutationWrites`; an update's `contents:write` and reach on the head's repository in `pullwrite.AppPushesHead`, asked by both APIs. The domain asks the installation's `contents` (`Domain.pushAccess`, for `pr_merged`, `head_ref_deleted` and `branches_merged`), not the bot's role, which `administration` raises too.
- **Reach**: REST's `installationGate` for the operations of `mergeWrite`, GraphQL's `lifecyclePull`; before anything is appended.
- **`ErrAppPermission`** from GraphQL's batch append is `FORBIDDEN`.
- **`viewerCanUpdateBranch`, `viewerCanMergeAsAdmin`** and the merge's two texts answer an App from the mutations' own gate and guards.
- **A bug on the way**: `Resolver.viewerActor` looked for a person, so a merge payload's `actor` failed for a bot after the merge was made. It finds the bot now.
- **Tests**: `TestAppMergeAccess` and `TestAppMergeAccessGraphQL` (the five writes: no grant, narrowed, not reached, private, public, a fork's head, `administration` alone), `TestAppMerged`, `TestAppMergeAsync`, `TestAppMergesPastARule`, `TestAppMergeUnrenderable`, `TestAppMergeContentsAlone`, `TestAppPermissionInABatch`, `TestAppMergeViewerCan`, and the workflow `TestAppMergesPull`, registered as a contract.

**Decisions**, in [App writers](../../docs/app-writers.md#merges). Where they differ from the card:

- **A squash's author is the pull request's author, not the bot.** That is captured for people (`merge-ok`), and nothing says an App's merge differs.
- **`viewerCanMergeAsAdmin` is false for an App, but `NOT_IMPLEMENTED`** with `administration:write` under a rule that doesn't include admins: the merge itself is refused by name there (B13).
- **`pulls/get-merge-async-result` needs `contents=write`**, not `pull_requests=read`: the table lists it so.
- **The pinned specs mark `pulls/update-branch` `enabledForGitHubApps: false`**; the table and its own note contradict that, and win, as for the review comment reply.
- A locked conversation doesn't stop an App's merge or update (inferred: a lock is on comments).
- `updatePullRequestBranch` with `REBASE` is refused after the pull request is found, to people too, so that an App's missing grant is answered first. `mergePullRequest` with an `authorEmail` is still refused before anything else but an App's grant and reach.

**Existing tests changed:**

- `TestAppReviewGateRefusals`: `a-merge-by-an-app` is gone, as it is served. Its auto-merge half is `auto-merge-by-an-app`, still unsupported; `a-merge-without-contents` is new. The contracts follow.
- `TestPullViewerCanAskThenTry`: the read-only bot gets false, not `NOT_IMPLEMENTED`, for `viewerCanMergeAsAdmin` and `viewerCanUpdateBranch`.
- `TestWhoMergesPastARule` and `TestAppGrants`: more rows, for Apps. Nothing they expected before changed.
- No webhook test, declaration or recording changed.

**Fidelity**: unchanged, 95.8%: 562,801 values compared, 23,632 diverged, 0 unexplained.

**Agreement suite.** Nothing it selects, samples or skips changed.

**For later cards:**

- [172](../ready/172-app-gate-protection.md): `mender` merges with what it has. `TestAppMergesPull` sets the rule by the owner's `PUT` and is close to step 9. A branch update by an App moves the head, so it dismisses stale approvals and needs a new check run: update first.
- [192](../ready/192-example-reviewer-app.md): give the App `contents:write`, and not `administration:write`, or its merge past an unmet rule is refused by name. A merge that isn't ready is 405 (REST) or `UNPROCESSABLE`, with the first block's words; without the grant 403 or `FORBIDDEN`. None of this card's tests covers the webhooks an App's own merge sends.
- 150, 162, 164, 169 and 170 link this card in `ready/`.
