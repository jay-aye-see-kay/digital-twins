# 092: The issue mutations and the Issue type's core fields

Depends on: 089, 090

Needs test org: to record the permitted cases card 050's part 1 couldn't: `closeIssue` as a duplicate, `unmarkIssueAsDuplicate` and `reopenIssue` of an issue whose author others can see (the script used charlie's, which is shadowed); and the mutations as an App's installation.

Shared files: new `internal/github/graphql/mutation_issue.go` and `resolver_issue.go`, a new `internal/eventlog/prdomain/events_issue_move.go` (delete and transfer), `graphql/fields.txt`, `mutationWrites`, `fieldScopes`, `fieldPermissions` and `typePermissions`, `WriteEffects`, a new `internal/fidelity/declarations_092_issues.go`, the agreement suite's `issue_entities.go`. Card 091 runs beside this one on REST; they share only the union-merged lists and `WriteEffects` (separate lines). gqlgen's generated code conflicts with any other GraphQL card: take either side and run `mise run -f gen`.

## Goal

Issues can be created, updated, closed (with a reason or as a duplicate), reopened, locked, unlocked, deleted, transferred and given a type through GraphQL, and `Repository.issue`, `issueOrPullRequest` and `node(id:)` resolve a plain issue with its core fields, so the agreement suite compares issues between the APIs.

## Context

- Recorded in `issues-graphql` (once: GraphQL has no API version): "createIssue: as each kind of author", "updateIssue and its bump", "closeIssue and reopenIssue", "lockLockable and unlockLockable", "issue types" (`updateIssueIssueType`), "transferIssue and deleteIssue" (transfer to a second throwaway repository), and the reads in "Repository.issues and what hangs off it". `transferIssue` has no REST operation.
- Card 089's events and reads, card 090's types; `docs/domain-issues.md`. Pull request mutations and fields are milestone 4's, but `lockLockable` and `unlockLockable` take any `Lockable` and should work on a pull request too (the same domain events).
- The write pattern: [event log](../../docs/writes.md#the-pieces-every-write-uses) (`r.writeGate`, `Resolver.command`, `refusals`); GraphQL input defaults stay (the same section).

## In scope

- Mutations: `createIssue` (with `labelIds`, `assigneeIds`, `milestoneId`, `issueTypeId`; `projectIds` and `issueTemplate` not implemented unless recorded), `updateIssue`, `closeIssue` (`stateReason`, `duplicateIssueId`), `reopenIssue`, `lockLockable`, `unlockLockable`, `unmarkIssueAsDuplicate`, `updateIssueIssueType`, `deleteIssue` (admin, believed; the number is never reused), `transferIssue` (to a repository of the same owner the viewer can write to; the issue gets the next number there, keeps its comments, and drops labels and milestones the target lacks, believed; `createLabelsIfMissing`), with their payloads.
- New causes: `issue_deleted` and `issue_transferred` in `prdomain`, and their projection (a transferred issue's old number answers 301 on REST to the new one if the recording shows it; a deleted one 410 or 404 as GitHub does, believed). Document both in `docs/domain-issues.md`.
- `Issue` core fields: `id`, `databaseId`, `fullDatabaseId`, `number`, `title`, `titleHTML`, `body`, `url`, `resourcePath`, `bodyResourcePath`, `bodyUrl`, `state`, `stateReason`, `closed`, `closedAt`, `createdAt`, `updatedAt`, `publishedAt`, `lastEditedAt`, `includesCreatedEdit`, `author`, `authorAssociation`, `editor`, `locked`, `activeLockReason`, `repository`, `milestone`, `labels`, `issueType`, `duplicateOf`, `viewerDidAuthor`, `createdViaEmail` (false: the twin has no email). `Repository.issue`, `Repository.issueOrPullRequest`, and `node`/`nodes` for `I_` IDs.
- `mutationWrites` entries (an App with `issues: write`, believed), scopes in `fieldScopes` (`repo` or `public_repo`), `typePermissions` for `Issue` (`issues: read`).
- Agreement: register `Issue` as an entity (REST `issues/get` from card 089 against GraphQL `Repository.issue`), and `writes_issue_graphql_test.go` reading each mutation back through REST.

## Out of scope

- REST writes (card 091). Comments, labels, assignees, reactions, sub-issues as fields or mutations (cards 094 to 097). `Repository.issues` and other lists (093). `timelineItems` (100). `viewerCan*` and the subscription fields (101).

## Done when

- [x] The ten mutations and the fields above are in `fields.txt` and resolve; `issues-graphql`'s recorded steps for them replay and match, or each remaining divergence is declared with its cause.
- [x] The agreement suite compares plain issues between the APIs and reads each mutation back.
- [x] No new unexplained divergence, and `mise run verify` passes.

## Outcome

Done 2026-12-09, offline from `captures/` (`issues-graphql`) and the specs.

- **GraphQL** (`resolver_issue.go`, `mutation_issue.go`, one card 092 block in `fields.txt`). The ten mutations with their payloads, the `Issue` core fields the card lists, `Repository.issue` and `issueOrPullRequest`, and `node`/`nodes` for `I_` IDs. `Repository.issue` of a pull request's number is NOT_FOUND "Could not resolve to an Issue with the number of N." (captured). `titleHTML` is the escaped title; a title with a backtick or a colon (Markdown or an emoji code GitHub would render) is NOT_IMPLEMENTED. What each mutation appends and what isn't implemented is in [domain-issues.md](../../docs/domain-issues.md#graphql-mutations). Believed and labelled in the code: `unmarkIssueAsDuplicate` (no capture shows one that worked: the issue stays closed as a duplicate, of nothing), an App's writes (all ten `auth.BotUnmodelled` in `mutationWrites`, `issuesWrite`, and `issuesOrPullsWrite` for the locks), the scopes (`repo` or `public_repo` in `fieldScopes`), admin for `deleteIssue` (write is captured as NOT_FOUND), and what a transfer keeps.
- **Apps.** `typePermissions` gives `Issue` `issues: read`; `fieldPermissions` gives `Repository.issue` `issues: read` and `issueOrPullRequest` `issues` or `pull_requests`.
- **Domain** (`prdomain/events_issue_move.go`). `issue_deleted {repo, number}` (admin, a plain issue only) and `issue_transferred {repo, number, to}` (write on both, the same owner, another repository). The issue takes the target's next number; labels are kept by name and the milestone by title. Neither frees a number. Milestones now keep their title in the domain state, for the transfer.
- **Projection.** `gone_issues` (`schema_issue_move.go`) records a number an issue left, so `nextNumber` is the highest of `issues` and `gone_issues`. Delete cascades the row's labels, assignees, comments and reactions. Transfer remaps labels by `name_key` and the milestone by title, and `counts` recounts both repositories. `issues.editor_id` is who last edited the body (GraphQL's `editor`). The bump rules: a transfer bumps the issue where it went, a delete nothing (both believed).
- **Overlap with card 091, for the merge.** 091's WIP commit 2994264 (domain and projection for the issue's reason and type) had landed when I looked again, so I applied its `prdomain`, `orgdomain` (`IsActiveMember`), `prproj` and `story` hunks verbatim. I also applied its REST hunks for `type` (`constants.go`'s `issue_reason_changed`/`issue_type_changed` and `service_issue.go`'s `issueType`) verbatim, so those files should merge cleanly as identical changes:
  - `IssueOpened.Type`, `issue_reason_changed`, `issue_type_changed`, `checkDuplicate`, `checkAssignable`, `d.issueType`, `issue.reason`/`duplicateOf`/`typeID`;
  - `issues.type_id`, `setIssueType`, `apply_issue_lifecycle.go`, the `issue_types_cleared` system (091's, which clears the type IDs no `issue_types` row has; its TODO about the ID-keyed event still stands), `Issue.TypeID` and `issueColumns`, the two bump rules, `story.Issue.Type` and `ChangeReason`.
  - 091 has since squashed to 822b272. Against it, `prdomain`, `orgdomain`, `apply_issue_lifecycle.go`, `story/issue.go` and REST's `service_issue.go` (now 091's `typeOfIssue`) are identical; every other difference in a shared file is one of mine below.
  - These are mine on top of 091's: `issueColumns`/`scanIssue` gain `i.editor_id` at the end; `story.Issue.WithType` (opening with a type); `prSafe` gains `issue_deleted` and `issue_transferred` in their own block. If 091 changes any of the shared hunks after 2994264, take 091's and re-add these.
  - My own earlier versions (`issue_type_set`, a close of a closed issue changing its reason, a `deleted_issue_types` system) were dropped in favour of 091's.
- **Lint-driven reshaping.** `milestoneUpdate`/`typeUpdate` return a slice (none for no change), `lookupPullNode`'s issue comment case is `issueCommentNode`, and `permIssues`/`permPulls` name the permission strings in `apps.go` and `mutation.go`; `typeNotImplemented` names `"NOT_IMPLEMENTED"` in `fidelity`.
- **New SQL reads and how they are scoped.** `prproj.Reader.RepoLabelByID` and `RepoMilestoneByID` (a mutation's `labelIds` and `milestoneId`) start from `visibleRepo`, which binds `orgproj.AccessKey`. The issue type is read with `orgproj.Reader.IssueTypeByID(owner ID, type ID)`, keyed off an issue that was read through the viewer-scoped `IssueByID`/`Issue`. The transfer bump's `gone_issues` lookup and `nextNumber` are apply-side. A private repository's issue is NOT_FOUND to a viewer who can't read it, by number, by node ID and to every mutation (`TestIssueReadsGraphQL`).
- **Fidelity.**
  - `WriteEffects` has a card 092 block.
  - Two replay changes, both general:
    1. **Claims are per capture.** Only the writes a recording sends claim their event types (`sent` in `writes.go`), so `issue_locked` from `lockLockable` doesn't take the lab's REST lock acts in other captures. Today only `issues-graphql` sends these mutations, so nothing else moves.
    2. **Writes leave out the fields the twin doesn't serve.** A GraphQL write is sent once, so its unimplemented fields are left out before sending (`prune_write.go`, using `graphql.Served()`: the schema and `fields.txt`). A stand-in first answer counts them as not implemented at the paths GitHub's response has. Without this, `Issue.viewerCanUpdate` and similar fields nulled every payload's `issue` and no created ID was ever bound.
  - `declarations_092_issues.go`, listed before card 050's, takes card 092's steps out of `causeM2`'s blanket (`NotSteps`). It declares:
    - the new `causeMilestoneBind`: step 7 creates the milestone over REST (501 until card 095), so step 11's `createIssue` is refused. Every later issue's number is one lower, the steps on #1 are unbound, and the reads of #1 get #2. The declaration is narrowed by `Where`, so not-implemented values stay counted as that;
    - step 40 (`unmarkIssueAsDuplicate`, whose canonical is #1) is in the cascade too;
    - `causeFlagged` for step 41 (charlie's shadowed issue);
    - `causeNodeMessage` for deleteIssue's NOT_FOUND messages (166, 167, 170).
  - Besides those, the mutation steps match: numbers, URLs, states, reasons, closedAt kept on a reason change, locks, types, the transfer and the deletes.
  - Milestone 2's block from `mise run fidelity`, after rebasing onto card 091:

```
  2 Issues: not met
      REST operations   65 in scope: 19 implemented, recorded 65 in 2022-11-28, 64 in 2026-03-10
      GraphQL           563 fields in scope, 141 implemented; 38 mutations, 13 implemented
      values            86824 compared: 34454 matched, 511 not implemented, 51683 fixable, 176 nothing to fix, 0 unexplained
      of which writes   22940 compared: 14527 matched (63.3%)
```

Total: 81.7% (4592 steps, 530793 values, 96989 diverged, 0 unexplained); `issues-graphql` 61.0% (157 steps, 0 unexplained), `issues-rest` 37.9% (627 steps, 0 unexplained). Every milestone has 0 unexplained.

- **Rebased onto card 091.** Both cards' carve-outs from `causeM2` stand (091's `issueWriteSteps` in `issues-rest`, 092's `issueGraphQLSteps()` in `issues-graphql`); no declaration was widened. 091's `TestWriteMovesToReplay` claimed every `WriteEffects` event for `pr-bumps`, so `updateIssue`'s `issue_labeled` and `issue_assigned` took the lab's REST label and assignee acts the twin doesn't make, and the replay failed; `replayWith` now narrows the claims with `sent`, as `run` does.

- **Agreement: selection changed, sampling and skips not.**
  - New entities in `issue_entities.go`, in shard `issues`: "issue" (`issues/get` against `Repository.issue`, over `cast.issues` and a missing number) and "issue labels".
  - The cast lists a transferred issue at its new number too.
  - `Repository.issueOrPullRequest` is a `gqlUnmatched` line.
  - `writes_issue_graphql_test.go` sends every mutation and reads it back through both entities, for five viewers.
  - Mutants: run by the orchestrator at the end.
- **Left undone or questionable.**
  - REST still answers 404 for a deleted or transferred issue's old number. GitHub's 410 or 301 wasn't recorded, so I left it as believed rather than adding a REST read: that is card 091's API.
  - `createLabelsIfMissing` with a missing label, and private-to-public transfers, are NOT_IMPLEMENTED.
  - The milestone cascade hides how well steps 11 to 54 match on #1 until card 095 lands; that card should remove `causeMilestoneBind`, and the declaration goes stale and fails if it doesn't.
