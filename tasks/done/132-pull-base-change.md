# 132: Change a pull request's base over REST and GraphQL

Depends on: 128b

## Goal

REST's `pulls/update` with `base` and GraphQL's `updatePullRequest(baseRefName:)` change a pull request's base branch, append the `base_ref_changed` timeline item card 128 models, and recompute commits, files and mergeability.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `pull-base-change-writes` (folded in here):

> Let REST's pulls/update and GraphQL's updatePullRequest change the base branch, now that the timeline models `base_ref_changed`.

Card 128 models the `base_ref_changed` event of a `pr_edited` with a new base, but REST's `pulls/update` with another `base` and `updatePullRequest(baseRefName:)` still answer not implemented. Before lifting them, decide (from GitHub's docs, believed until captured, see `capture-graphql-pull-lifecycle`): the refusals (a base equal to the head, a base that doesn't exist, a closed pull request, a base in another repository), whether a base change dismisses approvals or marks threads outdated, and the permissions. Then serve both and test through both APIs and the agreement suite's `pull request timeline` entity.

## Done when

- [x] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

REST `pulls/update` with `base` and GraphQL `updatePullRequest(baseRefName:)` now change an open pull request's base. The cause is one `pr_edited` with the base, alongside the title and body. The projection derives the merge base, commits, changed files, outdated threads, the test merge and `base_ref_changed` / `BaseRefChangedEvent`. All of this is **believed**: none of it is captured ([base changes](../../docs/domain-pull-requests.md#base-changes)).

- Who may: the domain's author-or-write rule. A reader gets REST's unrecorded 501, or GraphQL's `FORBIDDEN`.
- Refused by name and not implemented, as no capture shows GitHub's answer:
  - a closed or merged pull request;
  - a base that isn't there, or that is the head branch;
  - `owner:branch`;
  - a base that another open pull request from the same head already has;
  - a base that already has every commit of the head.

  These rules live in `pullwrite.BaseChange` and `prdomain`'s `checkNewBase`.

- Approvals are not guessed at. A base change is refused (`ErrBaseChangeUnmodelled`) while there is an undismissed approval and the old or the new base has a rule that dismisses stale reviews. Without such a rule, reviews are untouched.
- Threads:
  - Each thread keeps the merge base it was written against (`review_threads.original_merge_base_sha`), so its `original_position` and `diff_hunk` stay those of its own diff.
  - A line thread whose line leaves the new diff goes outdated, with its line null.
  - Moving the base back makes the thread current again.
- Tests:
  - REST: `TestPullBaseChange` and `TestPullBaseChangeRefusals`.
  - GraphQL: `TestUpdatePullRequestBaseGraphQL`.
  - Agreement: `TestPullBaseChangeReadsBackAcrossAPIs`. It checks five entities for five viewers after each step.
  - Workflow and contract: `TestConsumerRetargetsStackedPullRequest`.
- Capture tasks were added to [capture-graphql-pull-lifecycle](../backlog/capture-graphql-pull-lifecycle.md).
- Fidelity is unchanged: 0 unexplained, offline total 95.7%, writes 98.1%. No recording sends a base change.
- Contracts: 31 of 31 pass.
- The agreement suite's selection, sampling and skipping are unchanged. It gains one test, and no entity or shard changed.
