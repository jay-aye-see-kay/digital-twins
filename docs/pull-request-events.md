# Pull request events

> How the pull request domain works in the engine: the event types and who may cause them, how identifiers are made, the git model that holds commits with real SHAs, the projection's tables and systems, and the decisions behind them. The model itself is [domain-pull-requests.md](domain-pull-requests.md).

## Shape

```mermaid
flowchart LR
    seed[Seed, builder, control plane] -->|Append| admit
    subgraph log [eventlog.Log]
        admit[admit: Check] --> pr[prdomain index]
        pr -->|actor, permission,<br/>archived, origin| org[orgdomain]
        pr --> git1[gitmodel.Store per repository]
    end
    admit --> proj
    subgraph proj [Projection, one tick]
        apply[prproj Apply] --> git2[gitmodel.Store loaded from the tables]
        apply --> sys[systems: initial_commits, pull_git,<br/>threads, counts, updated_at]
    end
```

- **`internal/eventlog/prdomain`** is the domain: 36 event types, each with `check` and `apply` like the organisation domain's. It takes the `*orgdomain.Domain` (so `domains.All` builds both from one instance) and asks it who exists, what an actor may do on a repository, whether it is archived and how its initial commit was made. It keeps an index of pull requests, labels, milestones and review rules, and a `gitmodel.Store` per repository.
- **`internal/gitmodel`** is the git the domain needs, pure and unaware of GitHub (below).
- **`internal/projection/prproj`** is the module: tables, one apply function per event type (a test fails if one is missing), and systems.
- **`internal/story`** has the builder: `w.Repo("acme/api").PR(42).By("alice").Review(...)`.

## Event types

The actor is always recorded and must exist and be able to see the repository (a repository it can't see is "unknown", as on GitHub; `ErrReference`). An archived repository is read-only. Rules the doc marks as believed are labelled `believed:` in the code. A rejected cause wraps `ErrReference` (something named isn't there), `ErrExists`, `ErrNotAllowed` (the actor may not) or `ErrInvalid`.

| Event | Actor needs | Notes |
| --- | --- | --- |
| `commits_pushed` (repo, branch, from, force, commits) | write | commits carry their files' content, and optional author and committer (name, email, date) |
| `label_created`, `label_changed` | triage | colour six hex digits; renaming follows the label onto every pull request |
| `label_deleted` (repo, label) | triage | the label leaves the repository and every pull request; its pull requests' bump is delayed |
| `milestone_created`, `milestone_changed` | triage | numbered per repository (a number is never used again); due date and state; a title is unique in the repository |
| `milestone_deleted` (repo, number) | triage | every issue and pull request in it leaves it; the projection tombstones the number (`gone_milestones`) and the `deleted_milestones` system purges the row |
| `branch_protection_rule_created`, `branch_protection_rule_edited` (pattern, new pattern, the whole rule), `branch_protection_rule_deleted` | admin | [branch protection](domain-branch-protection.md#causes): the branch's effective rule is read by the `reviews` system (`reviewDecision`, stale approvals), the [checks gate](checks.md#the-merge-gate) and the merge |
| `repository_ruleset_created`, `repository_ruleset_edited` (`id`, the whole ruleset), `repository_ruleset_deleted` | admin | [rulesets](rulesets.md#causes): each matching one is a layer beside the branch's protection rule; one that says something the twin has no model of is [refused whole](rulesets.md#rules) |
| `pr_opened` (base, head, title, body, draft) | write (the head is in the repository) | the head must have commits the base hasn't (`No commits between`), and no open pull request may join the two |
| `pr_edited` (title, body, base) | author or write | a base change: open only, to a branch of the repository that isn't the head, that the head has commits beyond, that no other open pull request joins to the head; refused as not modelled (`ErrBaseChangeUnmodelled`) under an undismissed approval while either base's rule dismisses stale reviews ([base changes](domain-pull-requests.md#base-changes)) |
| `pr_closed`, `pr_reopened` | author or write | a merged one can't be reopened, nor one whose head branch is gone |
| `pr_merged` (method, `sha`, commit title and message) | write | a known method; open, not a draft; `sha`, if given, the head; no conflict with the base (an admin too); the base's review rule met unless an admin. Refused in GitHub's order with its answers (`prdomain.MergeRefusal`, [Mergeability](domain-pull-requests.md#mergeability)); makes the merge in git |
| `pr_ready_for_review`, `pr_converted_to_draft` | author or write |  |
| `auto_merge_enabled` (method, commit title and message), `auto_merge_disabled` | write; author or write | [auto-merge](domain-pull-requests.md#auto-merge). Enabling needs something of the base's rule to wait for. The merge that follows is a `pr_merged` with `auto`, which the log appends [itself](event-log.md#an-event-the-twin-makes) |
| `pr_enqueued` (`sha`, `jump`, `async`, `auto`), `pr_dequeued` | write | [the merge queue](merge-queue.md#causes): ready, whoever asks. Groups, positions and who is thrown out are derived |
| `merge_group_merged` (`branch`, `numbers`), `merge_group_refused`, `merge_group_timed_out` | the merge queue's bot | made [by the log itself](merge-queue.md#causes): one that isn't what the queue calls for, or is early, is refused |
| `issue_labeled`, `issue_unlabeled`, `issue_milestoned`, `issue_demilestoned`, `issue_assigned`, `issue_unassigned` (on a pull request or a plain issue: [issues](domain-issues.md)) | triage | the label, milestone and assignee must exist and be readable |
| `pr_review_requested`, `pr_review_request_removed` | write | a user (`reviewer`), not the author, or a team (`team`, by slug) the actor sees with access to the repository |
| `issue_locked`, `issue_unlocked` | write | a locked pull request takes comments and reviews only from write |
| `head_ref_deleted` | write | deletes the head branch, freezing the pull requests that had it; a merged pull request's retargets the open ones based on it |
| `issue_comment_posted`, `_edited`, `_deleted` | read; author or admin; author or write. An App also needs `issues`, or on a pull request `pull_requests`, at write ([App writers](app-writers.md#what-the-code-does-now)); every review and thread event below, `pull_requests` | on a closed or merged pull request too (observed) |
| `review_submitted` (state, body, commit, comments; or review) | read; not the author for approve and request changes | a closed or merged pull request still takes one (believed). A reply in a thread is a one-comment `commented` review. With `review` it submits that pending review: its author only, no comments of its own, and a body replaces the pending one. Either way it ends the reviewer's own review request (believed, from REST's description) and [their teams'](domain-pull-requests.md#a-teams-request) |
| `review_started` (body, commit, comments) | read | a `PENDING` review only its author sees; one per reviewer per pull request (believed) |
| `review_deleted` (review) | the pending review's author | removes it, its comments and their threads; a submitted review can't be deleted |
| `review_comment_drafted` (review, commit, comment) | the pending review's author, with read | adds one thread, or a reply to a published comment, to a pending review on the head; a submitted review is invalid, someone else's a missing reference (believed) |
| `review_dismissed` | write, and to be let where the base's rule [names who may](domain-branch-protection.md#what-a-rule-does-to-a-merge) | an approval or a request for changes, with a message |
| `review_edited` | the review's author | a new body; sets `lastEditedAt` and the review's `updatedAt`, and bumps the pull request late, like a review |
| `review_thread_resolved`, `_unresolved` | author or write; an App, `contents` at write too (believed) |  |
| `review_comment_edited`, `_deleted` | the author; author or write | the first comment of a thread with replies can't be deleted (believed) |
| `pr_file_viewed`, `pr_file_unviewed` (path) | read | the actor's own mark on a changed file, kept with the file's blob at the head; the path must be in the diff (believed) |
| `reaction_added`, `reaction_removed` | read | one per actor, subject and content; adding twice is `ErrExists` |

An inline review comment must be in the pull request's diff, on the side it names (`Line could not be resolved` otherwise; believed), which the index works out from the same git model the projection uses. With `commit`, an earlier commit of the pull request (one the head reaches and the merge base doesn't), the diff is the merge base's to that commit; a reply or a pending review's submission can't name one (believed). A file-level one (`subject_type: file`) names a file of the diff and no line or side. A pending review takes more comments after it starts (`review_comment_drafted`), but its comments can't be answered, deleted, resolved or reacted to, and the review can't be edited or dismissed (believed).

## Identifiers

- **A pull request's database ID is its event's sequence.** Its **issue ID** (the REST `id` of the issue facet) is `ids.Child(seq, 1)`, computed when a route serves issues, not stored.
- **One event can create several things of one kind**, which the old rule ("the entity an event creates has the event's sequence") didn't cover: a review has the event's sequence, and its comments are `ids.Child(seq, 1)`, `(seq, 2)`, ... that is `seq * 1000 + i`, the first comment too. A thread's ID is its first comment's. IDs of one kind still rise with the sequence, so ordering by ID is creation order. A review holds at most 999 comments. Kinds are separate sequences on GitHub, so one number can mean two things (a review and a comment, or a PR's issue ID `seq*1000+1` and a review comment): only a lookup within a kind matters. These IDs are about 1000 times the sequence, so an int32 client overflows beyond about 2.1 million events.
- **Events refer to what has no natural key by database ID** (a comment, review, thread). The builder returns them as it appends: `Review.ID()`, `Review.Comment(i)`, `IssueComment.ID()`. Repositories are `owner/name`, pull requests their number, branches their name.
- **Node IDs** carry the repository: `ids.NodeInRepo(kind, repoID, id)` for `PR_`, `PRR_`, `PRRC_`, `PRRT_`, `IC_`, `LA_`, `MI_`, and `NodeReaction`, `NodePullRequestCommit`, `NodeCommit` for the others ([identifiers](domain-pull-requests.md#identifiers)). `ParseRepoNode` reads the three-element shape.

## Git

`gitmodel` holds one repository's commits and branches in memory, and is used by the domain's index and by the projection (which loads the repository's commits from its tables, plans with it, and writes what the plan made), so a push, a merge base and a merge are one implementation.

- **SHAs are real.** A commit hashes as git does (blobs, nested trees sorted as git sorts them, the commit with its author and committer lines and zones). `TestObjectIDsMatchGit` builds the same commits with the git binary and compares; so do the line counts (a seeded set of random files), the patches, the merge bases and `rev-list`. They skip when git isn't installed.
- **Commits carry whole trees' changes.** A pushed commit lists the files it writes or deletes (content inline); its tree is its first parent's with those applied. Deleting a file the parent doesn't have, an unsafe path or a path twice is `ErrChange`.
- **Pushes.** A push to an existing branch fast-forwards it. A new branch starts at the tip of `from`. A forced push resets an existing branch onto the tip of `from` (the twin's way to say "rebased onto"). In a repository with no branches the first push (to the default branch) starts history with no parent.
- **The initial commit** of an auto-initialised repository is made the way GitHub does: a README with the name (and description), authored and committed by the creator when the repository was created. Both sides build it from the same facts (`orgdomain.Origin`). A fork has its source's branches at the source's commits, or only the default branch with `default_branch_only` (captured: a fork shares its source's objects). A pull request from a fork fetches the fork branch's commits into the base's store (`gitmodel.Store.Fetch`, GitHub's `refs/pull/N/head`) when it opens, reopens and on each push to that branch, so its commits, merge base and merge are computed in the base.
- **Identity.** A commit left without an author is the pushing actor's login and noreply address `<id>+<login>@users.noreply.github.com`, at the event's time; a committer left out is the author. A story gives an author and dates to model old commits or an email that maps to no account.
- **Merging** (observed in merge-ok). `merge` makes one commit with parents base and head, authored by the merger and committed by `GitHub <noreply@github.com>`, titled `Merge pull request #n from owner/branch` (believed) with the PR's title as its body. `squash` makes one commit on base, authored by the PR's author and committed by GitHub: one commit's own title with ` (#n)` and its body, or for several the PR's title with ` (#n)` and each commit as a `* ` item (believed), then a `Co-authored-by: Name <email>` trailer for each other author of its commits, after a `---------` line when there is a body (believed). `rebase` replays each commit on base, keeping author and message, committed by the merger. A commit title or message given with the merge replaces the title or the body. GitHub signs its commits, which the twin can't, so their SHAs are the twin's own. The tree is git's three-way merge of head into base against their merge base (`gitmodel.MergeTrees`, the same merge the test merge makes); a conflict refuses the merge, and a rebase that can't be made (`gitmodel.Store.TestRebase`) refuses a rebase merge. A merge counts as a push for `pushed_at`, and makes the open pull requests on that branch test their merges again.
- **Objects and modes.** A path can be executable, a symlink or a submodule (`Change.Mode`), and a commit can be made from the exact bytes of objects a client sends; the model is in [the git domain](domain-git.md).
- **Diffs** are git's: its default algorithm with three lines of context and GitHub's one extra line of inter-hunk context, git's function headings after `@@`, git's rename detection and binary rule, ordered by path ([diffs](diffs.md)).
- **A pull request's span** is its head and the merge base of its head with its base branch. A closed or merged pull request, and one whose head branch was deleted, is frozen at what it had (`frozen_head_sha`, `frozen_merge_base_sha`), as GitHub's shows the files a merged pull request had.

## Projection

[Check suites](domain-checks.md#causes) are a push effect, not extra events. `prdomain.PushOf` selects `commits_pushed`, `file_committed`, `file_deleted`, `branch_committed`, `branches_merged`, `fork_synced` and `pr_merged`. The projection remembers the old tip before applying the event and uses the resulting tip to queue suites in the same tick. A merge affects the base branch.

Tables are with their [features](projection.md#where-things-are) (conventions in [`schema.go`](../internal/projection/prproj/schema.go), as orgproj's): `labels`, `milestones`, `branch_rules` and what hangs off it ([branch protection](domain-branch-protection.md#causes)), `rulesets` and theirs ([rulesets](rulesets.md#the-model)), `issues` (one row per number, a plain issue or a pull request's issue facet: state `open`, `closed` or `merged`, title, body, lock, milestone, timestamps, closer and counts; [issues](domain-issues.md#shape)), `pulls` (what only a pull request has, `pull_id` on its `issues` row), `issue_labels`, `issue_assignees`, `pull_review_requests`, `pull_commits`, `pull_files`, `issue_comments`, `reviews`, `review_threads`, `review_comments`, `reactions`, `pull_file_views` (a viewer's mark on a changed file with the blob it marked), and the git tables `git_commits`, `git_parents`, `git_files`, `git_blobs`, `git_branches`, `repo_origins`. A thread's `reply_to_id` is its first comment (observed: replies all point at the root). `repos.open_issues`, a column of the organisation's table, is written by this module's `counts` system and is what REST's `open_issues` reads.

Systems, in order, each in the tick of the event that needs it:

1. `initial_commits` (for the organisation domain's `repo_created` with `auto_init` and `repo_forked`): the initial commit and default branch, or for a fork the source's branches and their commits. The `auto_init` commit is dated [`repo_setup_delay`](consistency.md#repository-set-up) (2 s by default) after the creation.
1. `default_labels` (for `repo_created`, not `repo_forked`): GitHub's ten default labels, `prdomain.DefaultLabels`, IDs `ids.Child(seq, 1..10)`.
1. `effective_rules` (every repository with a protection rule): which rule each branch gets ([branch protection](domain-branch-protection.md#causes)).
1. `branch_layers`: what holds each of those branches, a row for each source ([rulesets](rulesets.md#what-the-decision-functions-need)), which `reviews` and the [checks gate](checks.md#the-merge-gate) read.
1. `pull_git` (every open pull request): head, base and merge base, commits, changed files, additions and deletions, the patch of each file, and in `pull_moves` who last moved the head and to what, for [the last push](domain-branch-protection.md#what-a-rule-does-to-a-merge). Not run for closed or merged pull requests, which keep what they had.
1. `code_owners` (for `pr_opened`, `pr_ready_for_review`, `pr_reopened`, a new base in `pr_edited`, and whatever moves a head): the reviews a [CODEOWNERS file](domain-branch-protection.md#codeowners) asks for. Their IDs are `ids.Child` of the event, counted across the pull requests it moved, by repository and number. `pull_owners_asked` keeps who was ever asked so.
1. `threads` (every open pull request's threads): outdated, and the lines now. believed: a thread on the new side follows its line through the changes since the commit it was made on and is outdated when the line changed or went or the file left the diff; on the old side it is outdated when its file leaves the diff. The line of an outdated thread is null (observed).
1. `counts`: comment and review counts, and each repository's `open_issues`.
1. `reviews` (`decision.go`; every event, the organisation domain's too, since a reviewer's permission decides whether their review counts): a push first dismisses the approvals it makes stale under a rule that says so (state `DISMISSED`, `updated_at` the push's time, no message or actor), and so does a merge into an open pull request's head (believed); then every pull request's `review_decision` is recomputed from the reviews, the base branch's rule and what it asks of them (code owners, the last push), `repo_permissions` and an App's installation, by `prdomain.Decide`, which the merge gate uses too. The domain marks the same approvals dismissed in its index, so dismissing one again is refused.
1. `updated_at`: the features' bump rules (`bump.go`), one per event type from [the doc](domain-pull-requests.md#updatedat), for pull requests and their children ([projection.md](projection.md#updatedat-bump-rules)).
1. `deleted_labels` (for `label_deleted`): `label_deleted`'s apply only marks the label `deleted`, so the bump can still find its pull requests; this purges it (its `issue_labels` rows go with it, `ON DELETE CASCADE`).
1. `latest_push` (every event that can move a ref): each repository's last push, in `latest_pushes` (its event, actor and what was written together) and `ref_moves` (each ref, where the last event to move it had it before and after), found by comparing the refs. `git_commits.seq` is the event that brought a commit, so what the push added can be told from what was there. A [webhook's test push](webhooks.md#a-repositorys-own-webhooks) reads it (`Reader.LatestPush`).

The tests: incremental equals rebuilt after every event (clock still and stepping); the validation index equals the tables for every pull request and every repository's commits after every event; counts and the `updated_at` of pull requests and their children are recomputed by separate code (written from the doc, not from `bump.go`); and the base world passes the same.

## Decisions

- **The domain holds git state, not only the projection.** A cause such as a review on a line, or opening a pull request, can only be refused by something that knows the diff. The alternative (validating in the projection) would break "validate before recording". The cost, two copies of the state, is bounded by sharing `gitmodel` and by a test that compares them.
- **Real SHAs now**, not placeholders, so the later git cards (a clone and the API agreeing on SHAs) start from a model that already agrees. The cost is writing git's object format, which git itself checks in the tests.
- **A push is one event with the commits inside.** The alternative, one event per commit, would split what GitHub shows as one push (`pushed_at`, one `updatedAt` bump).
- **IDs of children are `ids.Child`.** The alternative, a counter in the log, would make IDs depend on state rather than the sequence.
- **No default actor for a story's repository or existing pull request handles.** `RepoRef` and `PR(n)` must be told `By`, because who may push, label or merge is the point of the rules.
- **Bots may comment, review and react at read** (the coarse bot permission), and can't open a pull request, which needs write.
- **A merge under `delete_branch_on_merge` is two causes**, `pr_merged` then `head_ref_deleted`, both by the merger, appended as one batch by the merge command (`pullwrite.Merge`), not a deletion the projection derives from the merge and the setting. GitHub shows the deletion as its own timeline event with an actor, the same as the "Delete branch" button's; whether it happens depends on more than the setting (a fork's head and the default branch are kept, believed; [a rule](domain-branch-protection.md#what-a-rule-does-to-a-merge) may keep others); and `head_ref_deleted` already models what a deletion does. A seed tells such a merge as the two events; a lone `pr_merged` there leaves the branch, as a failed deletion would.
- **A retarget is derived, not a cause**. Deleting a merged pull request's head branch moves the open pull requests based on it onto its base, with an `automatic_base_change_succeeded` on each: GitHub's rule, applied by the deletion, so the domain and the projection each derive it from `head_ref_deleted` (`prdomain/retarget.go`, `prproj/apply_retarget.go`) rather than the log recording it. A seed author would otherwise be modelling GitHub's rule, and could tell a deletion without its retargets. A retarget that would fail refuses the deletion, as not modelled ([retargets](domain-pull-requests.md#retargets)).
- **Deferred**, with their reasons in the card's outcome: rename detection, conflict detection, `diffHunk`, `position` and the other read-side derivations.
