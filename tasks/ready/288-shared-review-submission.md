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

- [ ] The tests were written first, and pass unchanged after.
- [ ] One command, or the Outcome says why not.
- [ ] [Commands](../../docs/event-log.md#commands) and the backlog note say what is so now.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips, or text that a mutant names.
