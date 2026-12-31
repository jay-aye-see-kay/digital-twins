# 094: Issue comments: post, edit, delete, pin, minimize, and their history

Depends on: 091, 092

Needs test org: to record `minimizeComment` and `unminimizeComment`'s permitted case (card 050's part 1 used charlie's comment, which others can't see), a non-member's visible comment, and the writes as an App's installation.

Shared files: a new `internal/github/rest/service_issue_comment_write.go`, `rep_pr.go` (the comment body), `internal/eventlog/prdomain/events_comment.go`, `internal/projection/prproj/apply_comment.go` (and a new schema file for pins and edits), new `graphql/mutation_issue_comment.go` and `resolver_issue_comment.go`, `operations.txt`, `graphql/fields.txt`, `accepted_scopes.txt`, `accepted_permissions.txt`, `botWrites`, `mutationWrites`, `fieldScopes`, `WriteEffects`, a new `declarations_094_comments.go`. Card 093 runs beside this one and touches lists, not comments.

## Goal

Issue comments can be posted, edited, deleted, pinned, unpinned, minimized and unminimized on plain issues and pull requests over REST and GraphQL, with GitHub's lock rule, and every `IssueComment` field in milestone 2's list resolves, edit history included.

## Context

- Recorded: `issues-rest`'s "comments" (create, edit, delete, get, list with `since` and paging, the repository list with sorts, pin and unpin; on a locked issue as a collaborator and a non-collaborator), `issues-graphql`'s "comments: add, update, minimize, pin, delete". On pull requests: `issues/create-comment` in `ties`, `pr-bumps` and `edges` (5,661 values, the largest milestone 2 cause outside card 050's scenarios), `update-comment` and `delete-comment` in `pr-bumps` and `edges`, and `get-comment` with a media type in `media-types`.
- The comment causes exist (`issue_comment_posted`, `_edited`, `_deleted`; [issue comments](../../docs/domain-pull-requests.md#issue-comments)), as do the reads. A locked issue refuses a non-collaborator's comment with 403 "Unable to create comment because issue is locked." (captured).
- The write pattern: [event log](../../docs/writes.md#the-pieces-every-write-uses).

## In scope

- REST: `issues/create-comment`, `issues/update-comment`, `issues/delete-comment`, `issues/pin-comment`, `issues/unpin-comment`, on plain issues and pull requests, in both versions; the bodies, 201 `Location`, 403 and 404 as recorded; `body_html` and `body_text` under their media types (`media-types`' `get-comment`), or not implemented with the reason.
- GraphQL: `addComment` (its payload's `commentEdge` and `timelineEdge`: the edge's node is the comment; `timelineEdge` resolves once card 100 is in, until then not implemented), `updateIssueComment`, `deleteIssueComment`, `minimizeComment` and `unminimizeComment` (`classifier`; for issue comments, and review comments where `prdomain` allows, else not implemented), `pinIssueComment`, `unpinIssueComment`.
- New causes: `issue_comment_pinned`, `issue_comment_unpinned`, `comment_minimized`, `comment_unminimized`; edits kept as history (each `issue_comment_edited` and `issue_edited` already in the log is an edit) for `userContentEdits`.
- `IssueComment`'s remaining fields: `bodyHTML`, `bodyText`, `createdViaEmail`, `editor`, `fullDatabaseId`, `isPinned`, `pinnedAt`, `pinnedBy`, `issue`, `repository`, `userContentEdits`, `viewerCanDelete`, `viewerCanMinimize`, `viewerCanPin`, `viewerCanReact`, `viewerCanUnminimize`, `viewerCanUnpin`, `viewerCanUpdate`, `viewerCannotUpdateReasons`. `UserContentEdit` and its connection and edge; `Issue.userContentEdits`, `Issue.comments`, `Issue.pinnedIssueComment`, `PinnedIssueComment`; `User.issueComments`. The REST issue's `pinned_comment`.
- `bodyHTML`: the twin doesn't render Markdown. Serve what GitHub's recordings show for plain-text bodies (escaped and wrapped in `<p>`, as `descriptionHTML` does: `plainDescription`), and not implemented for a body with Markdown syntax, saying so in the doc.
- `updated_at` bumps of the issue and the comment as recorded (a comment bumps its issue; a pin, believed not).
- `botWrites`, `mutationWrites`, scopes and `WriteEffects` lines; the lab drops the comment acts the replay now sends (in `ties`, `pr-bumps`, `edges` too).

## Out of scope

- Review comments (milestone 4). The timeline's comment events (`CommentDeletedEvent`, `IssueCommentPinnedEvent`, `IssueCommentUnpinnedEvent`: card 100). Reactions (card 096).

## Done when

- [ ] The five REST operations, the seven mutations and the fields above are implemented; their recorded steps in `issues-rest`, `issues-graphql`, `ties`, `pr-bumps`, `edges` and `media-types` replay and match, or each remaining divergence is declared with its cause.
- [ ] Agreement reads each write back through the other API (`writes_issue_comment_test.go`).
- [ ] No new unexplained divergence, and `mise run verify` passes.

## Outcome

Done 2026-12-09, offline from `captures/`-derived recordings and the specs. Needs test org (left): `minimizeComment`'s permitted case (the recorded one was on charlie's shadowed comment), a non-member's visible comment, the writes as an App's installation, a read of `userContentEdits` (and `UserContentEdit.id` and `diff`, `PinnedIssueComment.id`), an issue read while a comment is pinned (`pinned_comment`'s body), edits and deletes as a non-author of a plain issue read a minute later (its `updated_at` bump), pinning a second comment, and a blank `addComment`.

- **Model.** Events `issue_comment_pinned`, `issue_comment_unpinned`, `comment_minimized` (classifier, including `low_quality`) and `comment_unminimized` (`prdomain/events_issue_comment.go`). Pin and unpin need write (admin refusal of charlie captured; write believed); minimize and unminimize the author or write. One pinned comment per issue: pinning another is refused and both APIs answer it not implemented. Projection: `issue_comments` gains `editor_id`, `pinned_at`, `pinned_by`, `minimized`; `content_edits` (`schema_issue_comment.go`) records each comment edit and each issue body edit; reads `PinnedComment`, `IssueContentEdits`, `CommentContentEdits`, `UserIssueComments`. Pins and minimizing bump nothing (believed). Details: [domain-issues.md](../../docs/domain-issues.md#issue-comments).
- **REST** (`service_issue_comment_write.go`): the five operations, `pin` always sent, `minimized`, `pinned_comment` on issues, the body media types `raw`/`text`/`html`/`full` (captured: media-types 54, 55) for the comment operations, and the new `internal/github/render`: only a single line of plain words renders (`<p dir="auto">…</p>`); anything with Markdown, a mention, a link or several lines is not implemented. Fixes from the captures: an issue's own comment list's `since` 422 wording, the list's 404 scope, and a PUT 200's creation headers.
- **GraphQL**: the seven mutations (`timelineEdge` waits for card 100), the remaining `IssueComment` fields (the `viewerCan*` rules are believed), `Issue.comments`, `Issue.userContentEdits`, `Issue.pinnedIssueComment`, `User.issueComments`. `UserContentEdit.id`/`diff` and `PinnedIssueComment.id`/`databaseId`/`fullDatabaseId` stay not implemented. A pull request's comment's `issue` is not implemented. `minimizedReason` is the schema's spelling (`off-topic`).
- **Fidelity.** `WriteEffects` has the twelve operations, so the lab no longer tells comment acts. Milestone 2, before and after (`go run ./cmd/fidelity report`):

  ```text
  before  REST operations   65 in scope: 22 implemented
          GraphQL           563 fields in scope, 152 implemented; 38 mutations, 13 implemented
          values            86759 compared: 41264 matched, 524 not implemented, 44795 fixable, 176 nothing to fix, 0 unexplained
  after   REST operations   65 in scope: 27 implemented
          GraphQL           563 fields in scope, 205 implemented; 38 mutations, 20 implemented
          values            86722 compared: 44221 matched, 507 not implemented, 41639 fixable, 355 nothing to fix, 0 unexplained
  ```

  Total 84.2%, 0 unexplained. Declarations (`declarations_094_comments.go`):
  - `causePinRollout`: GitHub sent `pin` on a create's answer always, but on reads, edits and lists only from 2026-12-03 (the older captures' reads have none; the twin sends the newest behaviour).
  - `causeParallelArrival`: ties and edges sent comments in parallel and GitHub numbered them in an arrival order only later lists show; the replay sends in step order. Backlog: `replay-parallel-arrival`. This hid the evidence for the old `causeTieOrder` (repository-wide same-second order), whose declaration went stale and was removed with its constant.
  - `causeHiddenAccounts` (nothing to fix): GitHub's comment lists and counts left out charlie's and, by the evidence, admin's comments for every other viewer. Declared on the list items, `Link` and the `comments` count of steps 98, 104, 111 to 131, 259 to 263 and the b-version's.
  - `causeCommentBump`: a plain issue's `updated_at` didn't move for bravo's edit and delete of comments, where the twin's does (backlog: `issue-write-unknowns`).
  - `causeBravoRefused` (card 091's) for bravo's refused second comment and the assignee state on the issue reads; `causeMilestoneBind` for issues-graphql's comment steps 48 to 71 and the reads of #1, until card 095 removes it.

- **Agreement.** New entity "issue comments" (REST `issues/list-comments` against `Issue.comments`, shard `issues`); the pull request comments entity gains full-id and pin columns; `User.issueComments` is in `gqlUnmatched`; `writes_issue_comment_test.go` sends every write and reads it back through both APIs; four bump cases (pin, unpin, minimize, show: nothing). Selection changed, so mutants were run (below).
- **For later cards.** Card 096's reactions can use the comments the replay now makes. Card 100's `CommentDeletedEvent` and pin events can read `content_edits`' and the pin columns' event sequence. No later card is made wrong.
- **Mutants** (`mise run mutants`, 34 of the exhaustive matrix): "The gate passes" (`check` kills every mutant `verify` kills); `scripts/mutants/scores.txt` is updated.
