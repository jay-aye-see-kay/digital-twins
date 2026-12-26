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

- [x] Each rule has GitHub's sentence, quoted exactly from the right page, and a test over REST and GraphQL; what the page doesn't say (unblocking gives nothing back, wording, order) is labelled believed and in the capture's questions.
- [x] A seed and a harness event that tell a block have the same effects, a saved log loads to the same bytes, and a block that removes nothing appends nothing more.
- [x] Nobody but the blocker's own repositories' people are affected: tests for an owner's personal block beside the organisation's, and for a third person's repository.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A block does what the two pages say of forks, assignments and grants**, over both APIs, however it is told. Both pages were read again for it, and [the domain doc](../../docs/domain.md#blocks) quotes them ([6] in its list) and marks what they don't say as believed.

- **Forks.** Someone the source's owner has blocked is refused, by the domain, so to a seed and a harness's event too, with a star's answer: 403 "Forbidden". `repos/create-fork` is the one operation that makes a fork (`TestForkRoutes` fails on a second), and GraphQL has none.
- **Assignments.** A block, an organisation's or a user's, takes the user off every issue and pull request, open or closed, in the blocker's own repositories. As for a removed collaborator: no `updated_at`, no timeline event, and `unassigned` withheld for each (W205). `orgdomain.OnCollaboratorRemoved` is now `OnUnassigned`, which both call.
- **The blocker's own grants.** A user's block takes their grants on the blocked user's own repositories, and `member` `removed` is withheld for each (W142).
- **`Repository.viewerCanCreateIssues`** is `NOT_IMPLEMENTED` for someone the owner blocked, as `createIssue` is. It was `false`.

`TestBlockEffects` (`internal/server/block_effects_test.go`) blocks one person as an organisation, a user, an owner of the organisation for himself, and another user, over three owners' repositories and her own. It reads each over REST and GraphQL, and checks that the block over REST, a harness's event and a seed save the same bytes and show the same; that nobody else's repositories change; and that an unblock gives nothing back. `TestBlockTakesNothing` has a block that is its one event and is told to nobody.

**Decisions**

- The blocker's star, watch and assignments in the blocked user's repository stay: the page names the grant alone, where it names all of them for the blocked user. A capture question.
- The block's refusal of a fork comes before a name already taken and the destination's own refusals, and after the 404 of a repository or an organisation they can't see, the token's scope and an invalid name.
- To ask that in one place, `repos/create-fork` no longer looks for the name before the domain does. So a fork into an organisation that has the name, by someone who may not create there, is the 403 and not the 501. No assertion saw it.
- A log in which someone blocked forks the blocker's repository, or is unassigned after the block, no longer loads: it tells what can't happen now.

**Assertions changed**: `TestUserBlockRules` said that a user's block leaves the blocker's own grant, which the page contradicts; `TestViewerRepositoryDefaults` said `viewerCanCreateIssues` is `false` for someone blocked. `TestUnbuiltCausesNameTheirRepository` leaves a block out, as it is about many repositories, and `TestBlockedViewerFields` gained the new field's row.

**Still open.** [Block effects extras](../backlog/block-effects-extras.md) has mentions, votes and one thing new to it: a block that takes a grant on a private repository leaves the fork that person has of it, where removing a collaborator who has one is 501. [The capture's questions](../backlog/capture-blocked-writes.md) have what the block itself does.

Nothing changed in what the agreement suite selects, samples or skips.
