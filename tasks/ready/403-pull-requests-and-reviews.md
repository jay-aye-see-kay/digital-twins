# 403: Pull requests and reviews

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Pull requests, reviews, threads and review requests are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `events_pr`, review requests and drafts from `events_meta`, `_pending`, `_comment` (a review's), `_viewed`, `update`, `retarget`, `conversations`, `dismissers`, `standing`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- `checkNewBase` (`check_merge.go`) is there for `pr_edited`. That file is mostly 405's.
- From [405](../done/405-rules-merges-queue.md#for-the-later-cards): `MayDismiss` is pure and waits for `review_dismissed`; closing, a draft and a new base of a queued pull request are `prdomain.WhileQueued`. From [401](../done/401-git-and-releases.md): `noQueueForAutoMerge` is the old `noAutoMergeInto` over SQL.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Merging, protection and rulesets (405).

## Done when

- [x] The area's tests are green, over REST and GraphQL.
- [x] None of its state is left in Go maps.

## Outcome

**All 20 types of write are checked on the rows**: opening, editing, closing and reopening a pull request, drafts, review requests, reviews, their comments and threads, and viewed files. All 65 red tests are green. The area has no follow-up and no deadline. No expected answer changed.

### The shape

- **[`check_pull.go`](../../internal/projection/prproj/check_pull.go)**: `pullAccess` is who writes and the pull request that is there, and `changedPull` narrows it to its author or write. Opening, reopening and a new base end in one function, `opens`: is another open from the same head, and which code owners does it ask.
- **[`check_review.go`](../../internal/projection/prproj/check_review.go)**: `reviewAccess`, `reviewing` (not when locked), `reviewIn` and `commentIn`, and `checkComments` for every way of making a comment.
- **[`check_standing.go`](../../internal/projection/prproj/check_standing.go)** is what issues and pull requests ask alike, with 400.
- **Pure rules** stay with the content: `PROpened.Valid`, `ReviewSubmitted.Verdict`, `InlineComment.Fits`, `OneReviewer`.
- **`ownersOf`** is the one answer to whom a pull request asks as code owners, for each check and for the system that asks them. That somebody withdrew such a request is read from the timeline's events. `teamRole` replaces three queries of what a team was given.

### What went

The old checks, and in the old domain all of reviews, comments, threads, review requests, code owners asked, drafts, locks and `PullInfo`. It keeps of a pull request only its commits, auto-merge and queue entry. The tests ask the rows (`rows_test.go`).

**Handlers stay as they were.** `reviewwrite` and `pullwrite` name cases whose answer from GitHub isn't known, before anything is written, in words that the check doesn't have.

### How we know

One random stream of writes to main's binary and to this one, with forks, CODEOWNERS, teams with review assignment, dismissers, stale approvals, pending reviews and an App: the last 68 runs, 3,217 taken and 7,584 refused, compared by answer, number, clock and reads. None differed. Earlier ones found a team's slug spelled as sent in one refusal, which is mended, and a fault that main has too: a new base for a closed pull request, which only an event could ask. That is mended here. The fidelity replay has nothing unexplained left in `pr-bumps`.

In ms over REST, with 60 pull requests open, main and then now, three runs each at a load of 30: opening 4.9 to 5.1 and 4.6 to 6.2, a review with a comment 1.8 to 1.9 and 2.1 to 2.6, a review request 2.7 to 3.2 and 2.8 to 3.6, reopening 7.7 to 9.0 and 7.1 to 9.3.

### Least sure of

- **A closed draft marked ready** is refused by name if owners would be asked. That now goes by the files it was closed with. Main worked them out from its base's tip, which differs only if the base took in part of the head since.
- **Two refusals of a head in a fork** no longer name the fork: a reopening after the fork was deleted, and 396's deletion of such a head. No API shows either.

### For the later cards

- **399**: `movers`, `trackHeads`, `autoMergeEnded` and the queue in the old domain wait for `strandsAutoMerge` and `KnowQueues` alone. `TestWhileQueued`, `TestKeptStoresAreAsLoaded` and `TestNarrowSystemsMissNothing` now stop at its writes.
- **402**: the old stores of git, and `prs` with them, are there for its checks of commits. After it nothing asks them.
