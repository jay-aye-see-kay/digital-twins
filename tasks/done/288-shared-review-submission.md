# 288: Submitting a review is one command

Depends on: 283, 284

## Goal

REST and GraphQL submit a review through one command, so the order in which it is refused, and the events it makes, are written once.

## Context

Item 1 of [the next shared write commands](../backlog/shared-write-commands-next.md). [Commands](../../docs/event-log.md#commands) says what goes in one and what stays each API's. `reviewwrite` has each refusal already; `pulls/create-review`, `pulls/submit-review`, `addPullRequestReview` and `submitPullRequestReview` each have their own order of them. Needs no account.

## In scope

- First, in its own commit and passing against the code as it is: the tests that climb every refusal, and every choice of events, with the APIs' answers side by side, as `TestPullUpdateAnswers` and `TestPullUpdateChoices` do. A person, an App, a pending review that is there already, comments with the review, and a refused one that must leave nothing behind.
- Then the command, with every expectation unchanged.
- A difference between the APIs is recorded and kept, with what evidence there is. If the APIs differ in ways a command would have to take from its caller, stop at the tests and say so, as 283 did for issues: that is a good outcome.

## Out of scope

- Any change to an answer. Updating a branch (item 2), and updating a plain issue.

## Done when

- [x] The tests were written first, and pass unchanged after.
- [x] One command, or the Outcome says why not.
- [x] [Commands](../../docs/event-log.md#commands) and the backlog note say what is so now.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips, or text that a mutant names.

## Outcome

**Submitting a review is one command**, `pullwrite.Review` ([review.go](../../internal/github/pullwrite/review.go)), called by `pulls/create-review`, `pulls/submit-review`, `addPullRequestReview` and `submitPullRequestReview`. It takes a new review or a pending one, with or without an event. It holds the order: the commit, the comments in turn, the event, what an App's verdict counts for, the pending review's state, commit and body (or a new one's body), the teams asked, then the domain. It also holds which event is made. Each API keeps who may write, finding the pull request and the review, and its words, in a `switch` on the result.

**The APIs already had one order**, so nothing about it comes from the caller. One thing does: a thread without a path and a null comment are inputs only GraphQL takes, refused when their turn among the comments comes. The command takes that refusal with the comment ([Commands](../../docs/event-log.md#commands)).

**Tests, in their own commit, passing on the old code and unedited since**: `TestReviewCreateAnswers`, `TestReviewSubmitAnswers`, `TestReviewCreateChoices` and `TestReviewSubmitChoices` (`internal/server/pr_review_answers_test.go`). Each ask goes each way to a twin of its own, and what is compared is the answer and every event appended, with its second; a refused one appends none and leaves the clock. `submitPullRequestReview` is asked by the review and by the pull request. That commit also splits two helpers out of `update_answers_test.go` and gives `climb` the App's token; no expectation there changed.

**Differences recorded and kept**, all in the adapters:

- Changes requested on one's own pull request, and either verdict submitted on it from a pending review: UNPROCESSABLE in GitHub's words over GraphQL, not implemented over REST. Believed, but for the approval at once, which REST captured (`pr-bumps` 319).
- An archived repository: REST's 403 comes before the review is looked up and before an App's locked conversation. GraphQL finds the review first, and refuses the App for the lock first.
- Someone the repository's owner blocked: not implemented over GraphQL, and **their review is taken over REST** (until [293](293-blocked-user-writes.md)).
- `event: DISMISS`: refused by REST's decoder before anything else, and over GraphQL after a new review's commit and comments.
- `comments` with `threads`, a `pullRequestId` that isn't the review's, and no pending review on the pull request named: GraphQL alone.
- A comment's side left out is `RIGHT` in GraphQL's event and absent from REST's: the schema's default, and the same place.

**Not in the tests**: a token narrowed below its installation's contents (refused at the same step as the App's verdict that is tested; `TestAppVerdictRefusals` has it), and a review of another pull request named in REST's path (`TestPullRequestSubmitReviewRefusals`).

**Next**: [updating a branch](../backlog/shared-write-commands-next.md) is what is left of the note.

`mise run verify` passes, and `mise run fidelity` has 0 unexplained, with its whole report the same as before the command and no recording or declaration touched. Nothing changed in what the agreement suite selects, samples or skips, and no text a mutant names was touched.
