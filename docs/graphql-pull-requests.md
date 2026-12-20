# GraphQL pull requests

> How the twin serves the pull request domain over GraphQL: which fields resolve, how visibility, connections and their two kinds of cursor behave, the derived fields and constants, what is not implemented, and which of it was observed on real GitHub (card 018).

The resolvers are in [`resolver_pr.go`](../internal/github/graphql/resolver_pr.go) and the conversions in [`convert_pr.go`](../internal/github/graphql/convert_pr.go). As for the [organisation domain](graphql-organisation.md), a resolver turns arguments into a call on a viewer-aware reader, here [`prproj.Reader`](../internal/projection/prproj/read.go), and the result into models that set exactly the fields in [`fields.txt`](../internal/github/graphql/fields.txt). REST (card 019) uses the same reader. [domain-pull-requests.md](domain-pull-requests.md) is the model.

```mermaid
flowchart LR
  q["repository.pullRequest(s)<br/>node / nodes"] --> g{gate: fields.txt}
  g -- no --> ni[NOT_IMPLEMENTED]
  g -- yes --> r[resolver_pr.go]
  r --> rd["prproj.Reader<br/>(visibility through orgproj)"]
  rd --> p[(projection)]
  r --> c[convert_pr.go]
```

## What resolves

- **Entry points**: `Repository.pullRequest(number:)`, `Repository.pullRequests(states, labels, baseRefName, headRefName, orderBy)`, `Repository.labels(orderBy)` (card 033), and `node`/`nodes` for pull requests, reviews, review comments, review threads and issue comments.
- **`PullRequest`**: IDs (`id`, `databaseId`, `fullDatabaseId`, `number`), `title`, `body`, `state`, `closed`, `merged`, `isDraft`, `locked`, `activeLockReason`, `author`, `authorAssociation`, the four timestamps, head and base refs and OIDs and repositories, `isCrossRepository`, `headRepositoryOwner`, `maintainerCanModify` ([forks](domain-pull-requests.md#pull-requests-from-forks): `headRepository` is null once the fork is deleted), `mergedBy`, `mergeCommit`, `mergeable`, `reviewDecision` (below), `milestone`, `additions`, `deletions`, `changedFiles`, `url`, `resourcePath`, `permalink`, `autoMergeRequest` (card 041: always null).
- **For gh** (card 041): `Commit.messageBody` and `Commit.authors` (a `GitActorConnection`), and an issue comment's `includesCreatedEdit`, `isMinimized`, `minimizedReason` and `viewerDidAuthor`, which gh's `pr view` reads (below; [Pointing gh at the twin](server.md#pointing-gh-at-the-twin)).
- **Connections**: `labels`, `files`, `commits` (`PullRequestCommit { commit }` with `Commit.parents`), `comments`, `reviews` (with `states` and `author`), `reviewThreads` and each thread's `comments`, a review's `comments`, `reactions` (with `content`) and `reactionGroups` (counts only), `assignees`, `reviewRequests`.
- Each child points back (`pullRequest`), and a review comment to its `pullRequestReview`, `replyTo`, `commit` and `originalCommit`.

`fields.txt` is the exact list; everything else is `NOT_IMPLEMENTED`.

## Draft and ready

`convertPullRequestToDraft` and `markPullRequestReadyForReview` accept a pull request node ID and append the corresponding draft event. The payload echoes `clientMutationId` and returns the projected pull request. `pr-bumps` steps 117 and 125 recorded the author toggling an open pull request, including `isDraft` and `updatedAt`; the replay covers these responses. The author-or-write permission rule, refusal wording, `repo` or `public_repo` token scopes, and App `pull_requests=write` permission are believed, not captured. App writes are not modelled.

A closed or merged pull request, a redundant toggle, an archived repository, a viewer blocked by the repository owner, or a node of another type is `NOT_IMPLEMENTED` before any event is appended. Invisible or missing IDs are `NOT_FOUND`. The [capture task](../tasks/backlog/pr-draft-transitions.md) tracks the unobserved cases.

## Reviews

Card 122's mutations (`mutation_pr_review.go`, with card 122b's additions to a pending review) append the events REST's review writes do, and the cases the twin refuses before appending are shared with REST (`internal/github/reviewwrite`), so both APIs refuse the same cases with the same words (REST a named 501, GraphQL `NOT_IMPLEMENTED`).

| Mutation | Event | Payload |
| --- | --- | --- |
| `addPullRequestReview` | `review_started` without `event`, else `review_submitted`, with `threads` as its comments | the review, and `reviewEdge` (its cursor in `reviews`) |
| `submitPullRequestReview` | `review_submitted` of the pending review named, or of the viewer's pending review on `pullRequestId` | the review |
| `deletePullRequestReview` | `review_deleted` (pending only) | the review as it was |
| `dismissPullRequestReview` | `review_dismissed` | the review |
| `updatePullRequestReview` | `review_edited` (its author, a submitted review) | the review |
| `addPullRequestReviewThread` | `review_comment_drafted` into the pending review named by `pullRequestReviewId`, or the viewer's pending review on `pullRequestId`; else `review_started` with the one thread | the thread |
| `addPullRequestReviewThreadReply` | `review_comment_drafted` into the pending review named by `pullRequestReviewId`, or the viewer's pending review; else `review_submitted`, a comment-only review of the one reply, published at once (as REST's reply) | the reply |
| `addPullRequestReviewComment` (deprecated) | as `addPullRequestReviewThreadReply`, for `inReplyTo` | the reply and `commentEdge` |

No capture sends a review mutation, so all of it is **believed**: the events from REST's captured review writes, the payloads from the schema. The author's own approval or request for changes is `UNPROCESSABLE` "Review Can not approve your own pull request" (the text REST's 422 carries, captured) or "Review Can not request changes on your own pull request"; gh reports both as GraphQL errors. A review node the viewer can't see, someone else's pending review included, is `NOT_FOUND`. Token scopes are `repo` or `public_repo`, and an App's installation token is `NOT_IMPLEMENTED` (a bot's review isn't modelled).

`NOT_IMPLEMENTED` before anything is appended: what `reviewwrite` refuses for REST (a commit other than the head, a request for changes without a body, a team asked to review, a range across sides, a reply to a reply, deleting a submitted review, dismissing a comment-only, pending or dismissed review or without write, editing someone else's or a pending review, a blank body or message); `event: DISMISS`; the deprecated position-based `comments` and a new `addPullRequestReviewComment` by position; a thread without a path; an archived repository; a viewer the owner blocked; another type's node; and every domain refusal no capture shows. A thread or reply joins a review that is already pending (card 122b, **believed**, from the schema's "The node ID of the review to modify" and GitHub's web UI): `review_comment_drafted` adds the one comment, pending and seen by its author alone until the review is submitted, when it is published with the rest. A reply made while the viewer has a pending review joins it even without `pullRequestReviewId`, as the web UI's replies do. Someone else's pending review is `NOT_FOUND`; `NOT_IMPLEMENTED`: a submitted review (`pullRequestReviewId` naming one), a pending review started on an earlier head, a `pullRequestId` or thread of another pull request than the review's, and a reply to a pending comment (the viewer's own included). Editing or deleting a pending comment is still `NOT_IMPLEMENTED`. The [capture task](../tasks/backlog/capture-graphql-review-mutations.md) lists what to record.

## Lifecycle and review requests

Card 123's mutations ([`mutation_pr_lifecycle.go`](../internal/github/graphql/mutation_pr_lifecycle.go)) append the events REST's `pulls/create`, `pulls/update` and reviewer writes do, so both APIs read the same rows back ([REST writes](rest-pull-requests.md#writes)). What both share lives in [`pullwrite`](../internal/github/pullwrite/pullwrite.go): the fork a head names, and what a rerequest refuses, for REST's `pulls/rerequest-reviewers` (card 127) to use.

| Mutation | Events | Payload |
| --- | --- | --- |
| `createPullRequest` | `pr_opened` | the pull request |
| `updatePullRequest` | `pr_edited` for a changed title or body; the issue facet's `issue_labeled`, `issue_unlabeled`, `issue_assigned`, `issue_unassigned`, `issue_milestoned` and `issue_demilestoned` for `labelIds`, `assigneeIds` (each replacing the set) and `milestoneId` (null removes it), as `updateIssue`'s; then `pr_closed` or `pr_reopened` for `state`. All or none; what is already so appends nothing | `actor` (the viewer) and the pull request |
| `closePullRequest`, `reopenPullRequest` | `pr_closed` of an open one, `pr_reopened` of a closed one; the other state appends nothing (as `closeIssue`) | the pull request |
| `requestReviews`, `requestReviewsByLogin` | `pr_review_requested` for each user (`userIds`, `userLogins`) and team (`teamIds`, `teamSlugs` as `org/slug`) not asked yet, users first. Without `union` (the default) the set is replaced: a `pr_review_request_removed` first for each user asked but not named | `actor` and the pull request |
| `rerequestReviews` | `pr_review_requested` for each user in `userIds`, who must have submitted a review and not be asked now (a review ends its author's request) | `actor` and the pull request |

`createPullRequest`'s `headRefName` is a branch of the repository or `owner:branch` (the repository's own owner names itself, another owner their fork in the network, as REST's `head`); `headRepositoryId` names the repository or the fork the branch is in and must agree with an `owner:` prefix. `maintainerCanModify` (true by default, as the schema says) is kept for a fork's head and ignored for one in the repository. The requested-reviewers edge of a review request payload is not served: which reviewer's edge it is when several are asked isn't known.

`updatePullRequest(baseRefName:)` changes an open pull request's base (card 132): one `pr_edited` with the title and body, from which the projection derives the commits, files, outdated threads, test merge and the `BaseRefChangedEvent` ([base changes](domain-pull-requests.md#base-changes)).

No capture sends one of these mutations, so all of it is **believed**, from the schema and REST's captured writes of the same causes. Who may not update, close, reopen or ask is `FORBIDDEN` "<login> does not have the correct permissions to execute `X`", as for the draft pair. `NOT_IMPLEMENTED`, before anything is appended: an archived repository, a viewer the owner blocked, another type's node; for `createPullRequest` a blank title, a head owner with no fork or several, a `headRepositoryId` that disagrees, opening without the right to and every domain refusal (no such branch, an open pull request already joining them); for `updatePullRequest` a change of `maintainerCanModify`, every refused base change (a closed or merged pull request, a base that isn't there, the head branch, `owner:branch`, a duplicate, one with every head commit, and one under an approval a stale-approval rule might dismiss: [base changes](domain-pull-requests.md#base-changes)), `projectIds`, a blank title and reopening a merged pull request; closing or reopening a merged one; bots (`botIds`, `botLogins`), naming no reviewer, a team of another organisation or one the viewer can't see, a login that is no user, the author, a user who can't see the repository, and replacing while a team is asked (a team the viewer can't see would have to be taken off); for `rerequestReviews` teams (a team's review isn't modelled), a user who hasn't reviewed and one already asked. The [capture task](../tasks/backlog/capture-graphql-pull-lifecycle.md) lists what to record.

## Merging

Card 124's mutations ([`mutation_pr_merge.go`](../internal/github/graphql/mutation_pr_merge.go)) append the events REST's merge writes do ([REST writes](rest-pull-requests.md#writes)), sharing REST's unrecorded refusals through [`pullwrite`](../internal/github/pullwrite/pullwrite.go) (`Merge`, `UpdateBranch`).

| Mutation | Events | Payload |
| --- | --- | --- |
| `mergePullRequest` | `pr_merged`, as `pulls/merge`: `mergeMethod` (`MERGE` by default), `expectedHeadOid` the head it must be, `commitHeadline` and `commitBody` the commit's title and body | `actor` and the pull request |
| `updatePullRequestBranch` | `branches_merged` of the base into the head, as `pulls/update-branch`: a merge commit by the caller, committed by GitHub | the pull request |
| `revertPullRequest` | `commit_reverted` (the merge commit reverted against its first parent onto the base's tip, on a new branch `revert-<number>-<head>`; [git domain](domain-git.md#branches)), then `pr_opened` from it into the base, titled `Revert "<title>"` with the body `Reverts <owner>/<repo>#<number>` unless `title` and `body` say otherwise, a draft if `draft` says so. Both or neither | the pull request and `revertPullRequest`, the new one |
| `enablePullRequestAutoMerge` | nothing: it only refuses (below) |  |

The revert commit is git's (`git revert --no-edit`, `-m 1` for a merge commit; `TestRevertMatchesGit` checks the bytes): `Revert "<subject>"`, a blank line, `This reverts commit <sha>.`, and for a merge commit `, reversing\nchanges made to <first parent>.`; authored by the caller and committed by GitHub, at the write's second. The projection remembers each merged pull request's method (`prproj.Pull.MergeMethod`), so a rebase of several commits, which one revert commit can't undo, is refused.

No capture sends one of these mutations, so all of it is **believed**, from the schema, GitHub's docs and REST's captured answers to the same causes. `UNPROCESSABLE` in GitHub's words: for `mergePullRequest` a head that isn't `expectedHeadOid` (`Head branch was modified. Review and try the merge again.`), a conflict (`Pull Request is not mergeable`) and the review rule unmet (REST's message, `prdomain.MergeRefusal`); for `updatePullRequestBranch` a head that isn't `expectedHeadOid` (`expected head sha didn't match current head ref.`); for `enablePullRequestAutoMerge` a repository that doesn't allow auto-merge (`Auto merge is not allowed for this repository`) and a pull request that could merge now, `mergeStateStatus` `CLEAN` (`Pull request Pull request is in clean status`). `NOT_IMPLEMENTED`, before anything is appended: an archived repository, a viewer the owner blocked and another type's node, as for the lifecycle mutations; a caller without write; `authorEmail`; merging a closed, draft or merged pull request; updating with `updateMethod: REBASE`, a closed pull request, a fork's head, a head already up to date, a conflict and a head under a review rule; reverting a pull request that isn't merged, a rebase of several commits, a revert branch already there, a revert that conflicts or changes nothing; enabling auto-merge with `includeStack`, on a closed pull request or a draft, and on one that is blocked, behind or conflicting, which would need the twin to merge it later ([auto-merge](../tasks/backlog/auto-merge.md)), so `autoMergeRequest` stays null. `disablePullRequestAutoMerge` (card 125) is `NOT_IMPLEMENTED` for a pull request the viewer can see: there is never an auto-merge to disable. The [capture task](../tasks/backlog/capture-graphql-merge-mutations.md) lists what to record.

## Threads, comments and viewed files

Card 125's mutations ([`mutation_pr_thread.go`](../internal/github/graphql/mutation_pr_thread.go)) finish milestone 4's 30: each is implemented or refuses every case by name. The refusals they share with card 126's REST writes of the same causes (`pulls/update-review-comment`, `pulls/delete-review-comment`, `pulls/update-review`, [REST writes](rest-pull-requests.md#writes)) are in [`reviewwrite`](../internal/github/reviewwrite/reviewwrite.go) (`Resolution`, `CommentEdit`, `CommentDeletion`, `Edit`).

| Mutation | Event | Payload |
| --- | --- | --- |
| `resolveReviewThread`, `unresolveReviewThread` | `review_thread_resolved`, `review_thread_unresolved`: the pull request's author or someone with write | the thread |
| `updatePullRequestReviewComment` | `review_comment_edited`: the comment's author | the comment |
| `deletePullRequestReviewComment` | `review_comment_deleted`: the comment's author or someone with write | the comment as it was, and its review as it is now (as it was when its last comment went) |
| `markFileAsViewed`, `unmarkFileAsViewed` | `pr_file_viewed`, `pr_file_unviewed`: anyone who can read the pull request, for a changed file's path | the pull request |
| `archivePullRequest`, `unarchivePullRequest`, `disablePullRequestAutoMerge` | nothing: they only refuse (below) |  |

A viewed file is the reader's own state: `PullRequestChangedFile.viewerViewedState` is `VIEWED` while the file's blob at the head is the one marked, `DISMISSED` once a push changes it, and `UNVIEWED` unmarked, for anyone else and for the anonymous viewer. The projection keeps the blob marked (`pull_file_views`); none of these events bumps `updatedAt`.

Resolving and unresolving were captured (alpha, the author: `pr-bumps` 287 and 295): the thread answers `isResolved`, and `updatedAt` doesn't move. Everything else is **believed**, from the schema, `FileViewedState`'s descriptions and the domain's rules. Who the domain refuses is `FORBIDDEN` "<login> does not have the correct permissions to execute `X`", as is archiving below triage (the role the schema documents); a node the viewer can't see is `NOT_FOUND`. `NOT_IMPLEMENTED`, before anything is appended: another type's node, a `resolutionReason` (Copilot's), a thread of a pending review and one already as asked; an edit of a pending comment, an admin's edit of someone else's comment and a blank body; deleting a pending comment, or a thread's first comment while it has replies; a path that isn't a changed file, marking a file already `VIEWED` and unmarking one that is `UNVIEWED`; archiving and unarchiving past the permission check, since no field reads it ([archived pull requests](../tasks/backlog/archived-pull-requests.md)); `disablePullRequestAutoMerge` with `includeStack` or at all. The [capture task](../tasks/backlog/capture-graphql-thread-mutations.md) lists what to record.

## Pull request and review metadata

Card 116 read all 20 fields once on real GitHub (`pr-metadata`, 2026-12-16, alpha reading `ghtwin-lab/sandbox-a` #10, which was closed with its branch deleted). Replayed, every value the lab tells matched. That one read, from one viewer, makes these **known for the states #10 shows**: a pull request's `publishedAt` equal to its `createdAt`, with `createdViaEmail`, `includesCreatedEdit` and `isInMergeQueue` false and `editor` null when it was never edited. It also covers reviews' and review comments' `fullDatabaseId` as the decimal string of `databaseId`, `authorCanPushToRepository` true for an author with write access, both on a `COMMENTED` and on a `DISMISSED` review, and a submitted line comment's `state` `SUBMITTED` and `subjectType` `LINE`. GitHub now hides `ghtwin-admin`'s two reviews, with their file-level and multi-line comments, because it flagged the account on 2026-12-13. So a file-level comment's `subjectType` `FILE` is still only believed, and the 2 reviews are a declared divergence (`causeHiddenAccounts`). `editor` and `minimizedReason` were only ever null. Everything else stays **believed**: an edit's `editor` and `includesCreatedEdit` (including an edit by someone else), pending visibility and a pending comment's state, minimization, email creation, merge queue membership, and a review author without push access. Those states can't be made without new accounts or writes, so they are not captured. One page of 20 with no next page shows nothing about pagination or permissions.

The rules, believed except where the paragraph above says known: a pull request's `publishedAt` is its creation time; `createdViaEmail` and `isInMergeQueue` are false because neither email creation nor merge queues are modelled. On pull requests, reviews and review comments, `editor` is the actor of the last body edit and `includesCreatedEdit` indicates such an edit exists. A pull request title-only edit does not count. Review and review-comment `fullDatabaseId` is the full decimal database ID. Review `authorCanPushToRepository` uses the author's current effective repository permission (write or higher), not the viewer's. Review-comment `state` follows its pending/submitted publication, and `subjectType` follows its thread, including file-level threads and replies.

Review and review-comment `createdViaEmail` and `isMinimized` are false, and `minimizedReason` null: the model has no email creation or minimization events for these objects. Issue-comment minimization is modelled separately. These constants must change if those causes are added; they do not represent support for such states. Pending reviews are visible only to their author.

## Visibility

A pull request, and everything on it, is visible exactly when its repository is: the reader checks the repository once through `orgproj` and answers `ErrNotFound` otherwise. GraphQL turns that into `NOT_FOUND` with GitHub's text ("Could not resolve to a PullRequest with the number of N."), the same for a hidden pull request and a missing one. A node ID must name the repository its thing is in; one that doesn't is `NOT_FOUND`.

## Connections

The organisation domain's argument checks, caps (100 per connection, nested ones too) and `pageInfo` rules apply. Every connection of this domain names itself in its argument errors (observed on `files`). Cursors come in two kinds, as observed on GitHub ([domain-pull-requests.md](domain-pull-requests.md#pagination-and-ordering)):

| Kind | Connections | Cursor | Under change |
| --- | --- | --- | --- |
| Keyed | `pullRequests`, `comments`, `reviews`, `reviewThreads`, thread and review `comments`, `reactions`, `reviewRequests` | `cursor:v2:` MessagePack: `[id]`, `[key, id]`, or for reviews `[submittedAt, createdAt, id]`; `pullRequests` by `COMMENTS` `[null, id]`, which pages to nothing (below) | Nothing read twice or skipped |
| Positional | `files`, `commits`, `labels`, `assignees`, `Commit.parents` | base64 of `"1"`, `"2"`, ... | A row added before the cursor shifts the next page |

Keyed cursors are made by `projection.Paginate` (now with an optional second key, `Spec.Key2`); positional ones by `projection.PaginatePositions` ([`positions.go`](../internal/projection/positions.go)), which copies GitHub's window rule for `before` with and without `after`. A cursor that can't be read fails only the parts that need a page (observed): `totalCount` still answers, and `edges` and `nodes` are null with the error at their own path. With `pageInfo` selected too, the whole connection fails instead, a known divergence (GitHub puts the error at `pageInfo`'s first field; see `connection.go`). A keyed cursor on a positional connection, or the reverse, is a bad cursor.

`pullRequests` filters: `states` (an empty list is every state), `labels` (any of the names, case-insensitive; an empty list matches nothing: observed on `cli/cli`, two labels counted their union and `labels: []` counted 0), `baseRefName`, `headRefName`. Orders: none (oldest first, by ID), `CREATED_AT`, `UPDATED_AT` and `COMMENTS`, each with the ID tie-break in the same direction. A pull request's `comments` are by ID, or with `orderBy: {field: UPDATED_AT}` by `updatedAt` (an edit moves a comment), cursors `[updatedAt, id]`.

### Orders, captured

`pr-orders` (2026-12-02) read each order both ways, two pages of three, on both sandboxes, and `#6`'s 100 comments by `UPDATED_AT`, all replayed:

- **`CREATED_AT` and `UPDATED_AT`** page as keysets, `[timestamp, id]`, as the twin did already.
- **`COMMENTS`** orders by `comments.totalCount`, the issue comments: `sandbox-a` #2 (8 in `totalCommentsCount`, none of them issue comments) sorts with the 0s, and ties (four at 0, three at 1) break by ID in the direction. Its cursors are `[null, id]`, without the count, and **a page after one is empty**: no edges, `hasNextPage` and `hasPreviousPage` false, null cursors, `totalCount` still the whole list's (all four second pages). So a consumer gets the first page and no more; the twin does the same (`countless.go`). Believed: `before` such a cursor is empty too, and a cursor of another order is `INVALID_CURSOR_ARGUMENTS`.
- **`comments(orderBy: UPDATED_AT)`** pages as a keyset, `[updatedAt, id]`, and same-second comments break by ID in the direction (ascending at 13:52:21, descending at 13:53:44); the comment edited later (13:54:04) sorts by its edit.

## Derived fields and constants

- **`mergeable`** is the twin's test merge's (card 031), and `UNKNOWN` for a merged pull request (observed) and for the `mergeable_delay` and `mergeable_push_delay` [consistency settings](consistency.md) after an open, a reopen, a new base, or a head or base move (card 023). With `push_visibility_delay` on, a push shows on `headRefOid`, the commits, files and counts only that long after it (card 032). **`potentialMergeCommit`** is the test merge while `mergeable` is `MERGEABLE`, else null; its `oid` is the twin's own ([Mergeability](domain-pull-requests.md#mergeability)).
- **`reviewDecision`** is the projection's `reviews` system's (card 014), by the rules in [domain-pull-requests.md](domain-pull-requests.md#review-decision): each writer's latest approval or change request is their vote, a change request wins, a rule's count decides between `APPROVED` and `REVIEW_REQUIRED`, and without a rule it is null until someone gives a verdict (captured). Stale approvals read `DISMISSED`, with the moment the push reached the pull request as their `updatedAt`.
- **`authorAssociation`** is computed at read time from membership, grants and merged commits (`read_assoc.go`).
- **Threads**: `isCollapsed` equals `isResolved` (observed); `line` and `startLine` are null when outdated, and a current one-line thread's `startLine` equals its `line` (observed).
- **Reviews**: `publishedAt` is `createdAt` even for a pending review (captured); `submittedAt` is null until submission. `updatedAt` starts at creation and moves on submission, dismissal or a body edit (captured, cards 013 and 027).
- **Edits** (card 027): `lastEditedAt` is the last edit's time or null: on a pull request only a body edit sets it (a title edit doesn't); on an issue comment, a review comment and a review, any edit. `publishedAt` is `createdAt` on issue comments and reviews; on review comments it is the review's submission time, null while pending. `Commit.pushedDate` is null, as GitHub answers on every commit captured (deprecated).
- **Latest reviews and merge state** (card 027): `latestReviews`, `latestOpinionatedReviews(writersOnly)` and `mergeStateStatus` follow the rules in [the domain](domain-pull-requests.md#review-decision) and [mergeability](domain-pull-requests.md#mergeability): `UNKNOWN` while `mergeable` is, `DIRTY` for a conflict, `BLOCKED` under a rule unless approved, else `CLEAN`. `totalCommentsCount` is the stored, partly recounted count.
- **`Commit.messageHeadline`** is the first line, cut to 69 characters and `…` when longer than 70 (observed: 70 stays whole).
- **`Commit.messageBody`** (card 041, believed: nothing captured reads it) is the rest of the message without the blank lines after the headline; when the headline was cut, it starts with `…` and the rest of the first line, then a blank line, as GitHub's web page shows a long title.
- **`Commit.authors`** (card 041, believed from GitHub's docs on commits with multiple authors) is the git author, then each `Co-authored-by: Name <email>` trailer of the message's last paragraph (the key in any case), once per email in any case, never the author again; each is dated as the author, and its `user` mapped from the email as the author's is. It pages by position, like `parents`. A squash merge doesn't yet add its commits' other authors as trailers ([backlog](../tasks/backlog/squash-co-authors.md)).
- **Issue comments**: `includesCreatedEdit` is whether the comment was edited (believed, from the schema's description: its edit history then holds the creation), `viewerDidAuthor` whether the viewer wrote it (an App's bot for its own). `isMinimized` and `minimizedReason` reflect the modelled classifier.
- **Constants**: `autoMergeRequest` is null because no event enables auto-merge; `TestNoMergeMethodCause` guards this limit. Thread `subjectType` follows its modelled line or file subject.
- A bot is `Bot` with its slug as `login` (no `[bot]`, observed). Where the schema says `User` (a reaction's `user`, `GitActor.user`), a bot's is null (believed).

## Search

`Query.search(type: ISSUE)` (card 098) answers over issues and pull requests (an `Issue` or a `PullRequest` node each) with the query syntax of REST's `GET /search/issues` ([issues: search](domain-issues.md#search)), plus `sort:` as the only way to sort. `issueCount` counts every match, `issueSearchType` is `LEXICAL`, `lexicalFallbackReason` is null and the counts of the other types 0 (believed). Cursors are positions in the first 1,000 results, base64 of `cursor:N` (believed); a bad one has the position cursors' untyped error. Recorded in `issues-graphql` 155 and 156, where GitHub counted six issues and listed none (declared: `causeSearchNodes`). The other types (`REPOSITORY`, `USER`, `DISCUSSION`, the `ISSUE_*` variants), an empty or unsupported query and `textMatches` are `NOT_IMPLEMENTED`.

## The timeline

`PullRequest.timelineItems` (card 128, `resolver_pull_timeline.go`) serves the issue timeline's events and comments with the pull request's reviews (the viewer's own pending one included), review threads, commits and own events (merged, review requested and removed, review dismissed, ready for review, convert to draft, base ref changed, head and base ref force-pushed, head ref deleted), with the issue timeline's arguments (`itemTypes`, `since`, `skip`, keyed cursors) and counts. Where each item sits, which types are provably never there (empty under `itemTypes`) and what answers `NOT_IMPLEMENTED` (an empty `itemTypes`, the connection's `updatedAt`): [the timeline](domain-pull-requests.md#the-timeline). `ReviewDismissedEvent.dismissalMessageHTML` and `pullRequestCommit` are served (card 128b). Ref fields (`MergedEvent.mergeRef`, the force pushes' `ref`, `HeadRefDeletedEvent.headRef`) read the ref as it is now, null if it is gone; event `url`s are the pull request's web URL with `#event-<id>` (believed).

## What the viewer can do

Card 129 (`resolver_pr_viewer.go`, believed throughout: no capture selects one of these fields). Each `viewerCan*` on `PullRequest`, `PullRequestReview`, `PullRequestReviewComment` and `PullRequestReviewThread` is what the matching write would do, from the same rules (`prdomain.Standing`, `reviewwrite`, the mutations' guards): true where it is accepted, false where it is refused or GitHub evidently can't (no login, an archived repository, already in that state), and `NOT_IMPLEMENTED` where the write's own outcome isn't modelled. `TestPullViewerCanAskThenTry` asks every persona (write, maintain, admin, base read, a non-member, the bot) each field and then tries the write, in the base world, an archived repository and locked conversations, and fails where they disagree.

| Field | True when | `NOT_IMPLEMENTED` for |
| --- | --- | --- |
| `PullRequest.viewerCanUpdate`, `viewerCannotUpdateReasons` | the author or write |  |
| `viewerCanClose` / `viewerCanReopen` | the author or write, open / closed and not merged, its head branch not deleted and present, no other open pull request on the same branches | reopening a head in a fork |
| `viewerCanLabel`, `viewerCanAssign` | triage |  |
| `viewerCanReact` (all four types) | signed in; a published review or comment | a locked conversation for a viewer without write (the twin's reaction write ignores the lock) |
| `viewerCanSubscribe` | signed in, not an App |  |
| `viewerCanEnableAutoMerge` | never (refused without write, unless open and ready, when the repository doesn't allow it, or while the pull request is `CLEAN`) | any other merge state (the mutation isn't), `includeStack` |
| `viewerCanDisableAutoMerge` | never (auto-merge is never enabled) | `includeStack` |
| `PullRequestReview.viewerCanUpdate` | its author, submitted | its author's pending review; someone else's for a viewer with write |
| `PullRequestReview.viewerCanDelete` | its author, pending |  |
| `PullRequestReviewComment.viewerCanUpdate` | its author, published | a pending comment; an admin on someone else's |
| `PullRequestReviewComment.viewerCanDelete` | its author or write, published | a pending comment; a thread's first comment with replies |
| `viewerCanMinimize` (reviews, review comments) | never | the author or write (`minimizeComment` hides only issue comments in the twin) |
| `viewerCanUnminimize` | never (nothing of theirs is minimized) |  |
| `PullRequestReviewThread.viewerCanResolve` / `viewerCanUnresolve` | the pull request's author or write, while unresolved / resolved | a thread of a pending review |
| `viewerCanReply` | signed in; write in a locked conversation | a thread of a pending review; the viewer's pending review started on an earlier head; a team asked to review and no pending review |
| `viewerCanUpdateBranch` (card 129b) | write, open, the head branch there and behind its base (`PlanBranchMerge`, as `updatePullRequestBranch`) | a head in a fork, a conflict, a base branch gone, a head branch under a review rule |
| `viewerCanMergeAsAdmin` | admin, open, not a draft, both branches there, no conflict | a base branch without a review rule (nothing to bypass) |
| `viewerCanEditFiles`, `viewerCanApplySuggestion` | write, open, the head branch there (`createCommitOnBranch` on it) | a head in a fork (`maintainerCanModify` pushes aren't modelled), a pull request that isn't open, a head branch under a review rule below admin |
| `viewerCanDeleteHeadRef` | write, closed or merged, the head branch there and not the default (`deleteRef`, which records `head_ref_deleted`) | a head in a fork, an open pull request, a branch another open pull request heads or any pull request has as its base |

An App's installation token is `NOT_IMPLEMENTED` on every `viewerCan*` and `viewerCannotUpdateReasons` (the bot's pull request writes aren't modelled), as is a viewer the repository's owner blocked. `viewerCannotUpdateReasons` is `[]`, `LOGIN_REQUIRED`, `ARCHIVED` or `INSUFFICIENT_ACCESS`, as an issue's.

The rest: `viewerDidAuthor` is a login match. `viewerSubscription` is the pull request's issue thread subscription, as an issue's (card 101): the author, commenters, assignees, the mentioned, and now reviewers and users asked to review are subscribed by those causes; `updateSubscription` takes a pull request. Without a subscription of their own, while a team is asked to review, it is `NOT_IMPLEMENTED` (which members GitHub subscribes isn't known). `isReadByViewer` is null (no notifications). `viewerLatestReview` is the viewer's latest submitted review, dismissed included, or null; `NOT_IMPLEMENTED` while they have a pending one. `viewerLatestReviewRequest` is the request of the viewer by name, else null; `NOT_IMPLEMENTED` while a team is asked. `viewerMergeHeadlineText` and `viewerMergeBodyText(mergeType:)` (card 129b, `resolver_pr_viewer_merge.go`) are the headline and body the merge would write, from `prdomain.MergeText`, the merge's own source: "Merge pull request #N from owner/branch" and the title for `MERGE`; the title and " (#N)" with a bullet per commit for `SQUASH`, or a lone commit's own message. `TestPullViewerMergeText` asks, merges, and compares with the merge commit. They are `NOT_IMPLEMENTED` without a `mergeType` (GitHub's default method), for `REBASE`, a method the repository doesn't allow, commit message settings other than the defaults (card 133), a squash of commits by other authors (no `Co-authored-by` trailers), a viewer without write, a pull request that isn't open, and a branch that is gone. What to capture: [backlog](../tasks/backlog/capture-pull-viewer-fields.md).

## The rest

Card 130 (`resolver_pr_remaining.go`), believed throughout: no recording selects these through a pull request ([capture task](../tasks/backlog/capture-pull-remaining-fields.md)).

- **Rendered text and history.** `PullRequest.titleHTML`, `bodyHTML` and `bodyText`, and `bodyHTML` and `bodyText` on reviews and review comments, are milestone 2's renderer (`internal/github/render`): `NOT_IMPLEMENTED` for a body it doesn't know, never a guess. `userContentEdits` on a pull request, a review and a review comment is the body's edit history, newest first, as an issue's: each `pr_edited`, `review_edited` and `review_comment_edited` that sets the body is a row of `content_edits`.
- **People.** `participants` are the issue's participants (author, commenters, assignees) and whoever submitted a review, in the order they first took part. `assignedActors` are the assignees and `suggestedActors` the repository's assignable users, as an issue's.
- **Branches.** `baseRef` and `headRef` are the branch as the repository's `Ref` (`refs/heads/`), null once the branch is deleted or the head repository is gone.
- **Web pages and constants.** `checksUrl` and `revertUrl` (and their resource paths) are the pull request's URL with `/checks` and `/revert`. `isMergeQueueEnabled` is false (no merge queue). `isCopilotCodeReview` is false and `copilotCodeReviewEffort` and `copilotCodeReviewSeverity` null (no Copilot reviewer). `draftedAt` is the comment's `createdAt` (the twin drafts and publishes in one cause). `resolutionReason` is null (`resolveReviewThread` refuses a reason). `ReviewRequest.asCodeOwner` is false (no CODEOWNERS is modelled); `ReviewRequest.pullRequest` and `PullRequestCommit.pullRequest` are the pull request they were read from. `repository` on reviews, review comments and threads is the pull request's.
- **Reverse connections.** `User.pullRequests`, `Label.pullRequests` and `Milestone.pullRequests` take `Repository.pullRequests`' arguments and orders over every repository the viewer can read (a user's) or the label's and milestone's repository. `Ref.associatedPullRequests` is the pull requests the branch heads in its own repository; a tag or other ref heads none (an empty list), and a fork's branch is `NOT_IMPLEMENTED` (it may head a pull request on its parent). `Commit.associatedPullRequests` is REST's `commits/{sha}/pulls` rule, shared as `prproj.Reader.AssociatedPulls` (the merged pull requests that brought a commit the default branch holds, else the open and merged ones it is in), by ID or `orderBy`'s time with ties by ID, positional cursors; a fork's commit is `NOT_IMPLEMENTED`, as on REST. The agreement suite compares the two (`commit pull requests`).

## The last fields

Card 130b (`resolver_pr_last.go`), believed throughout ([capture task](../tasks/backlog/capture-pull-remaining-fields.md)).

- **Closing references.** `PullRequest.closingIssuesReferences` and `Issue.closedByPullRequestsReferences` read prproj's `closing_refs`, which the `closing_refs` system rewrites from the body whenever `pr_opened` or `pr_edited` sets it (`apply_closing.go`). GitHub's documented keywords: `close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves`, `resolved`, in any case, an optional colon, then `#N` (the pull request's repository), `owner/repo#N` or the issue's URL; each issue needs its own keyword. Believed: text in code links nothing, a pull request's number links nothing, the reference resolves when the body is written, and commit messages aren't read. A link counts only while the pull request is against its repository's default branch, checked at read time. Only issues and pull requests in repositories the viewer can read are listed. `closingIssuesReferences` is by ID or `orderBy`; `closedByPullRequestsReferences` lists open pull requests unless `includeClosedPrs`, by ID, or with `orderByState` open, closed, then merged (the enum's order). There are no manual links (the sidebar's "Development" has no cause), so `excludeUserLinked` changes nothing and `userLinkedOnly: true` is `NOT_IMPLEMENTED`. `gh pr view --json closingIssuesReferences` works.
- **`PullRequestReview.onBehalfOf`** is the teams asked to review when the review was submitted that its author is in, directly or through a child team (the `on_behalf_of` system, `review_teams`), that the viewer may see, by ID. A review with no team asked is for none.
- **`requestedReviewersEdge`** on `RequestReviewsPayload`, `RequestReviewsByLoginPayload` and `RerequestReviewsPayload` is the one user the mutation named, with a user cursor (`[id]`); null when it named only teams (a `UserEdge` can't hold one); `NOT_IMPLEMENTED` when it named several users (which one GitHub returns isn't recorded).

Ruled out in `internal/scope/graphql.rules`, each with its reason: `AutoMergeRequest` (later: no cause enables auto-merge, so `autoMergeRequest` is always null), suggested reviewers (later: GitHub's algorithm is unpublished), `PullRequestThread` (out: no field returns it), the deprecated timeline's connection and edge (out), and `RequestedReviewerConnection` and `RequestedReviewerEdge` (later: reached only from Projects v2). Left `NOT_IMPLEMENTED`: `PullRequestTimelineItemsConnection.updatedAt` (what GitHub means by it isn't recorded, as for an issue's timeline) and `canBeRebased` (card 136's).

## Not implemented

Arguments the twin can't honour answer `NOT_IMPLEMENTED` naming them: `labels(orderBy: ISSUE_COUNT)`, `Repository.labels(query:)`, a thread's `comments(skip:)`. Also not served: the legacy `timeline`, reaction group users and reactors beyond `totalCount`, commit stats, signatures and checks, and node IDs of labels, milestones, review requests, reactions and commits.

## What is observed, what is believed

Observed 2026-11-29 on public repositories (`cli/cli`, `kubernetes/kubernetes`, `golang/go`) and recorded in [domain-pull-requests.md](domain-pull-requests.md): the cursor kinds and shapes, default orders, lazy cursor decoding, the `labels` and `states` filters, `messageHeadline`, `isCollapsed`, thread lines, reaction groups, `mergeable` of merged pull requests, `reviewDecision` without a rule, bot logins and the not-found text. Believed: the reaction order under `orderBy`, a bot's `User` fields, which commit emails map to accounts (only the noreply address), and everything the test org must still record (domain-pull-requests.md, open questions).
