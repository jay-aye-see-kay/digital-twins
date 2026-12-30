# 400: Issues and comments

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Issues, labels, milestones, comments, reactions and issue links are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `events_issue…`, `_comment` (an issue's), `_meta` (but review requests and drafts, which are 403's), `issue_event`; labels and milestones, from `events_repo`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [x] The area's tests are green, over REST and GraphQL: 32 of 39. The other 7 stop at a write of 403's or 399's ([which](../done/395-red-tests.md#400-issues-and-comments)).
- [ ] None of its state is left in Go maps, but what the old workflow triggers still read (below), which go with 406.

## Outcome

**All 39 types of write are checked on the rows**: issues, their labels, milestones, assignees, lock, type, moves and subscriptions, comments, reactions to anything on them, links and pins. There was no follow-up and no deadline in the area. No expected answer changed.

### The shape

- **[`check_issue.go`](../../internal/projection/prproj/check_issue.go)**: `issueIn` is who writes and the issue or pull request that is there; `plainIssueIn` and `changedIssueIn` (its author, or triage) narrow it. **[`check_issue_comment.go`](../../internal/projection/prproj/check_issue_comment.go)** has comments, pins, minimizing and reactions. The checks of labels, milestones and links are beside their change.
- **[`check_standing.go`](../../internal/projection/prproj/check_standing.go)** is 403's, and has what issues and pull requests ask alike.
- **Pure rules** stay with the content: `LabelCreated.Fits`, `MilestoneChanged.Fits`, `IssueEdited.Valid`, `StateReason.Closes`.
- **Who can be assigned** is one condition in SQL (`assignable`), for the check and for `Reader.Unassignable`. A tree's depth and height, and a cycle of blockers, are recursive queries.

### What went

The old checks, and the maps of links, pins, reactions, pinned and minimized comments. What an issue was linked to no longer has to be pruned when a repository goes: the rows cascade.

**Handlers stay as they were.** They already turn the check's refusal into GitHub's answer. Where one looks first, such as a dependency that isn't there to remove, dropping that would change the answer where the blocker's repository is archived.

### How we know

One random stream of writes to main's binary and to this one, over five repositories, with blocks, issue types, collaborators, archiving, reviews and the clock between: 68 runs, 7,756 writes taken and 19,210 refused, compared by answer, number, clock and reads (issues, labels, milestones, comments and events over REST, and the issues with links, pins, comments and reactions over GraphQL). None differed. The fidelity replay has nothing unexplained left in `issues-graphql` and `issues-rest`.

In ms over REST, main and then now, three runs each: an issue 3.2 to 3.5 and 3.2 to 3.7, a comment 2.2 to 2.4 and 2.4 to 2.6, a reaction 0.9 to 1.0 and 1.0 to 1.2, a sub-issue 1.4 to 1.5 and 1.6 to 1.7.

### Least sure of

- **A repository's name in a refusal** is as GitHub has it, and was as the first write to it spelled it. Whether an API shows it wasn't checked, and the comparison only used the usual spelling.

### For the later cards

- **406**: once the old triggers are gone, nothing asks the old domain for `labels`, `milestones`, `assignees`, `issueCmts`, `reason` or `typeID` but `Issue` and `Pull`, which tests call, so `OnUnassigned` can go too, with the `apply` of this area. Its `issueNow` and `checkedIssue` here read the same row: one could do.
- **403**: comments and reviews share `Writes` in `apply_comment.go`, which is a conflict of adjacent lines when both are merged: take each side's own.
- **408**: `ReactionAdded`'s check doesn't ask an App's grant, for the sake of saved worlds. Those are gone then, so it can ask as a comment's does, and the APIs needn't.
