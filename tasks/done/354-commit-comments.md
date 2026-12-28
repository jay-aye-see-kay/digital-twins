# 354: Commit comments

Depends on: none

## Goal

A comment on a commit is a domain slice: made, edited and deleted over REST, read over REST and GraphQL, announced by the `commit_comment` webhook and in the events feed.

## Context

`commits/comments` was "later" in [the REST scope](../../internal/scope/rest.rules), and `CommitCommentEvent` a type the [feed](../../docs/events-feed.md) didn't build. No capture can be made: the sources are GitHub's pinned description and its docs, and what neither says is refused by name ([AGENTS.md](../../AGENTS.md#fidelity)). A commit status is the nearest slice to copy (card 139).

## In scope

- Events `commit_comment_posted`, `commit_comment_edited`, `commit_comment_deleted`; a projection table; the story builder.
- REST, both versions: `repos/list-commit-comments-for-repo`, `list-comments-for-commit`, `get-commit-comment`, `create-commit-comment`, `update-commit-comment`, `delete-commit-comment`.
- GraphQL: `Repository.commitComments`, `Commit.comments`, `CommitComment`'s core fields, `node(id:)`.
- The `commit_comment` webhook and the feed's `CommitCommentEvent`.
- Agreement entities, a writes test, a contract example, the scope rules.

## Out of scope

- A comment on a file or a line. An App writing one. Reactions to one (card 355). `PullRequestCommitCommentThread`.

## Done when

- [x] The six operations and the GraphQL reads serve a comment made over REST, the same to every viewer who reads the repository.
- [x] An App with Contents is sent `commit_comment created`, and the feed lists it.
- [x] `mise run verify` passes.

## Outcome

Done 2026-12-28, offline. Everything is believed, from GitHub's pinned description and the two docs pages read today; [the domain doc](../../docs/domain-git.md#commit-comments) has each rule with its source, and what is refused by name.

- **Domain** (`prdomain/events_commit_comment.go`): `commit_comment_posted{repo, sha, body}`, `commit_comment_edited` and `commit_comment_deleted`. Anyone who reads the repository comments, on a commit named by its full SHA; the author or an admin edits, the author or a writer deletes (an issue comment's rules). Their rows in the event type table: `posted` is `family`, the other two silent, as GitHub's `commit_comment` has only `created`.
- **Projection** (`apply_commit_comment.go`): `commit_comments`, read by repository, by commit and by ID as the viewer sees the repository. No bump: a commit comment is on no pull request.
- **REST**, both versions (`service_commit_comment.go`): the six operations, with `Link` pages and the create's `Location`. **Scope**: `commits/comments` is `in` milestone 3, and `CommitComment` a type of it.
- **GraphQL** (`resolver_commit_comment.go`): `Repository.commitComments`, `Commit.comments`, `node(id:)` and twenty fields of `CommitComment`. GitHub's schema has no mutation for one.
- **Webhook and feed**: the `commit_comment` family and payload (`created`, to who holds Contents at read), validated against GitHub's schema, and `CommitCommentEvent`. The reviewer App's story subscribes to every event it may, so `app-reviewer.jsonl` now has `commit_comment` in its list.
- **Refused by name**, each with its reason in the doc: a comment on a file or a line (`path`, `position`, `line`: so those three read null), a commit named by a ref or a short SHA or that isn't there, a blank body, another's comment edited without admin or deleted without write, a blocked user's, an App's write (its rows say `unmodelled`; GitHub's permissions for it are documented and in the rows), and the `commitcomment` media types.
- **Decisions.** (1) Whole-commit comments only: the twin could store a `path` and a `position`, and couldn't say what `line` GitHub derives or which pairs it refuses. (2) **The base world is unchanged.** I told of commit comments at its end first, and its clock and last sequence moved: the README's example, v0.0.9's release note and two server tests name those, and four other agents are appending to it today. So the comments are told by the tests, by a step of the agreement suite's changes, and by the writes test. **For the owner**: whether the base world should have commit comments. (3) The node ID is `CC_` with an issue comment's shape, from memory.
- **Agreement suite: what it selects changed.** Two new entities in the `comments` shard, "repository commit comments" (every repository) and "commit comments" (each repository's `main`), which compare thirteen columns; a new last-but-one step of `TestAgreementUnderChange`, "commits are commented on" (three comments in two private repositories), which every shard's change test now runs; `TestCommitCommentWritesReadBackAcrossAPIs`; three bump cases; `repos/get-commit-comment` in `gitRESTUnmatched` and six GraphQL-only fields in `coverage_fields_test.go`, each with its reason. The mutation gate hasn't seen them.
- **Tests**: the domain's rules (`TestCommitComments`), REST's reads and writes with every refusal and nothing appended, GraphQL's reads and node, the projection's story, `TestConsumerHearsOfCommitComments` in `internal/server` (REST write, webhook to an App, both APIs, the feed, a replay), registered as a contract.
- **Backlog**: [capture-commit-comments](../backlog/capture-commit-comments.md), what a capture has to settle. Not built: `User.commitComments`, `bodyHTML` and `bodyText`, minimizing, `viewerCan*`, `CommitCommentThread`, `PullRequestCommitCommentThread`. Reactions are card 355.
