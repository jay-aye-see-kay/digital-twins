# GitHub pull request domain

> What the twin models of GitHub's pull requests: pull requests, changed files, issue comments, reviews, review threads and comments, reactions and commits, with their causes, derived state (`updatedAt`, `reviewDecision`, `isOutdated`, `mergeable`, `authorAssociation`), the GraphQL and REST shapes side by side, visibility, and the open questions for fidelity testing. The second domain; it builds on the [organisation domain](domain.md#organisation-domain).

A pull request is also an issue: plain issues share its number counter, its labels, milestone, assignees, lock, comments and reactions, and REST's issue reads. That model is in [the issues domain](domain-issues.md).

## How to read this

The terms are those of [domain.md](domain.md#how-to-read-this): **known** (a recording settled it), **observed** (seen by hand against real GitHub on the date given, not yet a recording) and **believed** (from the spec and docs, or inferred). Known by [replay](fidelity.md): same-second ties break by ID in the sort's direction, on both APIs, across cursors and `Link` pages (`ties`); the order of `updatedAt` bumps cause by cause, apart from the declared asynchronous ones (`pr-bumps`); `reviewDecision` through the sixteen causes of `review-decision`; deleting the last comment of a body-less `COMMENTED` review deletes the review (`pr-bumps`); and the page edges and pagination under change of `edges`. Everything else here is observed or believed.

**What was observed, and where.** Read-only on 2026-11-29 as `ghtwin-alpha` (a persona with no tie to the repositories, so it saw what any signed-in stranger sees), on public repositories: `cli/cli` in depth (PR 15100: 11 reviews, 6 threads, 14 review comments, 7 commits, 10 files; PR 9595 for issue comments and a PR reaction), and bulk reads of 25 to 150 recent PRs each from `cli/cli`, `kubernetes/kubernetes`, `rust-lang/rust`, `nodejs/node`, `home-assistant/core`, `python/cpython`, `golang/go`, `github/gitignore`, `facebook/react` and `microsoft/vscode` for the bump, review-decision and thread rules. Those repositories have branch rules, bots and fork PRs the test org will not, so a rule seen there is observed for them and believed for us.

## Overview

```mermaid
erDiagram
    REPOSITORY ||--o{ PULL_REQUEST : "has (number shared with issues)"
    REPOSITORY ||--o{ LABEL : defines
    REPOSITORY ||--o{ MILESTONE : defines
    PULL_REQUEST }o--o{ LABEL : "labelled with"
    PULL_REQUEST }o--o| MILESTONE : "in"
    ACTOR ||--o{ PULL_REQUEST : "authors, merges, closes"
    PULL_REQUEST }o--o{ ACTOR : "assigned, review requested"
    PULL_REQUEST ||--o{ PR_COMMIT : "lists, in order"
    PR_COMMIT }o--|| COMMIT : wraps
    PULL_REQUEST ||--o{ CHANGED_FILE : "diff of head against merge base"
    PULL_REQUEST ||--o{ ISSUE_COMMENT : "conversation"
    PULL_REQUEST ||--o{ REVIEW : receives
    PULL_REQUEST ||--o{ REVIEW_THREAD : "inline discussion"
    REVIEW_THREAD ||--|{ REVIEW_COMMENT : "root, then replies"
    REVIEW ||--o{ REVIEW_COMMENT : "submits"
    ACTOR ||--o{ REVIEW : writes
    ACTOR ||--o{ ISSUE_COMMENT : writes
    ACTOR ||--o{ REVIEW_COMMENT : writes
    ACTOR ||--o{ REACTION : adds
    REACTION }o--|| PULL_REQUEST : "on one of"
    REACTION }o--|| ISSUE_COMMENT : "on one of"
    REACTION }o--|| REVIEW : "on one of"
    REACTION }o--|| REVIEW_COMMENT : "on one of"
```

A pull request belongs to one repository (its base) and is also an issue in that repository: they share one number space and one conversation. Threads belong to the PR, not to a review: a review submits comments, and each comment either starts a thread or replies in one. Reactions can sit on four things. Changed files are derived from git, never an event.

**Who acts in the test org** ([persona substitutions](test-org.md#persona-substitutions)): `alpha` authors, `bravo` and `admin` review (so a PR can have at most two reviewers besides its author), and the planned `ghtwin-app-writer` is the bot. `charlie` is flagged and is the only non-member, so a comment from a stranger is a `charlie` recording marked as such; there is no outsider. PR scenarios run in the public repos, because the Free plan has no branch rules, required reviews or drafts on private ones ([test org](test-org.md#repos)). `private-collab` (members have only base read) still carries the visibility cases.

## Identifiers

| Thing | Database ID (GraphQL `databaseId`, REST `id`) | Node ID (GraphQL `id`, REST `node_id`) |
| --- | --- | --- |
| Pull request | `fullDatabaseId` is the same number as a string | `PR_` and MessagePack `[0, repositoryID, pullRequestID]` |
| Review |  | `PRR_` `[0, repositoryID, reviewID]` |
| Review comment | REST `id` is GraphQL `databaseId` | `PRRC_` `[0, repositoryID, commentID]` |
| Review thread | Its own ID (a 32-bit number in the sample), **never in REST** | `PRRT_` `[0, repositoryID, threadID]` |
| Issue comment |  | `IC_` `[0, repositoryID, commentID]` |
| Reaction |  | `REA_` `[kind, repositoryID, subjectID, reactionID]`; kind 1 on a pull request, 2 on an issue comment, 4 on a review comment. The review's kind is unseen |
| PR commit (the list entry) | none | `PURC_` `[0, repositoryID, pullRequestID, "<sha>"]` |
| Commit | the SHA | `C_` `[0, repositoryID, "<sha>"]` |
| Label, milestone | `id` | `LA_` and `MI_` `[0, repositoryID, ID]` |

All of this is observed 2026-11-29 (decoded from `cli/cli`, `sandbox-a` and `kubernetes/kubernetes`). Three things differ from the [organisation domain](domain.md#identifiers):

- **Node IDs carry the repository's ID**, so a node ID is no longer a function of kind and database ID alone. The twin derives it from kind, the repository's ID and the entity's ID (and the SHA or subject where the shape has one).
- **A pull request has two database IDs.** REST `GET /issues/{n}` for a PR returns an issue `id` that is not the pull `id` (6478572522 against 5385641167), and its `node_id` is the PR's. The twin's issue facet has its own ID too ([issues](domain-issues.md#identifiers)); the PR facet's is what every PR route and field shows.
- **IDs for different kinds are separate sequences on GitHub** (a thread's ID is 3,107,929,511, its first comment's 4,622,141,622). In the twin they all come from the event sequence ([event log](event-log.md#identifiers)), so ordering by ID within a kind is creation order, as on GitHub.

Old accounts get legacy user node IDs (`MDQ6VXNlcjQ3Mzk0MjAw`) in both APIs, and the new form from REST with `X-Github-Next-Global-ID: 1` (observed). The test org's accounts all have new-form IDs; the twin gives an account created before 2021 the legacy form, and honours the header in REST (`orgproj.LegacyNodesBefore`), for the lab's telling of GitHub's first users and organisations.

## Pull request

A proposal to merge a head branch into a base branch of one repository, with its conversation.

**Relationships.** Belongs to its base repository, with a `number` from the repository's counter shared with issues (REST `GET /pulls/{n}` for an issue's number is a 404 with "Not Found", GraphQL `pullRequest(number:)` is `NOT_FOUND` "Could not resolve to a PullRequest with the number of 15184."; observed). Has an author, a head (a branch in the base repository or in a fork, at a commit) and a base (a branch at a commit), labels, at most one milestone, assignees, requested reviewers, commits, changed files, issue comments, reviews, review threads and reactions.

**Causes.** "Actor needs" is who may do it (believed unless marked).

| Event | Actor needs | Effect |
| --- | --- | --- |
| `pr_opened` (base branch, head branch and commit, title, body, draft; `head_repo` and `maintainer_can_modify` for a [fork's head](#pull-requests-from-forks)) | Read on the base repo. Same-repo head needs write; a fork head needs read on the fork | Creates the PR with the next number, state `open`, `createdAt` the event's time |
| `pr_edited` (title, body, base branch) | The author, or write | Changes the fields. A base change can change the diff and the merge base: see [base changes](#base-changes) |
| `pr_closed`, `pr_reopened` | The author, or write | `closed`, `closedAt`. Reopening clears `closedAt` (believed) |
| `pr_merged` (method: merge, squash, rebase; the merge commit's SHA) | Write, and the rules in [mergeability](#mergeability) | `merged`, `mergedAt` equal to `closedAt` (observed: `MergedEvent` and `ClosedEvent` in the same second), `mergedBy`, `mergeCommit`. The twin makes the merge in git. A base that is another open PR's head moves that PR's head, as a push would for its test merge and stale approvals (believed) |
| `pr_ready_for_review`, `pr_converted_to_draft` | The author, or write | `isDraft` |
| `issue_labeled`, `issue_unlabeled` (label) | Triage | The labels. Issue-level: the number may be a plain issue's ([issues](domain-issues.md)) |
| `issue_milestoned`, `issue_demilestoned` (milestone) | Triage | The milestone |
| `issue_assigned`, `issue_unassigned` (user) | Triage; the assignee must be assignable (read on public repos, collaborator on private) | The assignees |
| `pr_review_requested`, `pr_review_request_removed` (user or team) | Write | The requested reviewers: users, and teams of the organisation with access to the repository that the actor can see |
| `issue_locked`, `issue_unlocked` (reason) | Write | `locked`, `activeLockReason`. A locked PR takes comments only from write |
| `commits_pushed` (repository, branch, the commits, force or not) | Write on the branch's repository, or write on the base of an open PR from that fork branch that allows maintainers to modify it (believed, from GitHub's docs) | Sets the repo's `pushed_at`; for every open PR with that head, in that repository or from that fork: new commits, `headRefOid`, changed files, outdated threads, stale approvals |
| `head_ref_deleted` | Write | Not core. It is a timeline event that bumps `updatedAt` (observed). It freezes every open pull request from the branch and marks every one, in any state, as having lost its head: in its repository and, when that is a fork, upstream (believed). Refused for a fork's head (not modelled: the branch is in the fork). Under `delete_branch_on_merge` the merge's handlers append it by the merger after `pr_merged` (believed; [REST](rest-pull-requests.md#writes)). A merged pull request's head deleted retargets the open pull requests based on it onto its base ([retargets](#retargets), believed); any other pull request's head is refused while an open one is based on it |

Repository-level causes the PR domain needs: `label_created` (name, colour, description), `milestone_created` and `milestone_changed` (title, due date, state), and the three `branch_protection_rule_*` events ([branch protection](domain-branch-protection.md#causes)), whose review part [`reviewDecision`](#review-decision) reads. A new repository gets ten default labels, `default: true` (captured 2026-12-02, `new-repos`): `accessibility`, `bug`, `documentation`, `duplicate`, `enhancement`, `good first issue`, `help wanted`, `invalid`, `question`, `wontfix`, with GitHub's colours and descriptions (`prdomain.DefaultLabels`). The twin makes them as a system on `repo_created` (`default_labels`), not on a fork (believed), each a label with `default` true and its ID from the creation's sequence in that order (GitHub's IDs rise in alphabetical order). They are created 1 s after the repository is set up, five a second (captured: 2 to 3 s after `created_at`). A label `label_created` makes is never default, and `label_deleted` removes any label, default or not.

`commits_pushed` carries the commits' content ([git domain](domain-git.md#two-ways-in-one-store)), because changed files, patches, diff hunks and thread positions are computed from it. The twin never stores changed files or counts as events.

**Derived state**

| Field | Rule |
| --- | --- |
| `state` | `open` until closed or merged. GraphQL `OPEN`, `CLOSED`, `MERGED`; REST `state` is only `open` or `closed`, with `merged` a boolean (observed) |
| `closedAt`, `mergedAt` | The closing and merging event's time. Equal for a merge (observed) |
| `updatedAt` | The [bump table](#updatedat). Whole seconds, UTC. `createdAt <= updatedAt` always |
| `headRefOid`, `head.sha` | The tip of the head branch as of the last push before the PR closed. After a merge it stays the last head commit (observed: `headRefOid` is not the merge commit) |
| `baseRefOid`, `base.sha` | The base branch's tip when the PR last computed it (believed: opened, base changed, reopened, push to the base). It is not the merge commit's parent (observed: `acee710` against parents `480a182` and `a18329c`) |
| Counts: `commits`, `changed_files`, `additions`, `deletions`, `comments`, `review_comments` | Computed in the tick. REST `comments` is **issue comments only** and `review_comments` every review comment, replies and outdated ones included (observed: 0 and 14 on PR 15100) |
| `mergeable`, `mergeStateStatus`, `mergeable_state` | [Mergeability](#mergeability) |
| `reviewDecision` | [Review decision](#review-decision) |
| `authorAssociation` | [authorAssociation](#authorassociation) |
| `totalCommentsCount` (GraphQL) | Observed to equal issue comments plus review comments plus reviews with a non-empty body on three PRs, and one more on a fourth (PR 9595: 6 against 5). **Captured**: a stored count that only some events recount: an issue comment posted or deleted, a review with comments (a reply too), a review comment deleted, a review dismissed, a push to the head. A body-only review, an approval and a close leave it stale, which explains `sandbox-b` #1 reading 3 against the rule's 4 and the off-by-one on PR 9595. The `total_comments` system recounts on those events only (`total_comment_count`); REST's issue list sorts by it (`sort=comments`) |
| `closed_by` (REST issue) | Who closed the pull request, or merged it (the merger, not the author); `null` while open and again after a reopen (observed). GraphQL's pull request says it only in its timeline |

**Core fields**

| Concept | GraphQL (`PullRequest`) | REST (`pull-request` on a single GET, `pull-request-simple` in lists) |
| --- | --- | --- |
| IDs | `id`, `databaseId`, `fullDatabaseId`, `number` | `node_id`, `id`, `number` |
| Title, body | `title`, `body` | `title`, `body` |
| State | `state`, `closed`, `merged`, `isDraft`, `locked`, `activeLockReason` | `state`, `merged` (single only), `draft`, `locked`, `active_lock_reason` |
| Author | `author` (`Actor`, null if deleted), `authorAssociation` | `user`, `author_association` |
| Timestamps | `createdAt`, `updatedAt`, `closedAt`, `mergedAt` | `created_at`, `updated_at`, `closed_at`, `merged_at` |
| Head and base | `headRefName`, `headRefOid`, `baseRefName`, `baseRefOid`, `headRepository`, `baseRepository`, `isCrossRepository` | `head` and `base`, each `{label, ref, sha, repo, user}` |
| Merge | `merged`, `mergedBy`, `mergeCommit { oid }`, `mergeable`, `mergeStateStatus` | `merged_by`, `merge_commit_sha` (`2022-11-28` only), `mergeable`, `mergeable_state` (single only) |
| Labels, milestone | `labels`, `milestone` | `labels`, `milestone` |
| People | `assignees`, `reviewRequests` | `assignees`, `assignee` (`2022-11-28` only), `requested_reviewers`, `requested_teams` (empty) |
| Counts | `additions`, `deletions`, `changedFiles`; `commits`, `comments`, `reviews`, `files` `.totalCount` | `additions`, `deletions`, `changed_files`, `commits`, `comments`, `review_comments` (single GET only) |
| Decision | `reviewDecision` | **none** |
| URLs | `url`, `resourcePath`, `permalink` | `html_url`, `url`, `diff_url`, `patch_url`, `issue_url`, `commits_url`, `comments_url`, `review_comments_url`, `review_comment_url`, `statuses_url`, `_links` (each a function of repository and number, as the repository's) |

The REST list item has no `merged`, `mergeable`, `mergeable_state`, `merged_by`, `comments`, `review_comments`, `commits`, `additions`, `deletions`, `changed_files` or `maintainer_can_modify` (observed 2026-11-29, as the schema says). `merge_commit_sha` and the singular `assignee` go in `2026-03-10`, as [domain.md](domain.md#rest-api-versions) says. Not implemented: `stack`, projects, hovercards, suggestions, the legacy `timeline`. A pull request's `participants` are an issue's ([issues](domain-issues.md)) plus whoever submitted a review, and its body, reviews' and review comments' edits are `userContentEdits` rows (believed). REST fields the schema requires that the twin has no cause for follow [the policy for REST bodies](rest-organisation.md#how-a-body-is-made): left out unless a documented constant is true for every PR the model can produce.

**Endpoints**

| What | GraphQL | REST |
| --- | --- | --- |
| Look up | `repository(owner:, name:) { pullRequest(number:) }`, `node(id:)` | `GET /repos/{o}/{r}/pulls/{n}` |
| List | `Repository.pullRequests(first, after, states, baseRefName, headRefName, labels, orderBy)` | `GET /repos/{o}/{r}/pulls?state&head&base&sort&direction` |
| Same as an issue | none | `GET /repos/{o}/{r}/issues/{n}`, and the [issues list includes PRs](#where-rest-and-graphql-disagree) |

**Listing and ordering** (observed 2026-11-29 on `cli/cli`)

- GraphQL `pullRequests` with **no `orderBy` is oldest first**, by database ID, with cursors `[id]`. `states` omitted means every state. So does an empty `states: []`. `labels` keeps a PR with **any** of the names, ignoring case, and `labels: []` keeps **none** (observed 2026-11-29 on `cli/cli`: `dependencies` 411 and `enhancement` 26 gave 437 together, `labels: []` 0, `states: []` all 4892). `orderBy` takes `IssueOrder` (`CREATED_AT`, `UPDATED_AT`, `COMMENTS`), a direction required; cursors are `[timestamp, id]`, and for `COMMENTS` (by the issue comment count) `[null, id]`, after which GitHub's next page is empty (captured 2026-12-02, `pr-orders`: [GraphQL pull requests](graphql-pull-requests.md#orders-captured)).
- REST `pulls`: `state` defaults to `open`; an unknown `state` is ignored and gives the default (200, observed, as the other lists); `sort` is `created` (default), `updated`, `popularity` (the issue comment count) or `long-running` (`created`'s order, captured). **`direction` defaults to `desc` for `created` and when `sort` is absent, and `asc` for the other sorts** (documented, and observed: `sort=updated` alone returned the oldest-updated first, `popularity` page 2 continued ascending). The twin serves all four ([REST pull requests](rest-pull-requests.md#sorts-and-the-deep-page-cap)).
- `head` is `user:ref-name` or `org:ref-name`, `base` a branch name. GraphQL has `headRefName` and `baseRefName` only.

### Base changes

`pr_edited` with a base (REST's `pulls/update` with `base`, GraphQL's `updatePullRequest(baseRefName:)`) is the one cause; the projection derives the rest in the same tick: the merge base, commits, changed files, outdated threads, the test merge and the `base_ref_changed` timeline item (`BaseRefChangedEvent` from the old to the new branch). None of it is captured: every rule here is **believed**, from GitHub's docs ([changing the base branch](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/proposing-changes-to-your-work-with-pull-requests/changing-the-base-branch-of-a-pull-request)) and the pinned specs.

- Who may: the domain's `pr_edited` rule, the author or write.
- Only an **open** pull request's base changes, to a branch of the base repository that exists, isn't the head branch, isn't already the base of another open pull request from the same head, and is missing at least one of the head's commits. Each refusal answers not implemented, naming it, as no capture shows GitHub's answer; `owner:branch` (a base in another repository) is refused the same way.
- **Approvals are not guessed at.** GitHub's docs don't say whether a base change dismisses an approval under `dismiss_stale_reviews`; the twin refuses (not implemented) a base change while the pull request has an undismissed approval and the old or the new base has a rule that dismisses stale reviews. Without such a rule, reviews and the decision are untouched.
- Threads: [after a base change](#review-threads-and-comments).

### Retargets

When a merged pull request's head branch is deleted (`head_ref_deleted`, however it is deleted: `delete_branch_on_merge`, REST's `DELETE git/refs` or GraphQL's `deleteRef`), every open pull request based on that branch moves onto the merged pull request's base, as GitHub's docs say ([automatic deletion of branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-the-automatic-deletion-of-branches)). **Believed**: no capture has one.

- **Derived, not a cause.** The move is GitHub's rule, applied by the deletion, so no event records it: the domain (`prdomain/retarget.go`) and the projection (`prproj/apply_retarget.go`) each derive it from the `head_ref_deleted`, and a seed tells a stacked merge as `pr_merged` and `head_ref_deleted` only. A branch rename reuses the same helpers (below).
- Each pull request moved is checked as a base change by its author would be ([base changes](#base-changes)). One that fails (no commits the new base lacks, another open pull request from its head already into the new base, an approval a stale-approval rule might dismiss), or that would bring in a [code owner](domain-branch-protection.md#codeowners) it never asked, refuses the deletion as not modelled: GitHub's `automatic_base_change_failed` and what it leaves aren't known. Under `delete_branch_on_merge` that refuses the merge too, by name (`pullwrite.MergeRetargetUnmodelled`).
- What follows is a base change's: the merge base, commits, changed files and outdated threads from the new base, the test merge made again, and an `updatedAt` bump at the deletion's time. Each gets an `automatic_base_change_succeeded` event (`AutomaticBaseChangeSucceededEvent`, the old base in `oldBase`, the new in `newBase`) by the deleter, after the deletion's own `head_ref_deleted`, in number order.
- A **closed** pull request based on the branch keeps its base's name, and can't be reopened while that branch is gone (not allowed, believed). A merged one keeps its base too.
- Deleting the head of a pull request that is closed but not merged, while an open one is based on it, stays refused: GitHub closes those (`base_ref_deleted`), which isn't modelled.

**A branch renamed** (`branch_renamed`, REST's `repos/rename-branch`) moves what names it, as GitHub's docs say ([renaming a branch](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-branches-in-your-repository/renaming-a-branch)). **Believed**: no capture renames a branch anything names (`git-rest` renames one nothing does).

- Each **open** pull request based on it is retargeted onto the new name: the same commit, so its merge base, commits, files, threads and test merge are unchanged and need no base change's check. It gets a `base_ref_changed` event (`BaseRefChangedEvent`, previous and current names) by the renamer, in number order, and an `updatedAt` bump at the rename's time. Which event GitHub records (if any) and whether it bumps is not captured.
- Each **open** pull request whose head it is, in its repository or from it as a fork, follows the new name (`head.ref`, `headRefName`), with no event and no bump. A **closed or merged** pull request keeps both old names, as for a deletion; its head or base then names no branch, so it can't be reopened until one by that name exists again (as after a deletion).
- The repository's **default branch** follows (the projection's `repos.default_branch`, the organisation domain through `orgdomain.BranchRenamed`; the served repository's `HEAD` follows it). Renaming it needs admin (GitHub's REST docs); a writer's rename is refused by name (`prdomain.ErrDefaultBranchNeedsAdmin`, a 501) as GitHub's answer isn't captured.
- The branch's own **protection rule**, one whose pattern is its exact name, moves with it ("branch protection rules that explicitly reference the old name"); [wildcards and who may rename](domain-branch-protection.md#causes).
- Not modelled, as the twin has none: draft releases and GitHub Pages sources, which GitHub's docs say follow too.

### Merged another way

"A pull request can be marked as merged if its head branch commits become reachable from the base branch outside that pull request. This can happen when the same commits are merged through another pull request or pushed directly to the default branch", "even if branch protection rules on that pull request were not satisfied" (GitHub's docs, [indirect merges](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/about-pull-request-merges#indirect-merges), read 2026-12-27). No capture has one.

- **Derived, not a cause.** Whatever moves a branch (a push, a merge of another pull request or of branches, a file or a ref written over an API, a fork's sync, a merge queue's landing) merges each open pull request into it whose head it then has, a draft too, in the same tick: `prdomain/reached.go` and `prproj/apply_reached.go`. The twin asks it of every base, where GitHub's page has "can be".
- **Not one whose head was in its base already**: a head pushed back to its base has nothing of its own, and stays open, however its base moves then. What GitHub does with such a head isn't documented (P31).
- **Not by a squash or a rebase of another pull request**, whose commits are new ones. Nor is a pull request into another branch: of a stack merged from its top, the one below is merged and the one into the middle stays open.
- **When** is the event's time, and **who** is who moved the base, as the push's webhook says it: a queue's bot for a landing (believed, P31).
- **Which commit** (`merge_commit_sha`, `mergeCommit`, the `MergedEvent`'s) is the first on the base, along first parents, that has the head: the merge commit that brought it, or the head itself where the base was moved forward to it (believed, P31).
- **It is a merged pull request like any other** from there: its commits, files and counts are those it had, it has `merged` and `closed` on its timeline, its `updatedAt` moves, it can't be reopened or merged, and pushing the base back changes nothing. Its webhook is `closed`, its workflows on `closed` run, and it leaves [a merge queue](merge-queue.md#what-takes-an-entry-out) as already merged.
- **Its head branch stays**, whatever `delete_branch_on_merge` says (believed, P31). Deleting it by hand [retargets](#retargets) what is based on it.
- **One that was closed stays closed**, and isn't reopened once its base has its head: there are no commits between them, which is refused by name as it is of a new pull request (believed, P31). With a new commit it can be.
- **Reverting it** (`revertPullRequest`) is refused by name, as its merge commit may have brought more than its own changes.

## Pull requests from forks

Captured 2026-12-02 (`forks`): admin forked `sandbox-a` with `default_branch_only`, pushed a branch to the fork, opened #11 against the source with `head: ghtwin-admin:branch` and `maintainer_can_modify`, pushed again, closed it and deleted the fork.

- **The fork** (`repo_forked`, with `default_branch_only`) has its source's branches, or only the default with `default_branch_only` (captured: `branches` lists `main` alone), at the source's commits: a fork shares its source's objects. Its `created_at` is its own; its `pushed_at` is the source's (captured); it has `has_issues` false (captured) and no labels (believed: the default labels come with `repo_created`). `parent` and `source` are the full repositories without `permissions` (captured). The source's `forks_count` and `forkCount` count it, and `GET /repos/{o}/{r}/forks` and `Repository.forks` list it.
- **The head.** `head_repo` names the fork, which must be in the base's network (its root is the base's root; otherwise invalid) and readable by the actor; the head branch must exist there. Opening needs read on the base only (believed, from GitHub's docs: anyone who can read a repository can propose a change from their fork). The head's commits are fetched into the base, as GitHub's `refs/pull/N/head`, so commits, files, the merge base and the merge work as for a same-repository head; a push to the fork's branch moves the head (captured: `headRefOid` and the commits follow the second push).
- **`maintainer_can_modify`** is the flag the author set, served while the pull request is open and the fork exists: false in the close's own answer, with the fork still there (captured: `forks` 045, once `pulls/update` was replayed), and once the fork is deleted (047). A merged one is believed false too, and a reopened one to have the flag again. It is invalid on a same-repository head and on a fork owned by an organisation (believed, from GitHub's docs). With it, anyone with write on the base may push to the head branch in the fork (believed).
- **What the APIs show.** REST `head.label` is `fork-owner:branch`, `head.user` the fork's owner, `head.repo` the fork; GraphQL `isCrossRepository` true, `headRepository` the fork, `headRepositoryOwner` its owner, `maintainerCanModify`. `?head=owner:branch` filters on the head's owner (captured).
- **The fork deleted.** The pull request stays, with its head ref, SHA and commits as last seen. REST `head.repo` is null and `head.label` and `head.user` keep the owner; GraphQL `headRepository` is null, `headRepositoryOwner` and `isCrossRepository` true stay (captured). It can't be reopened (believed: there is no head to reopen with). A repository with forks still can't be deleted.

## Labels and milestones

Defined per repository, attached to PRs (and issues). A PR carries the labels as objects (REST) or a connection (GraphQL).

**Causes.** `label_created` and `milestone_created` by someone with triage; renaming, recolouring and closing a milestone are `label_changed`, `milestone_changed` events (a renamed label changes every PR's label objects; captured as not bumping its PRs). `label_deleted` (triage) removes the label from the repository and from every PR that carries it, and bumps those PRs' `updatedAt` on the delayed path (captured: readable a second later in `pr-bumps`); `GET /labels/{name}` is then a 404 "Not Found". The repository's labels are `GET /repos/{o}/{r}/labels` (by ID; `Link` on `/repositories/{id}/labels`), `GET /labels/{name}` and GraphQL `Repository.labels` (`orderBy` `NAME` or `CREATED_AT`; `query` not implemented). `milestone_deleted` (triage) removes the milestone from the repository and from every issue and pull request in it; its number is never used again ([docs/domain-issues.md](domain-issues.md#labels-and-milestones)).

**Core fields.** Label: `id`, `name`, `color`, `description`, `default` / `isDefault`, `url`; GraphQL adds `createdAt`, `updatedAt`. Milestone: `number`, `title`, `description`, `state`, `dueOn` / `due_on`, `createdAt`, `closedAt`, `creator`, `open_issues` / `closed_issues` (REST; counts include PRs, believed). GraphQL `PullRequest.labels(orderBy)` defaults to `CREATED_AT` ascending, as the schema says, and its cursors are **positions** (the base64 of `"1"`, `"2"`; observed), not keys, so a label added or removed mid-pagination shifts the page. REST's `GET /repos/{o}/{r}/labels` is ordered by name, ignoring case (captured: issues-rest 160 and 161, where GitHub's ten defaults and the repository's own interleave); an issue's or pull request's own list is believed to be in creation order, which no capture tells from name order.

## Changed files

The files the PR changes: the diff of the head against the merge base. **Derived from git, never an event.**

**Causes.** `commits_pushed` on the head branch, `pr_edited` with a new base, and a push to the base branch (moves the merge base). Nothing writes a file row directly.

**Derived state.** Per file: path, status, additions, deletions, the patch. The PR's `changedFiles`, `additions`, `deletions` are sums. Order: **by path, ascending** (observed on both sides: `internal/authflow/revoke.go`, `.../revoke_test.go`, `internal/config/config.go`, ...). Caps, believed from the REST docs: 3000 files, and the list ends there. Patches, renames and binary files are git's defaults with GitHub's inter-hunk context (**captured**, [diffs](diffs.md)); copies aren't detected, so `COPIED`, `CHANGED` and `unchanged` never appear.

| Concept | GraphQL (`PullRequestChangedFile`) | REST (`diff-entry`) |
| --- | --- | --- |
| Path | `path` | `filename`, `previous_filename` for a rename |
| Status | `changeType`: `ADDED`, `DELETED`, `MODIFIED`, `RENAMED`, `COPIED`, `CHANGED` | `status`: `added`, `removed`, `modified`, `renamed`, `copied`, `changed`, `unchanged` (**`removed` against `DELETED`**) |
| Counts | `additions`, `deletions` | `additions`, `deletions`, `changes` (their sum) |
| Patch | none | `patch`: omitted for a binary or empty file and from 3000 changes or 102,400 bytes (**captured**; [diffs](diffs.md)) |
| Blob | none | `sha` (the blob), `blob_url`, `raw_url`, `contents_url` |
| Viewer state | `viewerViewedState` (the viewer's own marks, `pr_file_viewed` and `pr_file_unviewed`) | none |

GraphQL: `PullRequest.files(first, after)` (cursors are positions). REST: `GET /repos/{o}/{r}/pulls/{n}/files`.

## Commits on a PR

The commits between the merge base and the head, oldest first (observed: committer date ascending on 7 commits; GitHub orders by topology and then date, believed).

**Causes.** `commits_pushed` and `pr_opened` (the head commits). A force push replaces the list (believed: the old commits leave `commits` and a `HeadRefForcePushedEvent` appears in the timeline, [the timeline](#the-timeline)).

**Derived state.** The list, `commits.totalCount`, `headRefOid`. Caps, believed: REST lists at most **250** commits (documented), GraphQL's is unconfirmed.

**Core fields.** The commit is the git object: SHA, message, author and committer (name, email, date) and the user each email maps to, parents, tree. Dates come from the event, not the clock: a commit pushed today can be years old, and the sync cares.

| Concept | GraphQL (`PullRequestCommit { commit }`) | REST (`commit` list item) |
| --- | --- | --- |
| Wrapper | `PullRequestCommit.id`, `.commit` | none: the commit itself |
| SHA | `oid`, `abbreviatedOid` | `sha` |
| Message | `message`, `messageHeadline` | `commit.message` |
| Author, committer | `author`, `committer` (`GitActor`: `name`, `email`, `date`, `user`) and `authoredDate`, `committedDate` | `commit.author`, `commit.committer` (`name`, `email`, `date`) and top-level `author`, `committer` (the linked users, **null when the email maps to no account**) |
| Parents | `parents { nodes { oid } }` | `parents[].sha` |
| URLs | `url`, `resourcePath` | `html_url`, `url`, `comments_url` |
| Not core | stats, `status`, signature, checks | `stats`, `files`, `verification`, `commit.tree` |

The GraphQL `author.user` and REST top-level `author` are null for an email that no account claims (believed); commits made with a persona's noreply address (`<id>+<login>@users.noreply.github.com`, as [test-org.md](test-org.md#actors) says) link to it. `GitActor.date` and `authoredDate` agree (observed). `messageHeadline` is the first line, cut to 69 characters and `…` when it is longer than 70 (observed 2026-11-29 on twenty `cli/cli` merge commits: lines of 73 to 98 characters read as 70, lines of 68 and exactly 70 whole).

## Issue comments

The conversation on the PR itself, as on an issue.

**Relationships.** One PR, one author. (GraphQL calls it `IssueComment` and exposes it on `PullRequest.comments`, and `IssueComment.pullRequest` points back. REST hangs it off the issue: `issue_url`.)

**Causes**

| Event | Actor needs | Effect |
| --- | --- | --- |
| `issue_comment_posted` (PR, body) | Read on the repo (public: any signed-in account); write if the PR is locked | Creates it, even on a closed or merged PR (observed: a comment on a PR merged a month earlier) |
| `issue_comment_edited` | The author, or admin | `updatedAt` of the comment |
| `issue_comment_deleted` | The author, or write | Removes it |

**Derived state.** The comment's `updatedAt` is its last edit and **is not moved by a reaction** (observed). `authorAssociation` follows [the rule](#authorassociation). The PR's `comments` count.

**Core fields**

| Concept | GraphQL (`IssueComment`) | REST (`issue-comment`) |
| --- | --- | --- |
| IDs | `id`, `databaseId` | `node_id`, `id` |
| Author | `author`, `authorAssociation` | `user`, `author_association` |
| Body | `body` | `body` (`body_text` and `body_html` need [a media type of their own](rest-pull-requests.md#body-types): not implemented) |
| Timestamps | `createdAt`, `updatedAt` | `created_at`, `updated_at` |
| Parent, URLs | `pullRequest`, `url` | `issue_url`, `html_url`, `url` |
| Reactions | `reactions`, `reactionGroups` | `reactions` (a rollup, see [reactions](#reactions)) |

REST's `performed_via_github_app` names a bot's App ([App writers](app-writers.md#who-wrote-it)). Endpoints: GraphQL `PullRequest.comments(first, after, orderBy)` (`IssueCommentOrder`, `CREATED_AT`); REST `GET /repos/{o}/{r}/issues/{n}/comments?since` and the repository-wide `GET /repos/{o}/{r}/issues/comments?sort&direction&since` (which includes comments on issues), `GET .../issues/comments/{id}`. Order: ascending by ID on both (documented, observed); cursors `[databaseId]`. REST `since` filters on `updated_at` (believed).

## Reviews

A reviewer's verdict on the PR: a state, an optional body, and the inline comments submitted with it.

**Relationships.** One PR, one author (the reviewer), the head commit it was made against, and zero or more review comments. **A reply in a thread is a review too**: on PR 15100 the author's replies are each a `COMMENTED` review with an empty body and one comment (11 reviews, 14 comments, observed). So a reply is `review_submitted` with one comment that has `reply_to`, and `reviews.totalCount` counts it.

**Causes**

| Event | Actor needs | Effect |
| --- | --- | --- |
| `review_submitted` (PR, state `approved`, `changes_requested` or `commented`, body, commit, comments each with path, line, side, optional start line, body, optional `reply_to`) | Read on the repo. **Not the PR's author, for approve and request changes** (captured for an approval: `pr-bumps` 319's 422; believed for a request for changes). A review on a closed PR is allowed (believed) | Creates the review and its comments, each starting a thread or joining the one `reply_to` names, and ends the reviewer's own review request (believed, from REST's description of `requested_reviewers`; [a team's request](#a-teams-request) stays) |
| `review_dismissed` (review, message) | Write | State becomes `DISMISSED`, and a dismissal message is kept |
| `review_edited` (review, body) | The review's author | The body changes; `lastEditedAt` and the review's `updatedAt` become the edit's time at once (captured) |
| `review_started` (PR, body, comments) | Read on the repo | A `PENDING` review only its author sees ([below](#pending-reviews-file-level-comments-and-dismissals)) |
| `review_submitted` (review, state, body) | The pending review's author | Submits it ([below](#pending-reviews-file-level-comments-and-dismissals)), ending the author's own review request as above |
| `review_deleted` (review) | The pending review's author | Removes it and its comments ([below](#pending-reviews-file-level-comments-and-dismissals)) |
| `review_comment_drafted` (review, comment) | The pending review's author | Adds one thread or reply to the pending review, pending with it (believed) |
| Stale approvals dismissed by a push | the projection, when the base branch's [rule](domain-branch-protection.md#the-rule) says so | Same effect as a dismissal, with no message; a system of the tick, not an event in the log, that writes a derived `review_dismissed` timeline event by whoever moved the head (believed) |

**Pending reviews** (`PENDING`: started, unsubmitted, visible only to their author) are modelled: [below](#pending-reviews-file-level-comments-and-dismissals).

**Derived state**

| Field | Rule |
| --- | --- |
| `state` | The submitted state, `DISMISSED` after a dismissal. REST and GraphQL both use the upper-case values (observed) |
| `submittedAt` | The submission's time; null while `PENDING` (REST leaves `submitted_at` out) |
| `createdAt`, `publishedAt`, `updatedAt` | `createdAt` and `publishedAt` are when it was started (the submission, for a review submitted at once); `updatedAt` the submission. Observed to differ by 0 to 1 s after submission (a review at 18:48:19 was updated at :20) |
| `commit` | The head at submission. Not moved by later pushes (observed: reviews on one PR show three different commits) |
| `authorAssociation` | [The rule](#authorassociation) |
| Counts | `comments.totalCount` |
| Bumps | The PR's `updatedAt`, [every state](#updatedat) |

**Order.** Chronological, ties by ID (documented: "chronological order"). GraphQL cursors are `[submittedAt, createdAt, id]`, three elements (observed). REST `reviews` has no sort parameters and pages by offset.

**Core fields**

| Concept | GraphQL (`PullRequestReview`) | REST (`pull-request-review`) |
| --- | --- | --- |
| IDs | `id`, `databaseId` | `node_id`, `id` |
| Author | `author`, `authorAssociation` | `user`, `author_association` |
| Verdict | `state`, `body` | `state`, `body` |
| Times | `submittedAt`, `createdAt`, `updatedAt`, `publishedAt` | `submitted_at` only |
| Commit | `commit { oid }` | `commit_id` |
| Comments | `comments`, `onBehalfOf` (the asked teams the reviewer is in, GraphQL only) | `GET .../reviews/{id}/comments` |
| URLs | `url`, `resourcePath`, `pullRequest` | `html_url`, `pull_request_url`, `_links` |

Not implemented: `isCopilotCodeReview`, Copilot effort fields. GitHub has no REST route for a review's reactions; GraphQL has the field.

**Endpoints**: GraphQL `PullRequest.reviews(first, after, states, author)`, `latestReviews`, `latestOpinionatedReviews(writersOnly)`, `viewerLatestReview`; REST `GET .../pulls/{n}/reviews`, `GET .../pulls/{n}/reviews/{id}`, `GET .../pulls/{n}/reviews/{id}/comments`.

### A team's request

What a review does to the request of a team asked to review, by hand or as a [code owner](domain-branch-protection.md#codeowners). Each write that publishes a review counts: a review submitted, a review comment on its own, a reply.

| Reviewer | Effect |
| --- | --- |
| In the team asked itself | The review, of any verdict, or the comment on its own, is made for the team (`onBehalfOf`) and ends its request, and that of every other team asked they are in. **No event or webhook says so** (**believed**) |
| In no team asked: an outsider, a member of the team above the one asked, any App's bot | Recorded as with no team asked, and every team stays asked (**believed**) |
| Anyone in the team, or in one under it: a reply on its own, with no pending review to join | **Not implemented** ([P24](#open-questions)) |
| In a team under the one asked, and not in it | **Not implemented** (P24) |
| In a team asked whose review assignment was turned on since | As without it: the review ends the request (**believed**) |
| The pull request's author, in a team asked | **Not implemented** (P24) |

The refusals are by name, from one function, `reviewwrite.TeamAsked`. A seeded `review_submitted` of those three kinds is taken, and leaves the team asked.

**Asking a team with review assignment on** is refused by name, by hand or as a code owner, and a seeded `pr_review_requested` of one is refused too. GitHub takes the team off and asks some of its members in its place, or keeps the team beside them where the base needs a code owner's review ([code review settings](https://docs.github.com/en/organizations/organizing-members-into-teams/managing-code-review-settings-for-your-team)); which members, in what order and by which events isn't documented, and it skips those whose status is busy, which isn't modelled (P24).

**An App without Members: read** can't see a team. GraphQL lists the request to it, and its `ReviewRequestedEvent` or `ReviewRequestRemovedEvent`, with `requestedReviewer` null and a `FORBIDDEN` error, "Resource not accessible by integration", for each, beside the rest of the answer (**believed**: a request, [one](https://github.com/pingdotgg/t3code/issues/19549), [two](https://github.com/HerrDerb/githoot/pull/55), [three](https://github.com/lfreleng-actions/github-code-monkey-bot/issues/71); an event with a null reviewer, [one](https://github.com/lfreleng-actions/github-code-monkey-bot/issues/52); the removal's event and an event's error, inferred from the same rule). REST's `requested_teams` leaves the team out, and its issue events and timeline are refused by name ([W27](webhooks.md#open-questions)). Anyone else who can't see the team isn't told of the request.

After the end, `reviewRequests`, `requested_teams` and the `review-requested:` search no longer have the team, and it can be asked again (`team_reviewers`, `rerequestReviews`), as anyone who has reviewed. Whether a code owner approved is worked out from the review and not the request, so a member's approval still counts under [require review from code owners](domain-branch-protection.md#what-a-rule-does-to-a-merge). A request subscribes the team's members, one report says ([53163](https://github.com/orgs/community/discussions/53163)); the twin subscribes nobody, so `viewerSubscription` is refused, for a viewer with none of their own, on any pull request that ever asked a team.

Why each is believed (no capture has a review of a pull request while a team is asked). These are third parties' reports, but for the first:

- **It ends.** GitHub: a requested reviewer who submits a review is no longer requested (REST's `pulls/list-requested-reviewers`), and with review assignment on, "once the individual completes their review, the team is removed" ([code review settings](https://docs.github.com/en/organizations/organizing-members-into-teams/managing-code-review-settings-for-your-team)). Without assignment: [5289](https://github.com/orgs/community/discussions/5289), [16853](https://github.com/orgs/community/discussions/16853), and a tool's author on two live pull requests ([109](https://github.com/Alexandr-Kravchuk/github-pr-manager/pull/109); [111](https://github.com/Alexandr-Kravchuk/github-pr-manager/pull/111), an approval). None tells one verdict from another; the tool's author has "any member submits a review".
- **A comment on its own ends it**: "I add a comment with the 'Add single comment' button. The PR says I have reviewed on behalf of the team, it removes the team reviewer" ([37994](https://github.com/orgs/community/discussions/37994)).
- **Every team they are in**: GitHub "considers it as approved on behalf of all the teams that I am part of" ([143012](https://github.com/orgs/community/discussions/143012)). That each one's request then ends is inferred from the rule above.
- **No event**: "no ReviewRequestRemovedEvent, the request just goes" ([a tool's author](https://github.com/Alexandr-Kravchuk/github-pr-manager/pull/109)), and a timeline printed in [another's pull request](https://github.com/canonical/charmed-kubeflow-workflows/pull/165) has a team asked, a review, and the team asked again with nothing between. A user's request is the same ([cli/cli#14858](https://github.com/ikuwow/dotfiles/pull/527), quoted there). Against it, [one report](https://github.com/baseten/agent-skills/issues/297) has a team's `review_request_removed` at the moment a review bot answered; it doesn't say who removed it, and a bot is in no team.
- **Someone else's leaves the team asked**: only a member reviews for a team, so there is no request of the team's to end. Only users are in teams, so a bot never is.

### Review decision

`reviewDecision` (GraphQL only; REST has no equivalent) is the PR's status "with respect to code review": `APPROVED`, `CHANGES_REQUESTED`, `REVIEW_REQUIRED` or null (the `reviews` system in [pull request events](pull-request-events.md#projection)). The rules come from two sources: a bulk read of about 1,800 PRs on 2026-11-29, in repositories with rules and without, and **captures on the test org** the same day ([raw captures](raw-captures.md#what-the-captures-show): `review-decision` on `sandbox-b` under branch protection, `pr-bumps` and `bump-timing` on `sandbox-a` with none). Every reviewer in the captures has write.

1. **Only each reviewer's latest opinionated review counts.** `COMMENTED` never replaces a verdict, and a later `APPROVED` replaces an earlier `CHANGES_REQUESTED` and the reverse. **Captured** (admin's `CHANGES_REQUESTED` then `COMMENTED` stayed `CHANGES_REQUESTED`; bravo's `CHANGES_REQUESTED` then `APPROVED` gave `APPROVED`); also observed in the sample. A `PENDING` review has no vote (captured 2026-12-02, [below](#pending-reviews-file-level-comments-and-dismissals)).
2. **A standing `CHANGES_REQUESTED` wins** over any number of approvals. **Captured**, with and without a rule. The sample's one exception (a merged `home-assistant/core` PR, `APPROVED` with both) is unexplained; a reviewer without write is the guess, and the captures can't test it.
3. **A `DISMISSED` review has no vote.** **Captured**: dismissing the only change request gave `APPROVED` from the remaining approval; dismissing one of two required approvals gave `REVIEW_REQUIRED`.
4. **Without a rule requiring reviews, null until someone gives a verdict, then the verdict.** **Captured** on `sandbox-a`: null after opening and after a `COMMENTED` review, `APPROVED` after one approval, `CHANGES_REQUESTED` after a change request. This **overturns the sample's belief** that an approval leaves it null without a rule (six `golang/go` PRs and `cli/cli#52`): those approvers probably lacked write. `REVIEW_REQUIRED` only occurs under a rule. Under a rule with nothing approved it is `REVIEW_REQUIRED`, open or closed (captured on opening; observed in the sample for closed PRs).
5. **Under a rule, approvals short of the required count leave it at `REVIEW_REQUIRED`.** **Captured**: raising the rule to two approvals turned one approval from `APPROVED` to `REVIEW_REQUIRED` at once, and a second gave `APPROVED`; lowering it back to one turned it to `APPROVED`. Code owners and approvers without write are other causes in the sample.
6. **The PR author can't approve their own PR**: REST answers 422 `{"message": "Unprocessable Entity", "errors": ["Review Can not approve your own pull request"]}`. **Captured**. So the author's verdicts never reach the decision; whether the author's `REQUEST_CHANGES` is refused the same way is not captured.
7. **Stale approvals**: with `dismiss_stale_reviews`, a push turned both approvals to `DISMISSED` (their `updatedAt` the moment the push reached the PR, 2 s after it and the PR's own new `updatedAt`, `submittedAt` unchanged) and the decision to `REVIEW_REQUIRED`; admin's earlier `CHANGES_REQUESTED` was not dismissed, but no longer counted, because admin's later approval (now dismissed) had replaced it, and `COMMENTED` reviews were untouched. Without the setting an approval survived a push and the decision stayed `APPROVED`. **Captured**.
8. **The decision persists after close and merge.** **Captured** (`APPROVED` after closing and after a squash merge); also observed in the sample.
9. **A rule change applies at once to open PRs** and doesn't bump `updatedAt`. **Captured**.

Where the twin goes beyond the captures (**believed**, each a question for the test org, P4):

- **Only reviewers with write count**, judged by their permission now, so granting or removing write changes the decision at once. This explains both of the sample's anomalies above (approvals that left it null, the change request an approval outvoted), but no capture has a reviewer without write.
- **A bot has write when its App's installation has `contents:write`** (inferred; no source names Apps). Without it, only an approval under a rule that requires approvals is known not to count; where the decision turns on any other verdict of such a bot, `reviewDecision` and the merge are not implemented, by name ([App writers](app-writers.md#who-a-verdict-counts-for)).
- **A rule requiring 0 approvals is no rule** for the decision (null until a verdict), unless it asks for [a code owner's approval or one of the last push](domain-branch-protection.md#what-a-rule-does-to-a-merge), which leave it at `REVIEW_REQUIRED` until they are there; its `dismiss_stale_reviews` still applies.
- **Stale dismissal** happens when the head of an open PR moves: a push to it, or another PR merged into it (the merge is a head move as for [mergeability](#mergeability); only the push is captured). Not a push to the base, nor to the head of a closed PR. A stale-dismissed review has no dismissal message or actor, and can't be dismissed again.
- **A reviewer's reviews rank by ID**, which is submission order: a pending review's ID is its start's, but while it is pending its author can't submit another review or reply (believed: GitHub's 422 "User can only have one pending review per pull request"; [pending reviews](#pending-reviews-file-level-comments-and-dismissals)), so nothing of theirs can come between its start and its submission. One function, `prdomain.Decide`, applies these rules for both the projection's `reviews` system and the merge gate.
- **Closed and merged PRs keep following** their reviews, their reviewers' permissions and their base branch's rule (rule 8 captures only that the decision survives the close and merge).
- **A merge is refused** under an unmet rule unless by an admin (captured, merge-gate; [Mergeability](#mergeability)).

`mergeStateStatus` followed the decision under the rule: `BLOCKED` with `REVIEW_REQUIRED` or `CHANGES_REQUESTED`, `CLEAN` with `APPROVED`. With no rule a change request left it `CLEAN` (captured).

**Captured** (`review-decision` and `pr-bumps`): `latestReviews` is each reviewer's latest review by ID, of any state (a `COMMENTED` after a change request replaces it, a dismissed one reads `DISMISSED`), without the pull request's author, newest first. `latestOpinionatedReviews` is each reviewer's latest approval or change request, left out if that one was dismissed (an earlier one doesn't stand in), newest first; `writersOnly` keeps reviewers with write. Twice (`review-decision` 127, 135) `latestReviews` put an older approval first, a declared divergence. The omissions on `rust#164461` were likely the same rules.

## Review threads and comments

A thread is the discussion at one place in the diff: a root review comment and its replies. **GraphQL only**: REST has no thread, only comments with `in_reply_to_id`.

**Relationships.** A thread belongs to a PR and a path (and a line or a range, or the whole file: `subjectType` `LINE` or `FILE`). Its comments are ordered by creation; each belongs to one review. Replies all point at the **root** (observed: four replies each with `in_reply_to_id` of the thread's first comment, though some answered a reply), so threads are flat.

**Causes**

| Event | Actor needs | Effect |
| --- | --- | --- |
| a comment in `review_submitted` or `review_started` with no `reply_to` | as a review | Starts a thread at (path, side, line, start line) on the commit the review names, or about the whole file (`subject_type: file`) |
| a comment in `review_submitted` with `reply_to` | as a review; the thread must exist | Joins that thread |
| `review_thread_resolved`, `review_thread_unresolved` | The PR's author, or write (believed); an App also `contents:write` and `pull_requests:write` | `isResolved`, `resolvedBy` |
| `review_comment_edited`, `review_comment_deleted` | The author (edit), write (delete) | The comment's `updatedAt`, or removal (a thread that loses its last comment goes) |
| `pr_file_viewed`, `pr_file_unviewed` | Read (believed) | The actor's `viewerViewedState` for a changed file: `VIEWED`, `DISMISSED` once a push changes its blob, `UNVIEWED` |
| `commits_pushed`, `pr_edited` (base) |  | Re-evaluates `isOutdated` and `line` |

**Derived state**

| Field | Rule |
| --- | --- |
| `isResolved`, `resolvedBy` | Set by the resolve event, cleared by unresolve. `resolvedBy` is non-null exactly when resolved (observed, 51 threads); a bot is a `User` there ([App writers](app-writers.md#inline-comments-and-threads)) |
| `isCollapsed` | **Equals `isResolved`.** An outdated, unresolved thread is not collapsed (observed in 51 threads; GraphQL's description says "collapsed (resolved)") |
| `isOutdated` | The thread's lines are no longer in the PR's diff at the current head: the code under the comment changed or went. It is **not** "the comment's commit is not the head": a thread whose root comment was made on the first commit, with the head three commits later, stayed current because its line moved from 26 to 30 (observed) |
| `line`, `startLine` | The line (and start of the range) at the current head, **null when outdated** (observed on 8 of 9 outdated threads; one outdated thread kept a line, unexplained) |
| `originalLine`, `originalStartLine` | The line on the commit the comment was made on. Never moves |
| `comment.commit` | The current head when current, else the original commit (observed: `fe9ea5c` against an `originalCommit` of `24968b6`) |
| `comment.position`, `originalPosition` | Index into the diff hunk. **An outdated comment read `position: 1` on both APIs** (observed; GitHub's docs call it closing down) |
| `comment.outdated` | The thread's `isOutdated` |
| `comment.diffHunk` | The hunk of the diff on the original commit that ends at the comment's line |
| Thread's `startLine` for a one-line comment | **Set, equal to `line`** on the thread, while REST `start_line` and the comment's own `startLine` are null (observed: 30, 30 and null). A multi-line thread has `startLine` below `line` and `originalStartLine` set |

**After a base change** (believed): a thread keeps the merge base it was written against, so its `originalPosition` and `diffHunk` stay those of the diff it was made on, and a line thread whose line is no longer in the diff from the new merge base to the head goes outdated, with `line` and `startLine` null, as a file-level thread does when its file leaves the diff.

Computing `isOutdated`, `line` and `diffHunk` needs the diff at each commit, so it is **derived from git**, not from the event. The twin has the commit contents (see [commits](#commits-on-a-pr)), so it can: a story with a push after a review comment is how the outdated paths are exercised.

**Core fields**

| Concept | GraphQL (`PullRequestReviewThread`, `PullRequestReviewComment`) | REST (`pull-request-review-comment`, `review-comment`) |
| --- | --- | --- |
| Thread | `id`, `isResolved`, `isOutdated`, `isCollapsed`, `path`, `line`, `startLine`, `originalLine`, `originalStartLine`, `diffSide`, `startDiffSide`, `subjectType`, `resolvedBy`, `comments` | **none** |
| Comment IDs | `id`, `databaseId` | `node_id`, `id` |
| Comment text and author | `body`, `author`, `authorAssociation` | `body`, `user`, `author_association` |
| Place | `path`, `line`, `originalLine`, `startLine`, `originalStartLine`, `position`, `originalPosition`, `outdated`, `diffHunk` | `path`, `line`, `original_line`, `start_line`, `original_start_line`, `position`, `original_position`, `diff_hunk` |
| Side, subject | thread's `diffSide`, `subjectType` (`LINE`, `FILE`) | `side`, `start_side` (`LEFT`, `RIGHT`), `subject_type` (`line`, `file`, lower case) |
| Replies | `replyTo { databaseId }` | `in_reply_to_id` |
| Review, commit | `pullRequestReview { databaseId }`, `commit`, `originalCommit` | `pull_request_review_id`, `commit_id`, `original_commit_id` |
| Times | `createdAt`, `updatedAt` | `created_at`, `updated_at` |
| URLs | `url`, `pullRequest` | `url`, `html_url`, `pull_request_url`, `_links` |

A comment's `updatedAt` is its review's `submittedAt` or its last edit. The thread's own ID is `PRRT_...` and exists only in GraphQL, so a consumer that joins REST comments to GraphQL threads does it through `databaseId` and `in_reply_to_id`.

**Endpoints**: GraphQL `PullRequest.reviewThreads(first, after)`, `PullRequestReviewThread.comments(first, after, skip)`, `PullRequestReview.comments`; REST `GET .../pulls/{n}/comments?sort&direction&since` (ascending by ID by default, observed), the repository-wide `GET .../pulls/comments`, `GET .../pulls/comments/{id}`. Thread order and cursors: [below](#pagination-and-ordering).

## Pending reviews, file-level comments and dismissals

From the `review-extras` capture (2026-12-02, [raw captures](raw-captures.md)): sandbox-a #10 by alpha, read on both APIs by alpha and bravo after each step. **Captured**, one run, unless marked believed.

**A pending review** is `review_started` (REST's `POST .../reviews` with no `event`): state `PENDING`, an optional body, inline comments. Only its author sees it:

| Read | Its author (bravo) | Anyone else (alpha) |
| --- | --- | --- |
| REST `pulls/{n}/reviews` | Listed, `PENDING`, with **no `submitted_at` key** (not a null) | Not listed |
| REST `reviews/{id}` | 200 | **404 with a GraphQL error**: `{"type": "NOT_FOUND", "path": ["review"], "message": "Could not resolve to a node with the global id of '<node ID>'.", ...}` and an empty `X-Accepted-OAuth-Scopes`. believed: an ID that is no review gets the plain 404 |
| REST `reviews/{id}/comments` | Its comments | (not read; the review's 404) |
| REST `pulls/{n}/comments` | **Not listed, even for its author** | Not listed |
| GraphQL `reviews` | Listed, `PENDING`, `submittedAt` null, `publishedAt` its creation | Not listed |
| GraphQL `reviewThreads` | Its threads, comments with `publishedAt` null | Not listed |
| GraphQL `latestReviews`, `latestOpinionatedReviews` | **Not listed** | Not listed |
| REST `review_comments`, GraphQL `totalCommentsCount` | Not counted | Not counted (but see below) |
| `updatedAt` | Not bumped | Not bumped |
| `reviewDecision` | No vote | No vote |

**Submitting it** is `review_submitted` naming the review (REST's `POST .../reviews/{id}/events`): its author only, with the verdict and a body that replaces the pending one. The review keeps its ID, `createdAt` and `publishedAt` (when it was started: 04:08:49) and gets `submittedAt` and `updatedAt` (04:09:11). Its comments keep `createdAt` (04:08:49) and take `updatedAt` and `publishedAt` from the submission. The pull request's `updatedAt` moves on the delayed path, as for any review, and `totalCommentsCount` is recounted (it read 2: the comment and the body).

**Deleting it** is `review_deleted` (REST's `DELETE .../reviews/{id}`, 200 with the review, still `PENDING`): its author only, and only a pending one (documented). It and its comments go; nobody else ever saw them, and nothing was bumped.

**A file-level comment** (`subject_type: file`, REST's `POST .../comments` with a path and no line) is a one-comment `COMMENTED` review like any single comment. REST reads it as `subject_type` `file`, `line` and `original_line` 1, `side` `RIGHT`, the start fields null, `position` and `original_position` 1, and `diff_hunk` empty; GraphQL's thread has `subjectType` `FILE`, `line` and `originalLine` 1, and its comment `line` and `originalLine` null. believed: a file-level thread is outdated only when its file leaves the diff. A **multi-line comment** (`start_line` 3 to `line` 5) reads back as sent.

**Placing a comment by position, and ranges across the sides**. How positions are numbered is **observed** when read: the `diffs` capture's comments (062) read `position` 13 on `code.go`'s first hunk, a removed line counted, and 31 in its third hunk, each later `@@` header counted, with `diff_hunk` that hunk up to the line; the other captures read single-hunk added files (`position` equal to the line). Not captured, so **believed** from `pulls/create-review-comment`'s description and the schema: a position on the `LEFT` side or at a `\ No newline` line, placing a comment _by_ position (no capture sends one), and a range across the sides. A comment may be placed by `position` (REST's deprecated field; GraphQL's `DraftPullRequestReviewComment` and `addPullRequestReviewComment`) instead of a line: position 1 is the line below the file's first `@@` header, and every later line of the file's patch counts, each later hunk header and each `\ No newline at end of file` included. An added or context line is the `RIGHT` side's (its new line number), a removed line the `LEFT` side's (its old one); a later header, a `\ No newline` line, or a position outside the diff names no line and is refused (not implemented). The handler turns the position into the line and side it names, so the event is the same comment at a line ([`gitmodel/position.go`](../internal/gitmodel/position.go)); a position that also names a line, range or side is not implemented. A range may start on the other side from its end (`start_side` not `side`; the event's `start_side`, stored only when it differs): its start must come before its end in the diff, by position. The `threads` system follows each end on its own side: a `LEFT` end stays where it is, a `RIGHT` end moves with the code, and the thread is outdated if a `RIGHT` end's line changes. GraphQL's `startSide` defaults to `RIGHT` as the schema says, whatever `side` is, so `side: LEFT` with a `startLine` and no `startSide` is a range across the sides. Not modelled: a renamed file's positions and hunks, which diff the one path ([backlog](../tasks/backlog/review-comment-renamed-files.md)).

**A dismissal** of bravo's `CHANGES_REQUESTED` by admin made it `DISMISSED` on both APIs (`submitted_at` kept, `updatedAt` the dismissal's) and `reviewDecision` null again (no rule on sandbox-a), as [rule 3](#review-decision) says; `latestReviews` listed it `DISMISSED`.

What the twin doesn't copy, declared in the [replay](fidelity.md): REST's `review_comments` counted bravo's pending comment in alpha's read a second after it was made (and not bravo's own at 5 s, nor admin's later pending comment), and lagged admin's file-level comment by a read; the file-level comment's delayed bump was still unseen 10 s after it; after the change request `latestReviews` put the older review first ([review decision](#review-decision)). believed, not captured: one pending review per reviewer per pull request (GitHub's 422), and no other review or reply from them beside it (the same 422); an empty one may be started; a comment may be added to it after it starts, a new thread or a reply to a published comment (`review_comment_drafted`, over GraphQL: REST's comment endpoints can't name it, and the twin believes they answer the same 422 to its author); a pending review can't be edited, nor its comments answered, deleted alone, resolved or reacted to.

### A comment on an earlier commit

**Believed** from `pulls/create-review-comment`'s `commit_id` ("Not using the latest commit SHA may render your comment outdated if a subsequent commit modifies the line you specify") and the schema's `commitOID`; no capture sends one. A review or review comment may name an earlier commit of the pull request: one the head reaches that the merge base doesn't (checked by `prdomain`, so a commit of the base or of no branch is refused). The commit is on the review-level event (`review_submitted`, `review_started`, `review_comment_drafted`: `commit`), never in a comment, and is left out for the head. Its lines and positions are checked against that commit's diff, from the merge base to it, and the review's `commit_id` is the commit sent. Each new thread's `original_commit_sha` is that commit, and the `threads` system places it at once, as after a push: a line the later commits didn't change follows the code (`commit_id` the head, `line` and `position` the head's, `original_line` and `original_position` the commit's), and a changed one is outdated (`line` null, `position` 1, `commit_id` the commit sent). Not modelled, refused before anything is appended: a commit that isn't one of the pull request's (believed: 422 "commit_id is not part of the pull request"), a reply on a commit other than the head (does the reply take the thread's commit or the one sent?), submitting a pending review of an earlier commit (does its `commit_id` move to the head?), and a comment that names no commit of its own drafted into such a review (whose commit is it on?). The [capture card](../tasks/backlog/review-comment-position-captures.md) lists what to record.

## Reactions

An emoji from one actor on a PR, an issue comment, a review or a review comment. There are eight contents: `THUMBS_UP`, `THUMBS_DOWN`, `LAUGH`, `HOORAY`, `CONFUSED`, `HEART`, `ROCKET`, `EYES`; REST says `+1`, `-1`, `laugh`, `hooray`, `confused`, `heart`, `rocket`, `eyes`.

**Causes.** `reaction_added` (subject, content) by anyone who can read the repo, and `reaction_removed`. One reaction per (actor, subject, content); adding it again changes nothing (believed: REST answers 200 for an existing one and 201 for a new one). The actor is the user, bots can react (believed).

**Derived state.** The counts per content, the total, and `viewerHasReacted`. **A reaction does not bump `updatedAt` of the PR, the comment or anything else** (observed; see [updatedAt](#updatedat)).

| Concept | GraphQL | REST |
| --- | --- | --- |
| The reaction | `Reaction { id, databaseId, content, createdAt, user }` | `reaction { id, node_id, content, created_at, user }` |
| Counts | `reactionGroups { content, createdAt, reactors { totalCount }, users { totalCount } }`: **all eight contents are always present** (observed), `createdAt` null when empty, else when the first or latest reaction was made (unsettled) | `reactions` on the PR, comment or review comment: `{ url, total_count, +1, -1, laugh, hooray, confused, heart, rocket, eyes }`, all keys always present (observed) |
| Listing | `reactions(first, after, content, orderBy)` on each reactable, `ReactionConnection { totalCount, viewerHasReacted }`; `orderBy` field `CREATED_AT` | `GET .../issues/{n}/reactions` (the PR), `.../issues/comments/{id}/reactions`, `.../pulls/comments/{id}/reactions`, each with `content` and no sort. **None for a review** |
| Cursors | `[databaseId]` (observed) | offsets |

`user` is a `User` on both sides. A bot's reaction has no representation in `Reaction.user` (believed; `reactors` is the union that can hold a `Bot`).

## authorAssociation

How a PR's, comment's or review's author relates to the **repository**, as a string: `OWNER`, `MEMBER`, `COLLABORATOR`, `CONTRIBUTOR`, `FIRST_TIME_CONTRIBUTOR`, `FIRST_TIMER`, `MANNEQUIN`, `NONE` (the same on both APIs, observed). Docs: owner of the repository; member of the owning organisation; invited collaborator; has previously committed to the repository; first PR to this repository; first commit on GitHub; placeholder for an unclaimed user; none.

**Rule (believed), first match wins**, built on [the organisation domain](domain.md#repository-permissions):

1. `OWNER`: the account owns the repository (a user-owned repo). **Whether an organisation's owners read `OWNER` or `MEMBER` on its repositories is open**; the sample shows `MEMBER` for an organisation's staff, not for a known owner.
2. `MEMBER`: the author has an active membership of the organisation that owns the repo **that the viewer can see**: public, the viewer's own, or the viewer is a member too, as in [membership](domain.md#membership). Otherwise the next rule decides: an anonymous viewer read `COLLABORATOR` for `alpha`, a concealed member with a direct grant (observed 2026-12-01, `captures/20261201T083900Z-limits`).
3. `COLLABORATOR`: the author holds a direct collaborator grant on the repository and is not a member.
4. `CONTRIBUTOR`: the author has commits in the repository's history (believed: merged to the default branch; observed: two commenters on one `kubernetes` PR read `NONE` and `CONTRIBUTOR`).
5. `FIRST_TIME_CONTRIBUTOR`: the author has opened a PR here before, with no merged commit (believed); `FIRST_TIMER` has no commits anywhere on GitHub and is unreachable with our accounts.
6. `NONE`.

An App's bot reads `CONTRIBUTOR` or `NONE`: the sample's Copilot reviewer was `CONTRIBUTOR` on a PR (observed). **Is it live or fixed at the time?** GitHub is believed to compute it on read, so a comment's association changes when its author joins the org or a grant is removed. The twin computes on read from the same permission rows as [`repo_permissions`](projection.md), never stores it. A member removed from an org who keeps a direct grant becomes `COLLABORATOR` (see [membership](domain.md#membership)). The viewer changes it only through rule 2 (observed for an anonymous viewer; believed for a signed-in non-member). Test-org coverage: `admin` (owner), `alpha`, `bravo` (members, with write or base read), `charlie` (non-member: `NONE` or `FIRST_TIME_CONTRIBUTOR`), the bot; `COLLABORATOR` needs `charlie` granted on `private-collab`, and `CONTRIBUTOR` a person who is no member with a merged commit, which `bravo` removed from the org can be.

## updatedAt

The rules that matter most: a sync windows on the PR's `updatedAt`, so a missed bump loses data. `updatedAt` is **the time of the last event of the kinds below**, a whole second in UTC, never later than the clock and never earlier than `createdAt`. The twin's copy of this table is each feature's `Bumps` ([projection.md](projection.md#updatedat-bump-rules)): one entry per event type, carrying the status and the row it comes from, and a `Delayed` flag on the rows marked delayed below, which bump at once unless the `updated_at_delay` [consistency setting](consistency.md) is on.

**Captured on the test org, 2026-11-29** ([raw captures](raw-captures.md#what-the-captures-show)): each cause was isolated on one PR and the PR read before and after. "At once" means the new `updatedAt` was readable in the first read after the write (within a second or two). **"Delayed"** means `updatedAt` takes the event's time, but the new value only becomes readable about 10 s later, on both APIs at the same time, and **a delayed bump that arrives while another is still pending is dropped**: the PR keeps the earlier time (reviews at 03:59:06 and :10 left `updatedAt` at :06). "No" means unchanged 30 s later (14 s or more for the rows marked so). Captured, one run each: stronger than the sample below, not yet known.

| Cause | Bumps the PR's `updatedAt` | Status |
| --- | --- | --- |
| `pr_opened` | Sets it to `createdAt` | **Captured** |
| `pr_edited` (title, body) | Yes, at once | **Captured**. Base change not captured |
| `pr_closed`, `pr_reopened`, `pr_merged` | Yes, at once | **Captured** (squash merge); also observed in the sample |
| `pr_ready_for_review`, `pr_converted_to_draft` | Yes, at once | **Captured** |
| `auto_merge_enabled`, `auto_merge_disabled` | Yes, at once | Believed, as the timeline's other events |
| `pr_enqueued`, `pr_dequeued`, `merge_group_refused`, `merge_group_timed_out` | No | Believed ([merge queue](merge-queue.md#graphql)) |
| `merge_group_merged` | Yes, at once, each pull request it lands | Believed, as `pr_merged` |
| Whatever has its base take in its head ([merged another way](#merged-another-way)) | Yes, at once | Believed, as `pr_merged` |
| `issue_labeled`, `issue_unlabeled`, `issue_milestoned`, `issue_demilestoned`, `pr_review_requested`, `pr_review_request_removed`, `issue_locked`, `issue_unlocked` | Yes, at once | **Captured**, each on its own |
| `issue_assigned`, `issue_unassigned` | Yes, at once, **when the assignment leaves one assignee, or the removal none**: a second assignee, and taking one of two off, bump nothing | **Captured** for one assignee added and taken off (`pr-bumps`); the other two on plain issues in `issues-rest` ([issues](domain-issues.md#updatedat)), believed as a rule about the count |
| A label on the PR **renamed** in the repository | **No** (14 s) | **Captured** |
| A label on the PR **deleted** from the repository | Yes, delayed | **Captured** |
| `commits_pushed` to the head | Yes, when the push reaches the PR, not at the commits' dates: a second or two after the push, readable 2 s after it with the head and commits (`push_visibility_delay`, [consistency](consistency.md#the-push-lag-captured)) | **Captured**: a contents-API commit, and a fast-forward ref update to a commit dated 2021 |
| A force push | Yes, the same: a second after the push | **Captured** (a commit dated 2020) |
| Push to the base branch | No (captured) | merge-gate: `updatedAt` stayed through two base moves, which changed `mergeable` and the test merge |
| A merge into a branch that is another open PR's head | That PR, at the merge's time | Believed: a merge is a push to its base, and a push bumps the PRs it is the head of |
| `issue_comment_posted` | Yes, at once, on an open, closed or merged PR | **Captured**, including after the merge; also observed in the sample |
| `issue_comment_edited`, `issue_comment_deleted` | Yes, at once | **Captured** |
| `review_submitted` (any state, with or without a body or comments) | Yes, **delayed** | **Captured**: `COMMENTED` with inline comments, `APPROVED` with no body, `CHANGES_REQUESTED`, and a pending review submitted (2026-12-02) |
| `review_started`, `review_deleted` (a pending review); `review_comment_drafted` (believed, as `review_started`) | **No** | **Captured** (2026-12-02: 12 s and 13 s) |
| A reply in a thread (a `COMMENTED` review with one comment) | Yes, delayed | **Captured** |
| A review's body edited | Yes, delayed | **Captured** |
| `review_dismissed` | Yes, delayed; the review's own `updatedAt` becomes the dismissal's time | **Captured** (the review at once, the PR delayed) |
| Stale approvals dismissed by a push | The push's own bump; the dismissed reviews' `updatedAt` become the push's time | **Captured** |
| `review_thread_resolved`, `review_thread_unresolved` | **No** | **Captured** (resolve 30 s; unresolve 14 s) |
| `review_comment_edited` | **No** | **Captured** (30 s) |
| `review_comment_deleted` | Yes, delayed | **Captured** (a reply deleted) |
| `head_ref_deleted` | Yes, at once; and each pull request it [retargets](#retargets) | **Captured**; the retargeted ones believed, as a base change |
| `branch_renamed` | Each open pull request based on the branch, at once ([retargets](#retargets)); not those whose head it is | Believed |
| `reaction_added`, `reaction_removed` on the PR, an issue comment, a review comment or a review | **No**, and not the comment's own `updatedAt` either | **Captured** for all four (the review by GraphQL `addReaction`), adding, adding again and removing; also observed in the sample |
| `pr_file_viewed`, `pr_file_unviewed` | No | Believed: it is the reader's own state |
| A branch protection change (required approvals, dismiss stale reviews) | **No** | **Captured** |
| A cross-reference from another issue or PR (a mention elsewhere) | No | **Observed**: `CrossReferencedEvent`s dated up to two days after PR 15100's `updatedAt`, and 417 timeline items after `updatedAt` in the bulk read |
| Comment or review on another PR, a check run or status | No | Believed ([checks](domain-checks.md#updatedat)) |

**The delayed path loses bumps.** Because a pending delayed bump swallows the next one, a PR can end with an `updatedAt` older than its newest review. A sync that windows on `updatedAt` can miss that review: say it reads at :08, before the :06 bump is visible, and next reads from :08 onward; `updatedAt` then reads :06, so the PR is never fetched again. For the twin this is an inconsistency of the "consistent by default, inconsistent on request" kind ([AGENTS.md](../AGENTS.md)): by default every bump is at once and none is dropped, and the `updated_at_delay` [consistency setting](consistency.md) turns on the delay and the coalescing. The rows that say **No** are not inconsistencies: the twin must not bump for them in either mode.

`reviewDecision` is not delayed: it changed in the first read after each review, while `updatedAt` waited. The rows still marked believed or observed are questions for the next capture, grouped [below](#open-questions).

Children have their own `updatedAt` and each is a **separate** rule, in the same table: a comment's is its last edit (not its reactions, observed; an edit captured on both kinds), a review's and its comments' are the submission (observed to within a second), and a dismissal moves the review's to the dismissal's time (captured), a label's and a milestone's their last change (a label's rename captured as not bumping its PRs; its own believed). A review's body edit also moves the review's (captured). A child's bump is not required to bump the PR's, and the table above is the PR's. Ties are normal: many events in one second give the same `updatedAt`, and ordering falls to the ID ([pagination](#pagination-and-ordering)).

## Mergeability

Whether the PR can merge now. Computed in the tick, **read as unknown until a delay has passed** ([AGENTS.md](../AGENTS.md)). The twin makes GitHub's test merge itself (`prproj/mergeable.go`, `gitmodel.Store.TestMergeCommit`).

| Field | GraphQL | REST |
| --- | --- | --- |
| Conflicts | `mergeable`: `MERGEABLE`, `CONFLICTING`, `UNKNOWN` | `mergeable`: `true`, `false`, `null` (single GET only) |
| State | `mergeStateStatus`: `CLEAN`, `DIRTY`, `BLOCKED`, `BEHIND`, `UNSTABLE`, `HAS_HOOKS`, `DRAFT` (deprecated), `UNKNOWN` | `mergeable_state`: the same lower-case (single GET only) |
| Test merge | `potentialMergeCommit` | `merge_commit_sha` (`2022-11-28` only), before the PR is merged |

**Rules**

- **The test merge.** GitHub merges the head into the base branch's tip in the background (`refs/pull/N/merge`) and reads mergeability from it. **The twin** does the same with git's three-way merge against the merge base (`gitmodel.MergeTrees`: whole-file rules, then xdiff's line merge, checked against `git merge-file` on 600 random cases): a conflict is `CONFLICTING`, `false`, `DIRTY`, with no test merge; otherwise the merge commit has parents base and head, the merged tree and the message `Merge <head> into <base>`. While the pull request is open, the commit `merge_commit_sha` shows is served at `refs/pull/N/merge` in clones and the refs APIs, and readable by SHA (believed; [git](git.md#repositories)). **Captured** (merge-gate, 2026-12-02): a file both sides added differently conflicts, and stays conflicting after a head push that still differs.
- **Its SHA is the twin's own.** GitHub's test merge `fbe3cc3` hashes from none of the unsigned candidates tried (the head's tree, parents base and head, the author or GitHub as author and committer, several time zones, ±60 s of the open), so it is believed signed or made from inputs the API doesn't show. The twin's SHA is a real merge commit of the same parents and tree, stable for the same inputs; the replay binds SHAs one to one, so it matches as long as GitHub's changes when the twin's does.
- **When it is made again.** An open, a reopen, a new base, a push to the head branch or a merge into it, and a push to the base branch or a merge into it (**captured** for a base move: merge-gate 049 to 052, a new SHA). `base.sha` and `baseRefOid` don't move with the base: they are the base's tip when the PR was opened (**captured**: merge-gate, merge-ok, pr-orders), and the twin takes the tip again on a reopen or a new base (believed).
- **Unknown first.** After each, `mergeable` is `null`/`UNKNOWN` until the test merge finishes. **Captured**: REST read `null`, `unknown` about 2 s after opening, a push and a reopen, and `true` from about 4 s on; GraphQL read `UNKNOWN` for a few seconds after a push, and about 2 s after a base move (merge-gate 050, 081). The twin hides it until the event's time plus the `mergeable_delay` [consistency setting](consistency.md), or `mergeable_push_delay` after a head or base move, from when the push reaches the pull request (`push_visibility_delay`; all 0 by default). The lab world uses 3, 1 and 2. While hidden, `mergeStateStatus` is `UNKNOWN` and `potentialMergeCommit` null, and REST's `merge_commit_sha` is the test merge readable before: null after an open, the old SHA after a base move (**captured**: merge-gate 051 and 082).
- **A known conflict survives a head push that doesn't fix it.** REST read `false`, `dirty` after the head push in merge-gate (125 on), with GraphQL `UNKNOWN` for one read (124) as the push arrived. The twin hides it for `mergeable_push_delay` like any other push, which is that one read with the lab's 1 s. Whether a read triggers the computation is [open](#open-questions).
- **A merged PR is always unknown** (observed on both APIs: `UNKNOWN` and `null`, `mergeable_state` `unknown`; PR 15100, merge-ok).
- **A closed PR keeps its last value** (observed: `cli/cli#15180` closed unmerged reads `true` and `blocked`; old closed PRs read `CONFLICTING` and `DIRTY`; merge-gate's close reads `false`, `dirty`).
- **`mergeStateStatus`** and REST's `mergeable_state` (**captured** in pr-bumps, review-decision and merge-gate: `CLEAN` where there is no rule, `BLOCKED` where reviews are required and missing, `DIRTY` on a conflict whatever the reviews, `UNKNOWN` while hidden and when merged; REST the same in lower case). Believed beyond that: `BEHIND` (strict up-to-date rule, base ahead), `UNSTABLE` (failing non-required check). A draft PR is `BLOCKED` in one sample, `CLEAN` without a rule in the lab. **The twin** (`prproj.Pull.MergeState`): `UNKNOWN` while `mergeable` is, `DIRTY` for a conflict, `BLOCKED` under a rule requiring approvals unless `reviewDecision` is `APPROVED` (`UNKNOWN` where that turns on [an App's verdict whose effect isn't known](app-writers.md#who-a-verdict-counts-for)), or while a review thread is unresolved where [the base's rule asks](domain-branch-protection.md#what-a-rule-does-to-a-merge), or a context the base's checks rule requires hasn't passed on the head; `BEHIND` under a strict checks rule while the head doesn't contain the base's tip; `UNSTABLE` while a report the rule doesn't require isn't passing (pending or failing); else `CLEAN`. The checks states are believed ([the merge gate](checks.md#the-merge-gate)); `HAS_HOOKS` needs pre-receive hooks the twin doesn't model.
- **`rebaseable`** and GraphQL's `canBeRebased`: the test rebase, made in the tick with the test merge (`prproj` `testRebase`, `gitmodel.Store.TestRebase`): each of the pull request's commits replayed onto the base by the three-way merge in order; false if one conflicts or the result isn't the test merge's tree (an "unsafe" rebase), or if the merge conflicts (**believed**, from GitHub's docs on rebase and merge; **captured**: false with a conflict, true for clean pull requests). **Captured** too (merge-gate 049 to 076): after a push to the base it reads false although `mergeable` is true and nothing conflicts; the twin says false after a base move until the head moves or the pull request is reopened or retargeted (why GitHub does isn't known). It is null while `mergeable` is (hidden, and once merged), and false a moment after a close, the close's own answer keeping the old value (pr-bumps 367 and 368, review-decision 129 and 130, forks 045 and 047). `canBeRebased` is false where REST says null (believed). A rebase merge that can't rebase is refused: REST 405 "This branch can't be rebased", GraphQL `UNPROCESSABLE` (believed).

**Merging** (`pr_merged`, `prdomain/merge.go`). Refused as GitHub refuses `PUT /pulls/{n}/merge`, in its order (**captured**, merge-gate): a `merge_method` that isn't one of the three (422 `Invalid request.\n\n<m> is not a member of ["merge", "squash", "rebase"].`), a PR that isn't open or is a draft, a `sha` that isn't the head (409 `Head branch was modified. Review and try the merge again.`), a conflict, for an admin too (405 `Pull Request has merge conflicts`), for a rebase merge one that can't rebase (405 `This branch can't be rebased`, believed), and the base's review rule unless `reviewDecision` is `APPROVED` (405 `At least 1 approving review is required by reviewers with write access.`), which the author doesn't get past; then an unresolved thread under a rule that requires [conversations resolved](domain-branch-protection.md#what-a-rule-does-to-a-merge) (believed); then the base's checks rule (believed: 405 `Required status check "build" is expected.`, `... is in progress.` or `... has failed.`, then `Head branch is not up to date with the base branch` under a strict rule; [the merge gate](checks.md#the-merge-gate)). Admins and others get past those as [who gets past](domain-branch-protection.md#who-gets-past) says. `prdomain.MergeRefusal` maps the refusals to these answers. `GET /pulls/{n}/merge` is 204 once merged, else 404 (captured). The commits a merge makes are in [pull-request-events.md](pull-request-events.md).

## Auto-merge

Someone with write asks for a pull request to be merged as soon as its base branch's [rule](domain-branch-protection.md#what-a-rule-does-to-a-merge) allows it, and GitHub makes that merge, as them. Nothing here is captured: all of it is **believed**, from GitHub's docs and what public pull requests and issues show, or **inferred** where it says so.

| Event | Actor needs | Effect |
| --- | --- | --- |
| `auto_merge_enabled` (method, commit title and message) | Write [A1] | `autoMergeRequest`, REST `auto_merge` |
| `auto_merge_disabled` | The author, or write [A1] | Neither |
| `pr_merged` with `auto` | Made by the twin, for the enabler | The merge, as any other |

Where the base has a merge queue, auto-merge [adds to the queue instead](merge-queue.md#getting-in-and-out): that says what differs from here.

**Enabling** is decided in this order (`pullwrite.EnableAutoMerge`, and `AutoMergeEnabled` in the domain). A refusal is GraphQL's `UNPROCESSABLE`:

| Case | Answer | Source |
| --- | --- | --- |
| The repository's Allow auto-merge is off | `Auto merge is not allowed for this repository` | [A2] |
| Enabled already | Succeeds and changes nothing | [A3]; by someone else, or with another method: inferred |
| The base branch has no rule | `Pull request Protected branch rules not configured for this branch` | [A4] |
| The base's rule names who may push, and not them | `Pull request User is not authorized for this protected branch` | [A5] |
| A merge commit, where merge commits are off | `Merge method merge commits are not allowed on this repository` | [A6] |
| `CLEAN` | `Pull request Pull request is in clean status` | [A7] |
| `UNSTABLE` | `Pull request Pull request is in unstable status` | [A8] |
| `BLOCKED`, `BEHIND` | Enabled | [A1], [A9] |

The title and the message are null unless they were given [A10], and then the merge has those it would have had by hand at that moment.

**The merge.** The twin appends it itself ([how, and why once](event-log.md#an-event-the-twin-makes)), in the tick of the event that removed the last thing holding it: a review, a status or check run, a thread resolved, a push, a rule changed or deleted.

- It is by the enabler: `mergedBy`, the `MergedEvent`'s actor and the squash's author [A11]. Their rights are asked at that moment. If they have lost write it waits (inferred).
- It waits for **every** requirement ("when all merge requirements are met" [A1]): an admin's or a bypasser's enabling skips nothing. Only the list of who may push is asked of the enabler.
- Several that one event frees are merged in the order they were enabled, each only if the ones before it leave it mergeable (twin).
- Where merged heads are deleted, the head goes right after it, by the enabler, as after a merge by hand. If the domain refuses the deletion then, the branch stays (twin).
- A pull request that comes to conflict keeps auto-merge, and waits [A12]. So does one held by something the twin can't decide.
- The request stays on the merged pull request [A13], with nothing left to disable.
- A rule deleted, or a base changed by someone with write to a branch without one, leaves nothing to wait for, so it merges at once (inferred).

**What disables it**, as an effect of the event: `autoMergeEnded` in the domain, `runAutoMerge` in the projection. The timeline's `AutoMergeDisabledEvent` has the reason. When nobody asked for it, its actor and `disabler` are the enabler [A14].

| Cause | `reason` | `reasonCode` | Source |
| --- | --- | --- | --- |
| `auto_merge_disabled` | `Manually disabled by user` | `manually_disabled` | [A14] |
| A push to the head by someone who can't write to the base repository | `Head branch was pushed to by a user without write access` | not implemented | [A1], [A15] |
| `pr_closed`. Reopening doesn't bring it back | `Pull request was closed` | `closed` | [A14], [A16] |
| `pr_converted_to_draft` | `Pull request was converted to draft` | not implemented | [A17] |

A push by someone with write leaves it on [A1], and so does a new base by someone with write.

**Timeline.** Enabling is `AutoMergeEnabledEvent`, `AutoSquashEnabledEvent` or `AutoRebaseEnabledEvent` by its method [A18]; REST has `auto_merge_enabled`, `auto_squash_enabled`, `auto_rebase_enabled` and `auto_merge_disabled`, with nothing of their own.

**Refused by name**, before anything is appended (questions P25 to P30 [below](#open-questions)): enabling without write, on a draft, on one that is closed, conflicts or whose merge state is `UNKNOWN`; a squash or a rebase the repository doesn't allow, a rebase that can't be made, and a merge commit where the rule asks for a linear history; an `expectedHeadOid` that isn't the head, `authorEmail` and `includeStack`; a head branch that is gone, or that deleting on merge has no known answer for; disabling where there is none, or without write on someone else's; any of it by an App; a new base by someone without write; and turning off Allow auto-merge, or the method asked for, under a pull request that waits.

**Sources**, read 2026-12-24:

- [A1] [Automatically merging a pull request](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/automatically-merging-a-pull-request)
- [A2] [Managing auto-merge for pull requests in your repository](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-auto-merge-for-pull-requests-in-your-repository); the words are those `gh` users quote
- [A3] [stickleprojects/claude-sdlc#386](https://github.com/stickleprojects/claude-sdlc/issues/386)
- [A4] [Unifinity-Software/messagebus-client#132](https://github.com/Unifinity-Software/messagebus-client/issues/132), [community 129063](https://github.com/orgs/community/discussions/129063)
- [A5] [community 67124](https://github.com/orgs/community/discussions/67124)
- [A6] [community 190610](https://github.com/orgs/community/discussions/190610), [gitbutlerapp/gitbutler#17178](https://github.com/gitbutlerapp/gitbutler/pull/17178)
- [A7] [community 53088](https://github.com/orgs/community/discussions/53088), [jnewland/.github#78](https://github.com/jnewland/.github/pull/78)
- [A8] [peter-evans/enable-pull-request-automerge#355](https://github.com/peter-evans/enable-pull-request-automerge/issues/355)
- [A9] [QwenLM/qwen-code#21541](https://github.com/QwenLM/qwen-code/pull/21541)
- [A10] [autoteam-ai/autoteam#100](https://github.com/autoteam-ai/autoteam/pull/100), [pablontiv/a4s#294](https://github.com/pablontiv/a4s/issues/294), [github/rest-api-description#2491](https://github.com/github/rest-api-description/issues/2491)
- [A11] [joshuafolkken/kit#3914](https://github.com/joshuafolkken/kit/pull/3914), [tonypine/symphony#131](https://github.com/tonypine/symphony/pull/131)
- [A12] [tonypine/symphony#131](https://github.com/tonypine/symphony/pull/131); a blog post says a conflict disables it (P27)
- [A13] [stephenhoward/pavillion#1294](https://github.com/stephenhoward/pavillion/pull/1294)
- [A14] [sjawhar/legion#2020](https://github.com/sjawhar/legion/pull/2020), [joshuafolkken/kit#4148](https://github.com/joshuafolkken/kit/issues/4148)
- [A15] [GitHub's changelog, 2021-03-22](https://github.blog/changelog/2021-03-22-updated-pull-request-auto-merge-behavior-for-users-without-write-access/); [carbon-lang#4317](https://github.com/carbon-language/carbon-lang/pull/4317), [bevy#11777](https://github.com/bevyengine/bevy/pull/11777), [renovate#30540](https://github.com/renovatebot/renovate/pull/30540). The changelog excepts updating the branch from its base, which the twin refuses for a fork's head
- [A16] [AntelopeJS/.github#207](https://github.com/AntelopeJS/.github/pull/207)
- [A17] [objectstack-ai/objectstack#4745](https://github.com/objectstack-ai/objectstack/pull/4745), [devantler-tech/monorepo#3904](https://github.com/devantler-tech/monorepo/pull/3904)
- [A18] [community 61192](https://github.com/orgs/community/discussions/61192), [maputnik#2396](https://github.com/maplibre/maputnik/pull/2396), and the schema

## Visibility

A PR, its comments, reviews, threads, reactions, files and commits are visible to a viewer exactly when **the base repository is** ([effective permission](domain.md#repository-permissions)). There is no per-PR visibility (not drafts, not locked conversations, not minimised comments), except **a [pending review](#pending-reviews-file-level-comments-and-dismissals), visible only to its author**. Hidden and missing are the same answer (observed for the repo, below for the PR).

Conventions, as the [organisation matrix](domain.md#visibility-matrix): a hidden or missing thing is **404 on REST** and **`null` with `NOT_FOUND` on GraphQL**; a 403 means the thing exists and the viewer may not ask. Observed 2026-11-29 where marked; everything else is believed.

| Read | Owner | Member | Outside collab. | Non-member | Anonymous (REST) | App, permitted | App, not permitted |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET .../pulls` and `/pulls/{n}`, public repo | 200 | 200 | 200 | 200 (observed, any signed-in user) | 200 (observed) | 200 | 200 (?) |
| `GET .../pulls`, private repo | 200 | 200 (base read; observed: `[]` for `alpha` on `private-sandbox`) | 200 if granted, else 404 | **404**, with `documentation_url` for the operation (observed: `list-pull-requests`, and `list-repository-issues` for `.../issues`; `charlie`) | 404 | 200 | 404 (?) or 403 |
| `GET .../pulls/{n}`, a number that is an issue or doesn't exist | 404 | 404 | 404 | 404, the same body as a hidden PR (observed on a public repo: "Not Found" with the operation's URL) | 404 | 404 | 404 |
| GraphQL `repository.pullRequest(number:)`, a hidden repo | PR | PR | PR if granted, else `repository: null` + `NOT_FOUND` | `repository: null` + `NOT_FOUND` | 403 | PR | `repository: null` (?) |
| GraphQL `pullRequest`, a missing number | `null` + `NOT_FOUND`, "Could not resolve to a PullRequest with the number of N." (observed) | same | same | same | 403 | same | same |
| GraphQL `node(id: PR_...)` of a hidden PR | the PR | the PR | the PR if granted, else `NOT_FOUND` "Could not resolve to a node with the global id of '...'." | `NOT_FOUND` (believed) | 403 | the PR | `NOT_FOUND` (?) |
| `GET .../issues/comments/{id}`, `.../pulls/comments/{id}`, a comment in a hidden repo | 200 | 200 | granted, else 404 | 404 | 404 | 200 | 404 (?) |
| `GET .../pulls/{n}/reviews`, `/comments`, `/commits`, `/files` on a PR the viewer can see | 200 | 200 | 200 | 200 | 200 | 200 | 200 |
| `reviewDecision`, `mergeable`, `authorAssociation` | the value | the value | the value | the value; `authorAssociation` hides a concealed membership (believed) | REST: no `reviewDecision`; `authorAssociation` hides a concealed membership (observed: `COLLABORATOR`) | the value | the value |

The author of a PR in a private repository can lose access (removed from the org) and the PR stays, with their `authorAssociation` changing under the [rule](#authorassociation); an author who is a deleted user reads as null (GraphQL) or `ghost` (REST): not modelled. REST reads need the repository's permission and the **same status as the repository read**: the PR routes add no 403 of their own (believed), apart from the write-only ones.

## Pagination and ordering

The organisation domain's [pagination](domain.md#pagination) rules apply unchanged: page size at most 100 on every connection (nested too: **the caps are per connection**), `first` or `last` required for `edges`, `nodes`, `pageInfo`, REST `per_page` default 30 and capped at 100, `Link` rels in the order `prev`, `next`, `last`, `first`. The PR connections add these, **observed 2026-11-29**:

| Connection | Order (no argument) | GraphQL cursor |
| --- | --- | --- |
| `Repository.pullRequests` | Oldest first, by database ID | `[id]`; with `orderBy` `CREATED_AT` or `UPDATED_AT`, `[timestamp, id]`; with `COMMENTS`, `[null, id]`, after which the page is empty (captured) |
| `PullRequest.comments` | Ascending ID | `[databaseId]` |
| `PullRequest.reviews` | By `submittedAt`, then `createdAt`, then ID | `[submittedAt, createdAt, id]` |
| `PullRequest.reviewThreads` | By the root comment's `createdAt`, then the thread ID | `[createdAt, threadID]` |
| `PullRequestReviewThread.comments`, `PullRequestReview.comments` | By `createdAt`, then ID | `[createdAt, databaseId]` |
| `PullRequest.reactions` | Ascending ID | `[databaseId]` |
| `PullRequest.files`, `commits`, `labels` | Path order; commit order; label creation | **A position, not a key**: the base64 of `"1"`, `"2"` |

So a cursor on `files`, `commits` and `labels` is an offset and behaves like REST's `page`: a commit pushed between pages shifts the next page, while the keyed connections do not. That is the behaviour a sync under change meets, and the twin copies it. The wire format of the keyed cursors is that of the organisation domain (`cursor:v2:` and a MessagePack array, in URL-safe base64).

REST: `GET .../pulls` with `sort=created` (default) newest first, `sort=updated` oldest first unless `direction=desc` (see above); reviews, commits, files, issue comments and review comments are ascending by ID or order. The `Link` URLs use `/repositories/{id}/...` and keep the request's query in order, for every PR route (observed: `pulls`, `pulls/{n}/comments`, `/reviews`, `/commits`, `/files`, `issues/{n}/comments`, `pulls/comments`, `issues/comments`), so each has an alias route. The repository-wide `issues/comments` has a deep-page cap at row 30000 (captured on `cli/cli`, 2026-12-02: [REST pull requests](rest-pull-requests.md#sorts-and-the-deep-page-cap)); `pulls` has none. Each list's parameter rules, and the 404 for an ID under the wrong pull request or repository, are in [REST pull requests](rest-pull-requests.md#query-parameters).

**Ties and a lagging sort key (captured 2026-11-29, `ties`).** Three PRs bumped by comments in the same second, and five comments posted in one second:

- **Ties break by ID in the sort's direction**: `sort=updated&direction=desc` and `orderBy: {field: UPDATED_AT, direction: DESC}` gave #5, #4, #3; `ASC` gave #3, #4, #5. One per page (`per_page=1`, `first: 1` with `after`) walked the same order with no gap or repeat. Same-second comments came back by ascending ID on both APIs (IDs follow arrival, not the order the requests were sent), and pages of two split them by ID.
- **Not on the repository-wide comment lists (captured 2026-11-29, `edges`).** `GET /repos/{o}/{r}/issues/comments` sorted by `created` or `updated` returned same-second comments in no ID order, not reversed by `direction`, and differently from one second to the next. The twin breaks those ties by ID too (a declared divergence in the [fidelity replay](fidelity.md)); a consumer can't rely on any tie order there. The same capture showed REST pages are offsets (a delete on page 1 skips an item; an edit under `sort=updated` skips one and repeats the edited one) and GraphQL cursors keysets (no gap), as the twin does; see [raw captures](raw-captures.md).
- **The sort key lags the PR's `updatedAt`.** Read a few seconds after the bump, GraphQL `DESC` put #5 last, its cursor holding `2026-11-29T04:01:34Z` (its creation time) while its `updatedAt` read `04:01:39`; REST `direction=asc` put #5 first for the same reason. A few seconds later both agreed with `updatedAt`. So a list ordered by `updated` is briefly ordered by a stale value, and the cursor carries the stale value. This is the "search lagging writes" inconsistency of [AGENTS.md](../AGENTS.md): the twin orders by the true `updatedAt` by default, and `updated_at_delay` sorts on the stale value for the delay ([consistency](consistency.md)). This partial lag (only #5) is not reproduced: no deterministic rule picks which PR lags.

## The timeline

`PullRequest.timelineItems` (`resolver_pull_timeline.go`) and REST's `issues/list-events-for-timeline` on a pull request (`service_issue_events.go`) serve one list, `prproj.Reader.IssueTimelineItems`: the [issue timeline](domain-issues.md#the-timeline-over-graphql) (the `issue_events` rows and the issue comments) with the pull request's reviews, review threads and commits merged in. Every item has a key in one order, so a GraphQL cursor is keyed (`cursor:v2:`) and REST pages by offset over the same order.

| Item | Key: where it sits | Evidence |
| --- | --- | --- |
| An event | its cause's sequence and its place among the cause's events (`ids.EventID`) | the issue timeline's (captured) |
| A comment | its ID, scaled into the event keys | captured |
| A submitted review | the sequence of the cause that submitted it, before that cause's events | believed |
| The viewer's own pending review (its author's alone) | the sequence of the cause that started it | believed |
| A review thread (`PullRequestReviewThread`, REST `line-commented`) | its root comment's review's key, then after it in the root comments' order (created, then ID), before the cause's events; a pending thread only for its author | believed |
| A commit | the sequence of the push (or opening) that first brought it into the pull request, after that cause's events, so a force push's event comes before the commits it brought | believed |

Only the pull request's current commits are listed (a force push takes the replaced ones out, as `commits` does), and only once its push is visible ([consistency](consistency.md)).

**Events.** The projection writes them as it applies each cause (`apply_issue_events.go`, `apply_pull_timeline.go`), never from the log:

| Event | Cause | Evidence |
| --- | --- | --- |
| `merged`, `closed` | `pr_merged` | captured |
| `review_requested`, `review_request_removed` (a user, bot or team) | `pr_review_requested`, `pr_review_request_removed`; a [code owner](domain-branch-protection.md#codeowners)'s request, whatever brings them in | believed |
| `review_dismissed` (the previous state, the message, the review) | `review_dismissed` | believed |
| `ready_for_review`, `convert_to_draft` | `pr_ready_for_review`, `pr_converted_to_draft` | believed |
| `head_ref_deleted` | `head_ref_deleted` | believed |
| `auto_merge_enabled`, `auto_squash_enabled`, `auto_rebase_enabled`, `auto_merge_disabled` | `auto_merge_enabled` by its method; `auto_merge_disabled`, or [what else ends it](#auto-merge) | believed: public timelines |
| `added_to_merge_queue`, `removed_from_merge_queue` | `pr_enqueued`; `pr_dequeued`, or [what else takes it out](merge-queue.md#what-takes-an-entry-out) | believed: public timelines |
| `base_ref_changed` (previous and current names) | `pr_edited` with a new base | believed: no capture |
| `automatic_base_change_succeeded` (old and new base names; actor: the deleter) on each open pull request based on the branch | `head_ref_deleted` of a merged pull request ([retargets](#retargets)) | believed: no capture |
| `base_ref_changed` (old and new names; actor: the renamer) on each open pull request based on the branch | `branch_renamed` ([retargets](#retargets)) | believed: no capture |
| `head_ref_force_pushed`, `base_ref_force_pushed` (before and after commits, the branch) | a push to the head or base branch whose old tip isn't an ancestor of the new one (`git_parents`) | believed: no capture |
| `review_dismissed` for a stale approval (actor: who moved the head; no message; the new head as its commit; dated at the dismissal, the push's lag included) | the reviews system, when a push dismisses an approval (`decision.go`) | believed: no capture |

Deleting a branch that is another open pull request's base is refused (`events_meta.go`), unless it is a merged pull request's head, whose deletion retargets them ([retargets](#retargets)): GitHub would close the others, which isn't modelled.

**Never written, so `itemTypes` naming only them is empty, as no cause in the model can produce them:** `AutomaticBaseChangeFailedEvent` (a retarget that would fail is refused, [retargets](#retargets)), `BaseRefDeletedEvent` (a base can't be deleted, above), `HeadRefRestoredEvent` (no restore cause), `ConvertedFromDraftEvent`, `PullRequestRevisionMarker` (a per-viewer "since your last visit" marker; no visits are modelled), and `PullRequestCommitCommentThread` (no commit comments). Each type's fields are implemented, so a fragment on it is valid.

**Not implemented, each with its reason** (`prproj.ErrUnmodelled`, `NOT_IMPLEMENTED` over GraphQL, 501 over REST):

- More than 249 threads in one review: the key leaves room for 249 between a cause's review and its events.
- `itemTypes` naming a type with no cause in any milestone (projects, deployments, cross-references and the like), and an empty list (whether GitHub reads it as every type or none isn't recorded).
- The legacy `PullRequest.timeline` (deprecated), `PullRequestTimelineItemsConnection.updatedAt` (whether it is the pull request's `updatedAt` or the latest item's isn't recorded), `ReviewDismissedEvent.dismissalMessageHTML` for a message the twin's renderer can't render as plain text, and `AddCommentPayload.timelineEdge` for a pull request.

`ReviewDismissedEvent.dismissalMessageHTML` is the message rendered as a comment body is; `pullRequestCommit` is the dismissal's commit as a `PullRequestCommit` while the pull request still has it, else null (believed). Captures to take: [backlog](../tasks/backlog/capture-pull-timeline.md).

**REST's items.** A review is a `reviewed` item (the review as `pulls/list-reviews` gives it, without the Copilot fields `timeline-reviewed-event` lacks, the state upper case as the spec's example has it: believed); a commit a `committed` item (the Git Data API's commit, `timeline-committed-event`); a force push's `commit_id` is null (believed); a thread a `line-commented` item, `{event, node_id, comments}` with the thread's node ID and its comments as `pulls/list-review-comments` gives them, its replies after its root (believed, from `timeline-line-commented-event`); a stale dismissal has a null top-level `commit_id` and its commit at `dismissed_review.dismissal_commit_id` (believed); a `base_ref_changed` has no fields beyond the common ones. The agreement suite's `pull request timeline` entity compares the two APIs item by item, in the base world (every pull request, threaded ones included) and through every event above (`writes_pull_timeline_test.go`).

## Where REST and GraphQL disagree

GitHub's own differences, which the [agreement tests](api-agreement.md#declared-differences) declare:

| Difference | Where |
| --- | --- |
| REST `state` is `open` or `closed` and `merged` a boolean; GraphQL has `OPEN`, `CLOSED`, `MERGED` | Pull request |
| REST lists give `pull-request-simple`; counts, `merged`, `mergeable`, `merged_by` only on a single GET | Pull request |
| `reviewDecision`, `latestOpinionatedReviews`, `reviewThreads` and `isOutdated` are GraphQL only. REST's nearest is `position` null, which is not what GitHub does (observed: `1`) | Reviews, threads |
| REST review comments are flat with `in_reply_to_id`; GraphQL nests them in threads. A thread has no REST ID | Threads |
| `subject_type` is `line` or `file`, `side` and `start_side` `LEFT` or `RIGHT`; GraphQL `LINE` or `FILE`, `diffSide`, `startDiffSide` on the thread | Threads |
| Thread `startLine` equals `line` for a one-line comment; REST `start_line` and the comment's `startLine` are null | Threads |
| Reaction contents: `THUMBS_UP`, `THUMBS_DOWN` against `+1`, `-1`; REST has no route to list a review's reactions; GraphQL always lists eight groups | Reactions |
| File status: `DELETED` against `removed`; REST has `changes`, `patch`, blob URLs | Changed files |
| A commit's linked `author` and `committer` users: REST top level, GraphQL `GitActor.user`; null when the email maps to no account | Commits |
| A Bot's `login` is `slug[bot]` on REST and `slug` on GraphQL (observed: `copilot-pull-request-reviewer[bot]` and `copilot-pull-request-reviewer`; `dependabot`) | Actors |
| REST issues include PRs: `GET /issues` lists them with a `pull_request` object, `open_issues_count` counts them (observed on `cli/cli`: 1142 open issues and PRs, GraphQL 1084 and 58), `GET /issues/{n}` for a PR has the issue `id`, the PR's `node_id` and its `comments` count. GraphQL keeps issues and PRs apart | A toggle: consistent by default |
| REST `comments` is issue comments, GraphQL `comments.totalCount` the same, and `review_comments` has no connection of its own (count it from threads' comments) | Counts |
| `merge_commit_sha`, `assignee` | `2022-11-28` only |
| Timeline: a review is a GraphQL `PullRequestReview` and a REST `reviewed` item with `submitted_at` as its time; a commit a `PullRequestCommit` (its own node ID, the commit's under `commit`) and a `committed` item with the commit's node ID | [The timeline](#the-timeline) |

## Not modelled

Stated so a gap is never read as an empty value (the explicit "not implemented" of [AGENTS.md](../AGENTS.md)): editing or deleting a pending review's comment; suggestions and "apply suggestion"; minimising a comment; locked-conversation rules beyond posting; projects; stacked PRs; mannequins and deleted users (`ghost`); Copilot review fields.

## Open questions

Settle by recording against `ghtwin-lab`. Grouped by the personas and setup each needs, as the [organisation ones](domain.md#open-questions). Numbering is `P1`... so it doesn't collide with those. Setup in this org needs `admin` to configure rules (branch rule, labels, milestones), `alpha` to author, `bravo` and `admin` to review. **With two reviewers besides the author, a required count of two is the most that can be tested.** "Public repo" means `sandbox-a` or `sandbox-b`, because the Free plan has no rules on private repos.

Settled by captures, so not listed: P2 (reactions), P16 (changed files), and the captured parts of the others.

**Author `alpha`, reviewers `bravo` and `admin`, a public repo (the core recording)**

- P1. The [bump table](#updatedat)'s uncaptured rows: a base change, a milestone's or label's own edits, a comment on a resolved thread, a reopen of a thread by a reply, the merge and rebase methods. Also how long the delayed path waits and its coalescing window: measured once (about 10 s each), worth a second run with finer gaps.
- P3. Same-second ties: `Link` and cursors when the tie straddles a page under change.
- P4. Review decision: the author's own change request, a non-writer's verdict (and with P19, whether it counts).
- P5. Review timestamps: for a review with several comments made in the UI; a review on a closed and on a merged PR (allowed?).
- P6. `isOutdated`, `line`, `position` and `commit` after: a push that moves the commented line, one that removes it, a force push, a base rebase, a multi-line range, a file-level (`FILE`) comment. Is `position` 1 for every outdated comment?
- P7. Thread resolution: who can resolve, `resolvedBy`, `isCollapsed` for each combination, whether a reply reopens.
- P8. Mergeability: whether a read triggers the computation; `mergeStateStatus` for a draft and for behind; the same on REST.
- P9. Merge methods: `merge_commit_sha`, `mergeCommit`, `mergedBy`, `closedAt` against `mergedAt`, `headRefOid` and `baseRefOid` after each of merge, squash and rebase; branch deletion and `delete_branch_on_merge`.
- P10. Counts: REST `comments`, `review_comments`, `commits`, `changed_files`, `additions`, `deletions` through pushes and force pushes; the 250-commit and 3000-file caps in both APIs (a script that pushes 251 commits).
- P11. Issues and PRs together: a number shared with issues (create one between two PRs), `GET /issues` including PRs, `open_issues_count`, the issue `id` against the pull `id`.
- P12. Labels and milestones: the order of a PR's labels in REST, a milestone's counts when it holds PRs, `updatedAt` effects.
- P13. Node IDs of review, review comment, thread, issue comment, reaction (kind for a review), commit and PR commit on the test org; a legacy ID accepted on input.
- P14. Pagination under change: the keyed and positional cursors [above](#pagination-and-ordering), with a push, a label change and a new comment between pages; the REST `last` page cap; the `Link` URL form on each PR route.
- P15. Commits: order, `author` null for an unknown email, old author and committer dates, a rebased branch's list, a merge commit in a PR, what REST and GraphQL say for a squashed one.

**Several viewers**

- P17. Visibility of every PR read, as `alpha` (member), `charlie` (non-member, flagged), `bravo` temporarily outside, anonymous and the reader App: the [matrix](#visibility) cells marked `(?)`, on `private-collab` and a public repo. Does an outside collaborator see PRs? Does a GraphQL `node(id:)` of a private PR's review leak?
- P18. `authorAssociation` for each persona on a PR, an issue comment, a review and a review comment: `admin` (`OWNER` or `MEMBER`), `alpha`, `bravo`, `charlie`; after joining or leaving; after a first and a merged commit; whether it changes on old comments (live) and whether it depends on the viewer (concealed membership read by a non-member).
- P19. Comments by a non-member on a public repo (`charlie`, if the flag allows it), including on a locked PR; a collaborator with read only commenting, reviewing and approving.
- P20. Whether any PR field depends on the viewer besides `viewer*` fields: `reactionGroups.viewerHasReacted`.

**The bot (`ghtwin-app-writer`, once it exists)**

- P21. A PR comment, review and reaction by the bot: its login on each API (`slug[bot]` or `slug`), `type`, `authorAssociation`, `performed_via_github_app`, and whether a bot's approval counts toward a rule ([App writers](app-writers.md#open-questions) has public observations, the inferred rule the twin serves, by `contents:write`, and what it refuses).
- P22. An App without the Pull requests permission reading PRs: 403 "Resource not accessible by integration" on which routes, `NOT_FOUND` or `FORBIDDEN` on GraphQL (needs a narrower App, [backlog](../tasks/backlog/github-app-auth.md)).

**Faults and scale**

- P23. A nested sync query (25 PRs with reviews, threads, comments and commits) at 100 and 101: the node limit and timeout shape, and whether `first: 100` on every level is accepted (node limit 500,000 is believed, not recorded).

**A team asked to review**

- P24. What is left of [a team's request](#a-teams-request), each refused by name. Does a member's reply on its own end it (it makes a `COMMENTED` review, as a single comment does, but reports disagree: [one](https://github.com/oronbz/pullfather/issues/25) says any does, for a user's request, and [one](https://github.com/vladsavelyev/skills/issues/424) that a team's stays, neither with a pull request to show)? Does a review by a member of a child team only (REST lists them as the parent's members, and GitHub's docs say they "are not direct members" of it)? By the author, in the team? What does asking a team with review assignment on do: whom does it pick, in what order, which events say so and by whom, and when does the team stay? To confirm by capture: each verdict, a comment on its own, someone in two teams asked, no `review_request_removed` event or webhook, and that a review by someone in none of the teams, or by an App, leaves the team asked.

**Auto-merge** (needs `admin` for the setting and a rule; `alpha` to enable, a fork's author without write; [the capture task](../tasks/backlog/capture-graphql-merge-mutations.md))

- P25. What enabling answers for a caller without write (an author included), a closed pull request, a draft, a conflict, an `UNKNOWN` merge state, a squash or rebase that is off or can't be made, a merge commit under a linear history, another `expectedHeadOid` and a head branch that is gone. What disabling answers where there is none, or without write. What `authorEmail` does.
- P26. The `reasonCode` of a disabling by a push and by a draft, and the actor GitHub shows for each: two public pull requests show the enabler.
- P27. Does a conflict disable it? One public pull request says it waits; [a blog post](https://dev.to/kalemi/github-actions-pull-request-is-not-mergeable-with-auto-merge-4gid) says it goes. When a merge GitHub tries is refused for another reason, does it try again or give up?
- P28. What turning off Allow auto-merge or the merge method does to those waiting, and what the enabler losing write does.
- P29. The reason for a new base by someone without write, which GitHub's docs say disables it. Does taking the rule away, or a new base without one, merge at once?
- P30. Can an App enable or disable it, with which permissions, and who is then the merger? The schema's `enabler` is a `User`.
- P31. [Merged another way](#merged-another-way): `merged_by`, `merge_commit_sha` and the `MergedEvent`'s commit and actor after a push of the head itself, of a merge commit with more commits after it, and of another pull request on top; whether `delete_branch_on_merge` deletes its head; the order of the webhooks; what becomes of an open pull request whose head is pushed back to its base; and what answers the reopening of a closed one whose head its base has.
