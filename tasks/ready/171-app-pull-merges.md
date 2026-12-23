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

- [ ] The access tables (`TestAppConversationAccess`, `TestAppConversationReach` and their GraphQL twins, or ones like them) cover the five writes: no grant, narrowed, not reached, private and public.
- [ ] Workflow test `TestAppMergesPull` in `internal/server`: an App with `contents:write` is refused while a check is missing, reports it, approves and merges; one without is refused with no-grant; both APIs, both REST versions; a clone has the merge commit with the bot as author. Registered in `cmd/contracts`.
- [ ] `TestAppReviewGateRefusals` no longer lists the merge as unsupported.
- [ ] Docs: [App writers](../../docs/app-writers.md), a section "Merges" and the "not supported" line; the build state here.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
