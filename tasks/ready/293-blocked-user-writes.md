# 293: A blocked user's writes are never taken by guess

Depends on: 288

## Goal

Someone a repository's owner has blocked can't write to its conversations through one API and be refused by the other, and no such write succeeds without a source that says it does.

## Context

[The note](../backlog/blocked-reviewers.md): their review is a 200 over REST and refused by name over GraphQL. [Blocks](../../docs/domain.md#blocks) are believed, from GitHub's docs. Needs no account.

## In scope

- First a table, as a test against the code as it is: every write to an issue or a pull request that a blocked user, with no role but what a public repository gives, could make (opening, commenting, reviewing, replying, reacting, editing and deleting their own, closing and reopening their own, a pull request from a fork), over REST and GraphQL, with each answer.
- Then, for each: where GitHub's documentation says a blocked user can't, or where nothing says, it is refused by name in both APIs, before anything is appended. A refusal that has a source already keeps its words. One that the documentation allows stays allowed, with the source.
- The rule is asked in one place that both APIs use. A seed or a harness event that tells such a write is as it is today, and the docs say so.
- An organisation's block and a user's own, alike. Someone blocked by anybody but the owner is not affected.
- [The domain doc](../../docs/domain.md#blocks) has the table's result; the note goes, and what a capture has to ask goes with the other captures.

## Out of scope

- What a block does to grants, stars, follows and invitations. Any request to GitHub's API.

## Done when

- [ ] The table was written first; each answer that changed is listed in the Outcome with its reason.
- [ ] REST and GraphQL agree on every row, or the difference has a source.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
