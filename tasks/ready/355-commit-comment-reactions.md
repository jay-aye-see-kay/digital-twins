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

- [ ] A reaction made over either API reads back over both, in the rollup, the groups and the list, and is taken back by its user alone.
- [ ] `mise run verify` passes.
