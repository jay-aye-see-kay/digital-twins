# 355: Reactions to a commit comment

Depends on: 354

## Goal

A commit comment takes reactions as an issue comment does: over REST's three operations and GraphQL's `addReaction` and `removeReaction`, with its rollup, groups and lists.

## Context

`reactions/list-for-commit-comment`, `create-for-commit-comment` and `delete-for-commit-comment` were in no milestone, and card 354's rollup is all zeros. The [reactions rules](../../docs/domain-issues.md#assignees-and-reactions) are captured for issues; that a commit comment's are the same is believed. GitHub's docs give the permissions: Metadata to list, Contents at write to react (read 2026-12-28).

## In scope

- Events `commit_comment_reaction_added` and `commit_comment_reaction_removed`, their table, and the readers the other reactions use.
- The three REST operations; `CommitComment.reactions`, `reactionGroups`, `viewerCanReact`; a commit comment as `addReaction`'s and `removeReaction`'s subject, and as a reaction's `reactable`.
- Agreement: the rollup and the list.

## Out of scope

- An App reacting to a commit comment (its commit comments aren't modelled). A release's reactions (card 356).

## Done when

- [x] A reaction made over either API reads back over both, in the rollup, the groups and the list, and is taken back by its user alone.
- [x] `mise run verify` passes.

## Outcome

Done 2026-12-28, offline; believed, as [the domain doc](../../docs/domain-git.md#commit-comments) says: an issue comment's reactions are captured, and that a commit comment's answer the same is not.

- **Events of their own**, `commit_comment_reaction_added{repo, comment, content}` and `commit_comment_reaction_removed`: `reaction_added` names an issue by its number, and a commit comment is on none. They are silent in the event type table and bump nothing.
- **Projection**: `commit_comment_reactions`, which go with their comment. The readers of every reaction (`Reactions`, `ReactionGroups`, `ViewerReacted`, `ReactionByID`) find where a thing's reactions are kept through one `reactedTo`, so REST's rollup and list and GraphQL's connection, groups and reactors are the code that serves an issue's.
- **REST**: `reactions/list-for-commit-comment`, `create-for-commit-comment` (201, or 200 with the first, documented) and `delete-for-commit-comment`; the comment's rollup counts. In scope under milestone 3.
- **GraphQL**: a commit comment is a subject of `addReaction` and `removeReaction`, and a reaction's `reactable`; `CommitComment.reactions`, `reactionGroups` and `viewerCanReact`. A reaction's node ID says what it is on by a number: 5 for a commit comment is the twin's own.
- **An App**: GitHub's docs ask Contents at write to react and Metadata to list. Its reaction is refused, by its permission or by name ("on a commit comment by an App's installation token"), as its commit comment is.
- **Agreement suite: what it selects changed again.** The commit comment columns now compare the rollup with GraphQL's counts and groups; two entities more in the `comments` shard, "commit comments by ID" and "commit comment reactions". Neither names an operation as its own, as the base world has no commit comment and they ask for none there: `repos/get-commit-comment` and `reactions/list-for-commit-comment` are in `gitRESTUnmatched` with that reason, and are compared after the change step, which now also reacts (a step may make events `late`, from what its first events made: `step.late`), and after the writes test, which reacts over both APIs. Two bump cases more. The mutation gate hasn't seen any of it.
- **Tests**: the domain's rules, REST's `TestCommitCommentReactions` (the 201 and 200, the rollup, the filter and `Link`, nine refusals with nothing appended, the reactions going with a deleted comment), GraphQL's (the payload, the groups and reactors, the reaction's own node, FORBIDDEN for one the viewer hasn't, an App, an archived repository).
- **Backlog**: the questions are added to [capture-commit-comments](../backlog/capture-commit-comments.md).
