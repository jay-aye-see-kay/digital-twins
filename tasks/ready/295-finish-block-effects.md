# 295: A block does what GitHub's pages say

Depends on: 293

## Goal

What GitHub's two pages on blocking say a block does to forks, assignments and grants is what the twin does.

## Context

Card [293](../done/293-blocked-user-writes.md) read [both pages item by item](../../docs/domain.md#a-blocked-users-writes-to-issues-and-pull-requests) and left what isn't a write to an issue or a pull request in [block effects extras](../backlog/block-effects-extras.md). Needs no account; every rule is documented or believed, and labelled so.

## In scope

- **Forks**: someone blocked can't fork the blocker's repositories, over every route that makes a fork, as starring is refused today.
- **Assignments**: a block removes the blocked user from the issues and pull requests of the blocker's repositories, as removing a collaborator already does, with its timeline and webhooks decided the same way. Both an organisation's block and a user's own.
- **The blocker's own grants**: a personal block also takes the blocker off the blocked user's repositories, for the kinds of account the page says.
- `Repository.viewerCanCreateIssues` agrees with what `createIssue` answers someone blocked.
- The docs' item-by-item table, and the backlog notes: only what is still open stays.

## Out of scope

- Mentions, votes, notifications, follows and stars (done). A push to a fork whose pull request is open. Any request to GitHub's API.

## Done when

- [ ] Each rule has GitHub's sentence, quoted exactly from the right page, and a test over REST and GraphQL; what the page doesn't say (unblocking gives nothing back, wording, order) is labelled believed and in the capture's questions.
- [ ] A seed and a harness event that tell a block have the same effects, a saved log loads to the same bytes, and a block that removes nothing appends nothing more.
- [ ] Nobody but the blocker's own repositories' people are affected: tests for an owner's personal block beside the organisation's, and for a third person's repository.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
