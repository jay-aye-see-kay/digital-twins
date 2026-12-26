# 293: A blocked user's writes are never taken by guess

Depends on: 288

## Goal

Someone a repository's owner has blocked can't write to its conversations through one API and be refused by the other, and no such write succeeds without a source that says it does.

## Context

The note card [288](288-shared-review-submission.md) left (gone, as this answers it): their review is a 200 over REST and refused by name over GraphQL. [Blocks](../../docs/domain.md#blocks) are believed, from GitHub's docs. Needs no account.

## In scope

- First a table, as a test against the code as it is: every write to an issue or a pull request that a blocked user, with no role but what a public repository gives, could make (opening, commenting, reviewing, replying, reacting, editing and deleting their own, closing and reopening their own, a pull request from a fork), over REST and GraphQL, with each answer.
- Then, for each: where GitHub's documentation says a blocked user can't, or where nothing says, it is refused by name in both APIs, before anything is appended. A refusal that has a source already keeps its words. One that the documentation allows stays allowed, with the source.
- The rule is asked in one place that both APIs use. A seed or a harness event that tells such a write is as it is today, and the docs say so.
- An organisation's block and a user's own, alike. Amended while the card was being done: it said that someone blocked by anybody but the owner is not affected, which GitHub's page on personal accounts contradicts. So a personal block by the author of an issue or a pull request refuses comments on it and edits of it, one by a comment's author reactions to it, and one by a user being assigned to an issue or a pull request, in anybody's repository.
- [The domain doc](../../docs/domain.md#blocks) has the table's result; the note goes, and what a capture has to ask goes with the other captures.

## Out of scope

- What a block does to grants, stars, follows and invitations. Any request to GitHub's API.

## Done when

- [x] The table was written first; each answer that changed is listed in the Outcome with its reason.
- [x] REST and GraphQL agree on every row, or the difference has a source.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Someone blocked is refused by name, over both APIs, before anything is appended**, by one rule: `blocks.Refused` ([blocks.go](../../internal/github/blocks/blocks.go)), asked with the repository's owner and, beside it, the author of the thing written to and whoever it assigns. [The domain doc](../../docs/domain.md#a-blocked-users-writes-to-issues-and-pull-requests) has the table, GitHub's sentences and what is still unknown; [the capture's questions](../backlog/capture-blocked-writes.md) replace the note.

**The table came first**, in its own commit and passing on the code as it was: `TestBlockedWrites` (`internal/server/blocked_writes_test.go`), 70 writes by a reader and 31 by someone with write, over each API, with nobody blocking, the owner (an organisation, then a user), the author, and others. `TestBlockedWritesHidden` checks that a repository somebody can't see answers the same with a block as without, and `TestBlockedWritesAreAll` that every write to an issue or a pull request in the operations table has a row or needs a role.

**The documentation contradicted the card**, which said only an owner's block counts. Its scope is amended above.

**Answers that changed.** Blocked by the owner, now not implemented:

| Write | Was taken by | Why now |
| --- | --- | --- |
| Open a pull request | Both | The docs: "Send, close, or merge pull requests" |
| Close one's own pull request | REST | The same |
| Comment on an issue or a pull request | Both | The docs: "Comment on issues, pull requests, or commits" |
| Review (with an event or none), submit one, comment on a line, reply | REST | The same: our reading is that each is a comment |
| Edit one's own pull request (title, body, base), reopen it, edit one's own review and line's comment | REST | The docs are silent |
| Edit, close, reopen one's own issue, change why it is closed, take back a duplicate's mark | Both (the last GraphQL alone) | The docs are silent |
| Edit, hide and show one's own comment; react, and take a reaction back | Both (hiding GraphQL alone) | The docs are silent |
| Mark a file viewed and take it back; subscribe and unsubscribe | GraphQL (REST has no such write here) | The docs are silent |
| Any of these that would change nothing | As above, with a 200 | As the write that would |

Blocked by the author, now not implemented over both, and taken by both before: a comment, a review, a line's comment and a reply on their issue or pull request, an edit of its title, body or base by someone with write ("Comment on or edit issues or pull requests that you've created"), and a reaction to their comment, line's comment or review ("React to your comments on issues, pull requests, and commits").

Blocked by a user being assigned, now not implemented over both, and taken by both before ("Assign you to issues or pull requests"): `issues/add-assignees`, `issues/update` and `issues/create` with `assignees` or the deprecated `assignee`, `addAssigneesToAssignable`, `replaceActorsForAssignable` (by ID and by login), and `assigneeIds` of `updateIssue`, `updatePullRequest` and `createIssue`. An independent review found it: the first pass read past that line of the list. The whole of both pages' lists is now gone through [item by item](../../docs/domain.md#a-blocked-users-writes-to-issues-and-pull-requests), and what is outside issues and pull requests is in [the backlog](../backlog/block-effects-extras.md): a fork is still taken, assignments stay after a block, and so does the blocker's own grant on the blocked user's repository. The domain doc said a block removed assignments, which it never did: it is put right.

Taken now, and refused over GraphQL before: deleting one's own pending review and line's comment ("Blocked users can still delete their existing content"). REST took both already.

**REST and GraphQL agree on every row**: both take it, or both refuse it. Where a role is what is missing they differ in words, as before: GraphQL asks about the block first on a pull request (editing another's, a merge, an update of the branch), and REST about the role.

**Decisions**

- Silent means refused by name, and that includes taking a reaction back (whether a reaction is "existing content" isn't said), marking a file viewed and subscribing.
- An author's block refuses only what the page lists. A reaction to their issue itself, and closing, labelling or merging it with a role, stay taken, and are capture questions.
- A write to be refused for want of a role keeps that answer. A PATCH of one's own issue is refused whole, a label it asks for included.
- The refusal comes before a locked conversation's and an invalid input's, and after an archived repository's. Which GitHub gives first isn't known.
- Opening an issue keeps its rule in the domain and its words; its refusal of a missing title still comes first.
- `viewerCan*` agree with the writes (`TestBlockedViewerFields`): on an issue and its comments they said `true` for someone blocked, and are `NOT_IMPLEMENTED` where the block refuses the write. `viewerCanDelete` on a review and a line's comment is `true` again, and `viewerCanLabel` and `viewerCanAssign` on a pull request `false`. One differs from its write: `Repository.viewerCanCreateIssues` stays `false`, from the docs, where `createIssue` is `NOT_IMPLEMENTED`.

**Assertions changed**: three rungs of `pr_review_answers_test.go`, REST's half of a review by someone the owner blocked (two that were taken, and one refused for its commit), which card 288 recorded as they were.

`convertPullRequestToDraft` and `markPullRequestReadyForReview` asked about the block, the state and whether it was already so before an archived repository. They ask about the archive first now, as every other write does (`TestBlockedWritesArchived`), so a closed or already ready one in an archived repository answers for the archive. No source or capture says otherwise, and no assertion had to change.

`TestBlockedWritesAreAll` guards a pull request's branch update and an issue's type too, and shows that dropping the update's row is seen.

Nothing changed in what the agreement suite selects, samples or skips.
