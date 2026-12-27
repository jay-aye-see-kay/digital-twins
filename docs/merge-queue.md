# GitHub merge queue domain

> How the twin models a branch's merge queue (milestone 6): entries, the groups it builds and their branches, required checks on a group, what the queue does by itself and when on the simulated clock, webhooks, REST and GraphQL, refusals, and the open questions. Built for a ruleset's queue and for protection's own.

It extends [branch protection](domain-branch-protection.md) and [rulesets](rulesets.md), whose layers and blocks it asks, [checks](domain-checks.md), and [auto-merge](domain-pull-requests.md#auto-merge), whose way of making an event it uses. The labels D, T, I and W are [branch protection's](domain-branch-protection.md#how-to-read-this); **Q*n*** is an [open question](#open-questions) here. Everything was read 2026-12-24 and is in [Sources](#sources). **Nothing about the merge queue is captured.**

## What is built

- A branch's queue, by a ruleset or by [branch protection](#turning-it-on), `ALLGREEN` or `HEADGREEN`, end to end: the rule in both APIs and its 422s ([turning it on](#turning-it-on)), `pr_enqueued` and `pr_dequeued`, groups and their branches, what [lands](#which-entries-land), what is [thrown out](#what-takes-an-entry-out) and [when](#time), and what is [held](#refusals) meanwhile. Enqueuing is GraphQL's mutation, with `jump` too, REST's [`merge-async`](#refusals), [auto-merge](#getting-in-and-out), a seed's or `/_twin/events`'; dequeuing, GraphQL's, a seed's or `/_twin/events`'.
- What the rule [holds](#what-the-rule-holds) of a merge or a push, over every API and git.
- The [reads](#reading-it) of both APIs, but for the two estimates.
- Its [webhooks](#webhooks), and with them [a CI and a merge bot](#a-worked-example) that run a queue by themselves.

## The queue

```mermaid
flowchart LR
    E[pull request enqueued] --> B[group built:<br/>a commit on the one ahead,<br/>a branch, checks_requested]
    B --> C{required checks on<br/>the group's commit}
    C -->|passed| L[lands: the base is moved<br/>to the group's commit]
    C -->|failed| R[removed, and the groups<br/>behind built again]
    C -->|nothing in time| R
```

A branch has at most one queue, and has it while one of its [layers](rulesets.md#what-the-decision-functions-need) asks for one. An **entry** is a pull request in it. The **group** of an entry is a branch that has the base, the entries ahead and this one (D _managing_), so each entry built has a group of its own. Entries whose groups have passed **land** together.

### Turning it on

**By a ruleset**, with the `merge_queue` rule, over both APIs. All seven parameters are required (D spec):

| Parameter | Range | What it does |
| --- | --- | --- |
| `merge_method` | `MERGE`, `SQUASH`, `REBASE` | How each entry's commit is made. Whatever a request asked for is ignored (D schema; T _avoozl_) |
| `grouping_strategy` | `ALLGREEN`, `HEADGREEN` | [Whether an entry may land without passing itself](#which-entries-land) |
| `max_entries_to_build` | 0 to 100 | How many entries have a group, and so ask for checks, at once |
| `min_entries_to_merge` | 0 to 100 | How many must be ready before any lands |
| `min_entries_to_merge_wait_minutes` | 0 to 360 | How long the minimum is waited for |
| `max_entries_to_merge` | 0 to 100 | How many land together at most |
| `check_response_timeout_minutes` | 1 to 360 | How long a group's checks may take |

A maximum of 0 is refused by name (Q1). The rule is refused, as GitHub refuses it, with a 422:

- On a pattern with a wildcard: `Invalid rule 'merge_queue': Wildcard ref names are not supported when merge queue is enabled` (T _release-tools_). `~DEFAULT_BRANCH` is one branch, and allowed (I); `~ALL` is refused by name (Q2).
- In a user's repository, or an organisation's private one that isn't on Enterprise Cloud (D _managing_, T _rig_): `Invalid rule 'merge_queue': `, and nothing after the colon.

Two layers that ask for a queue on one branch, with different parameters, are refused by name (Q3): "the strictest" has no meaning for a merge method. The same parameters twice are one queue (I).

A repository can't be made private, nor its organisation moved to a plan without private queues, while it has a queue of either kind and would lose the right to it, as for [protection's rules](domain-branch-protection.md): by name. Nor can it be given another default branch while pull requests are queued (Q40), or one that would then have two queues that differ (Q3).

**By branch protection**, "Require merge queue" is a setting of GitHub's web page only: no request or response of either API has it (D spec, schema). So only a seed or `/_twin/events` can say it, as `merge_queue` in a [protection rule's event](domain-branch-protection.md#causes), with the shape a ruleset's event has:

```json
{
  "method": "squash",
  "grouping": "ALLGREEN",
  "max_build": 5,
  "min_merge": 1,
  "min_merge_wait": 5,
  "max_merge": 5,
  "check_timeout": 60
}
```

- It is the same queue (I): the parameters and their ranges, where a repository can have one, and what is refused by name (Q1, Q3, Q13, Q52) are a ruleset's. Its pattern can't have a wildcard either (D _managing_).
- It is a setting of the rule, so it goes when the rule is deleted, over an API too, and moves with it when the branch is renamed (I). Its entries then leave as for [any queue turned off](#what-takes-an-entry-out).
- Any other write of such a rule over an API, one that changes nothing included, is refused by name: the API can't say what becomes of a setting it can't name (Q4).
- Reads: `GET …/protection` and `BranchProtectionRule` show the rest of the rule and nothing of the queue, as GitHub's do (D spec, schema). [GraphQL's queue](#graphql) shows it as it does a ruleset's; `rules/branches` doesn't, being rulesets' alone. The [webhook of the rule](#webhooks) says that there is one.

### What the rule holds

| Change to the branch | Answer |
| --- | --- |
| A merge by hand | Refused ([words](#refusals)) |
| A push, or a write over an API | Refused as a rule violation, `Changes must be made through the merge queue` (T _mergify_ that it is; the words I, from the merge's) |
| Its creation | Refused too (T _creation_); the words I |
| A force push | A push like any other, and refused as one, whatever `non_fast_forward` adds (I) |
| Its deletion | Not this rule's (I) |

A bypass actor of that ruleset gets past in the modes [any rule](rulesets.md#who-gets-past) has: a plain `PUT /merge` merges at once and the queue is skipped (T _bypass_). An admin who isn't listed is held (T _ejects_). The base then moved under the queue, and every group is built again (T _dure_).

**Protection's own** holds the same merges and pushes, in protection's words and not a ruleset's, by [protection's rules of who gets past](domain-branch-protection.md#who-gets-past): an admin does, unless the rule includes them (Q5). For an App with `administration:write` that is refused by name, as for its other blocks (B13). The list of who may skip the pull request doesn't lift it (I). One report has a writer's `PUT /merge` go through (T _classic_), where another is refused (T _cli_): Q5, refused. Making a branch whose own rule has a queue is refused by name for whoever it holds, as protection leaves most of a creation alone (Q110).

## Causes

| Event | Actor | Cause |
| --- | --- | --- |
| `pr_enqueued{repo, number, sha, jump, async, auto}` | Who asked, or auto-merge's enabler | Added to the queue; `sha` is the head expected, `async` what an asynchronous merge asked for. With `auto` it is made by the twin |
| `pr_dequeued{repo, number}` | Who asked | Taken out by hand |
| `merge_group_merged{repo, branch, numbers}` | `github-merge-queue[bot]`, made by the twin | The queue landed these entries |
| `merge_group_timed_out{repo, number}` | `github-merge-queue[bot]`, made by the twin | The entry's checks didn't report in time |
| `merge_group_refused{repo, number}` | `github-merge-queue[bot]`, made by the twin | The entry was to land, but [its requirements](#which-entries-land) aren't met any more |

Everything else is **derived**, in the tick, by one pure function of the queue's parameters, its entries, the base's tip and what has been reported (`prdomain.PlanQueue`). The domain (`runQueues`) and the projection (its `merge_queue` system) both call it, as they do `Decide`: which entries have a group, the group's commit and branch, each entry's state and position, and who is removed and why. A removal for a failed check or a conflict is an effect of the event that decided it, as [the end of an auto-merge](domain-pull-requests.md#auto-merge) is, and no event of its own.

- **One event lands several entries.** GitHub moves the base once, to the commit of the last group that lands, and sends one push (T _buildkite_). An event for each would send a `push` for each, and a deployment that runs on pushes to `main` would run too often. Each entry's effects are those of a `pr_merged`, by the same code, in the queue's order; IDs come from the event's sequence and the entry's place in it.
- **A refusal at the landing is an event**, unlike other removals: what is asked then can change by anything, or by time alone, so no one event decides it.
- **No API can make the last three**, nor `auto`. A seed may have them, and they are then checked to be the bot's, what the twin would have made, and not before their time.
- **The head branches** are deleted right after the landing, where the repository says so, by a `head_ref_deleted` each, as whoever enqueued it.
- **The bot** is a built-in App, as [GitHub Actions](domain-checks.md#identifiers) is: slug `github-merge-queue` (D _bot_). Its ID, name and date are the twin's own (Q6), and what it says of itself or is allowed is refused by name.

## How it runs

After each event, in this order, until nothing changes:

1. **Leave.** Entries that can't be in the queue any more go: merged by a bypass, or the queue itself turned off.
2. **Build.** From the front, up to `max_entries_to_build` entries have a group: this entry's commit on the group ahead's, or on the base's tip for the first. A group whose parent and head haven't changed is kept, with its checks. Any other is destroyed and built again, on a new commit, and needs new checks.
3. **Judge.** The required checks of [all the branch's layers](rulesets.md#how-they-combine) are asked of each group's commit.
4. **Remove** the entry in front if it conflicts with the base or its group failed, unless [`HEADGREEN`](#which-entries-land) keeps it, and go back to 2.
5. **Land** what is ready.

So entries land first in, first out (D _managing_), and only the front entries are ever landed or thrown out. When it lands, the group behind already has the base's new tip as its parent, and is kept.

`jump` puts an entry in front of all, and every group is then built again (D _managing_). Two that jumped: the later in front (I, Q7). It is an ordinary entry from then on: once in front, its own enqueuing is what the wait for a minimum counts from (Q93).

### The group

- **The commit** is the one a merge by hand would make with the queue's method, message and author included, on another parent: `Add strict (#24)` for a squash (T _avoozl_), one commit for each pull request even when several land together (D _staff_). The merger is who enqueued it. Its date is the moment it was built. For a rebase the group's commit is the last of those replayed. The entry's `MergedEvent.commit` and `merge_commit_sha` are this very commit (T _avoozl_).
- **The branch** is `gh-readonly-queue/<base>/pr-<number>-<sha>` (D _managing_ for the prefix), where the SHA is the commit's **parent**: the base's tip, or the commit of the entry ahead (T _avoozl_, _base_sha_). It is a real branch, made when the group is built and deleted when it is destroyed (T _unprotectable_), in clones, the refs APIs and lists of branches, so that a CI that builds pushes sees it.
- **No rule holds the queue** when it makes one, even if a ruleset matches the name (I, Q8). A client's own write to a name under `gh-readonly-queue/` is refused by name: GitHub lets any writer make one (T _unprotectable_), and what a queue does on meeting it isn't known (Q8).
- **The head is the one enqueued.** It can't move while queued, for [a push to it is refused](#refusals).
- **A conflict.** An entry that conflicts with what is ahead of it has no group, is `UNMERGEABLE`, and stays; those behind are built without it (T _dure_, _legion_). Once it is in front it is tried on the base alone, and if it conflicts there it is removed. One report has the removal come at once (T _chuggy_): Q9. It takes none of `max_entries_to_build` (I). With `REBASE`, an entry whose commits can't be replayed there, or of which nothing is left to replay, is treated the same (Q41).
- **Built at once.** GitHub builds a moment later: the answer to `enqueuePullRequest` has the entry `QUEUED` with no `headCommit` (T _avoozl_, _chuggy_). The twin answers the same, and the next read has the group. The delay isn't modelled: it would be a [consistency setting](consistency.md).

### Required checks on a group

**The twin runs no CI, and simulates none.** A group's checks are statuses and check runs that somebody reports on its commit, by the APIs or, for GitHub Actions, [a seed or `/_twin/events`](domain-checks.md#causes), as for any commit. A workflow on `merge_group` [has its run started](actions.md#what-a-workflow-file-starts), whose jobs wait for a runner's reports. That is what a consumer under test does on `merge_group`, and answering for it would hide the mistake the docs warn of: CI that doesn't run on the event, so the check never reports (D _managing_).

- Which contexts, from which App, and what passes are [the merge gate's](domain-checks.md#derived-state) rule. The checks of the pull request's own head don't count for its group, which is another commit.
- **Without any required check** there is nothing to wait for: an entry lands in the tick that enqueued it, unless the minimum holds it (I).
- A context that isn't required changes nothing.
- A check run isn't read [stale](domain-checks.md) on a group: the queue's own timeout, 6 hours at most, comes long before the 14 days (twin).

### Which entries land

| Strategy | Ready to land |
| --- | --- |
| `ALLGREEN` | The entries from the front whose groups have all passed |
| `HEADGREEN` | The entries from the front up to the last whose group passed: one that failed, or hasn't reported, lands with a passing one behind it (D spec, schema) |

- At most `max_entries_to_merge` of them, and the rest right after, as a landing of their own (I). With `HEADGREEN` the last of each landing has to have passed, so one that passed beyond the maximum doesn't land those in front (I).
- Fewer than `min_entries_to_merge` wait until `min_entries_to_merge_wait_minutes` after the front entry was enqueued, then land all the same (D spec: "after the first PR is added to the queue"; whose moment after the first landing, I, Q10). What is ready in that very second still counts.
- An entry that couldn't land, for its requirements, is where it stops: those before it land, and it is refused once it is in front. With `HEADGREEN` it is refused at once where none before it has passed, as they can't land without it (Q91).
- Limits are of landings and change nothing of what is built (D _managing_).
- **`ALLGREEN`, a failure behind the front**: the group may have failed for an entry ahead of it. So it is `UNMERGEABLE` and stays (T _intent_) until it is in front. If one ahead is removed first, it is built again without it and has another chance (I, Q11).
- **`HEADGREEN`, a failure in front** waits for the groups behind, as many as may land with it, and is removed when all of those have failed too (T _buildkite_; how many, I, Q11). An entry without a group, for a conflict or as no more are built, ends those: the groups behind a conflict don't have it, so nothing lands past it (Q90).

At the landing the pull request's own requirements are asked once more, of nobody in particular: an approval that has gone since, or a push restriction that keeps the queue out, removes it with `branch_protection_failure` (T _ejects_, which saw it at that moment; D _merging_). The head's own checks and `BEHIND` aren't among them, as the group stands for both (Q53).

**The queue stands still** where the answer isn't known: a requirement the twin can't judge, a `merge_method` turned off since (Q43), or a head branch that would have to be deleted and can't be (Q51). It goes on once that is put right; the timeout counts only for checks that haven't reported.

### What takes an entry out

| Cause | GraphQL's `reason` | Webhook's `reason` (D spec) | The group |
| --- | --- | --- | --- |
| It landed | `merged` | `MERGE` | `merged` |
| `pr_dequeued` | `manual` | `MANUAL` | `dequeued` |
| A required check failed on its group | `failed_checks` | `CI_FAILURE` | `dequeued` |
| No conclusion in time | `checks_timed_out` | `CI_TIMEOUT` | `dequeued` |
| A conflict | `merge_conflict` | `MERGE_CONFLICT` | none |
| Its requirements aren't met any more | `branch_protection_failure` | `BRANCH_PROTECTIONS` | `dequeued` |
| The queue turned off, or its ruleset disabled or deleted | not implemented (Q12) | `QUEUE_CLEARED` | `dequeued` |
| [Merged another way](domain-pull-requests.md#merged-another-way) while queued, by the landing of one on top of it | not implemented (Q12) | `ALREADY_MERGED` | `dequeued` |

GraphQL's words are T (_aether_, _joust_, _chuggy_, _ejects_), and which webhook word goes with which is I, from their names. The groups behind one that is taken out are `invalidated` (D spec).

Refused by name while a pull request is queued, before anything is appended (Q13): closing it, making it a draft, giving it a new base, a push to its head in a fork, renaming or deleting its base or head, and an edit of the queue's parameters. No source says what any does.

## Time

Two things in a queue happen because time passed and nothing else did: a group's checks time out, and the wait for a minimum ends. [Auto-merge's hook](event-log.md#an-event-the-twin-makes) can't say either, as it is asked only after an event.

**Decision: a deadline is a follow-up with a time of its own**, made by the log: [how, in what order and why once](event-log.md#a-deadline) (built, `eventlog.Waker`). The queue's `Wake` answers with the earliest of these:

| Deadline | Counted from | Then |
| --- | --- | --- |
| `check_response_timeout_minutes` | The group's building (I, Q14); one built again starts again | `merge_group_timed_out`, for the frontmost entry with a check that has no conclusion. It has failed: as [any failure](#which-entries-land), it goes when it is in front |
| `min_entries_to_merge_wait_minutes` | The front entry's enqueuing | `merge_group_merged` |

**With no CI at all**, then, a queue with required checks stands still on a manual clock, until the harness reports or moves the clock past the timeout, and every entry is removed in its turn. On the step clock, a second a write, no timeout comes in an ordinary test. On a wall clock it takes the real hour.

## Getting in and out

**Ready to enqueue** is [the merge's list of blocks](rulesets.md#what-the-decision-functions-need), asked of nobody in particular: no bypass counts, though it would for a merge by hand (T _bypass_, _bypass ignored_). Two differences:

- The queue's own rule, and an up-to-date branch (`strict`), hold nothing: the group is up to date by making (T _avoozl_, _cfagent_: one that read `BEHIND` was queued).
- An `update` rule does hold it, for everyone (T _bypass ignored_).

**Who.** Write on the repository (D _managing_), or an App with `contents:write` (T _chuggy_). `jump` is an admin's (D _generally available_, of Enterprise); a writer's is refused by name (Q7), as is an App's, whatever it may administer (Q92). Taking one out needs write (I); the author without it is refused by name (Q15).

**Auto-merge** on a branch with a queue adds the pull request to the queue where it would have merged it (D _merging_): the follow-up is a `pr_enqueued` with `auto`, by the enabler. `autoMergeRequest` is null from then on (T _joust_), and one thrown out of the queue isn't enabled again (I). The method asked for is kept in the request until then and ignored by the queue (D schema; T _avoozl_), so one the repository or a rule doesn't allow is taken (I). Enabling needs Allow auto-merge, as elsewhere (T _avoozl_, _cli_), though the web page's button doesn't (D _merging_).

- **On one that is ready**, enabling adds it to the queue there and then (D _gh_; Q16): a `pr_enqueued` by who asked, and no auto-merge event. So `gh pr merge` is one call, ready or not. `viewerCanEnableAutoMerge` is true for it.
- It is ready when the queue would take it: `BEHIND` holds nothing, and what is refused by name when enqueuing is when enabling.
- Nothing on the timeline says that auto-merge ended (I), and [the webhook](#webhooks) that would is withheld by name (Q83).
- **The queue turned off** while one waits leaves an ordinary auto-merge, with the method asked for, which waits if that isn't allowed (I, Q84).

**After it lands** the pull request is merged as by hand: `mergedBy` is **who enqueued it**, never the bot (T _avoozl_, _joust_), while the push to the base is the bot's (D _bot_). The head branch is deleted where the repository says so.

## Refusals

| Request | Answer | Source |
| --- | --- | --- |
| `PUT /merge` | 405, `Repository rule violations found`, a blank line, `Changes must be made through the merge queue`, then [any other violation](rulesets.md#the-words) | T _tunaos_, _pitboss_, _bypass_ |
| … under protection's queue alone | 405, `Changes must be made through the merge queue` alone | I, from the next but one; Q112 |
| `PUT /merge`, queued already | 405, `Pull Request is in the merge queue.` | T _ejects_, _chuggy_ |
| `mergePullRequest` | the ruleset's message, `UNPROCESSABLE`; under protection's queue, `Changes must be made through the merge queue` alone | I; T _cli_ |
| `enqueuePullRequest`, queued already | `UNPROCESSABLE`, `Pull request is already in the queue` | T _cfagent_, _chuggy_ |
| … another `expectedHeadOid` | `UNPROCESSABLE`, `expected head oid does not match the current head oid` | T _chuggy_ |
| … a conflict | `UNPROCESSABLE`, `Pull request has merge conflicts` | T _dure_ |
| … a rule that isn't met | `UNPROCESSABLE`, `Pull request `, then the words, parted by a space: `Pull request Cannot update this protected ref. Waiting on code owner review from acme/devs.` | T _bypass ignored_, _hive_; some reports lack the prefix (Q17) |
| … an App without `contents:write` | `FORBIDDEN`, `Resource not accessible by integration` | T _chuggy_ |
| … a branch without a queue, a draft, a closed one, a member of a stack | by name | Q17 |
| Either mutation, by a user without write | by name | Q62 |
| … into the head of a queued pull request, or from a branch with a queue of its own; a head that couldn't be deleted after the landing | by name | Q50, Q51 |
| `mergePullRequest`, queued already | by name | Q54 |
| A queue given to a branch that auto-merge waits for; one that waits given a base with a queue | by name | Q52 |
| Auto-merge enabled on one queued already | by name | Q82 |
| Enqueuing, by hand, a ready one whose auto-merge still waits, as its enabler can't write any more | by name | Q42 |
| `dequeuePullRequest`, not queued | by name | Q15 |
| `git push` to a queued head | GH006, `A pull request for this branch has been added to a merge queue. Branches that are queued for merging cannot be updated. To modify this branch, dequeue the associated pull request.` | T _chuggy_, _joust_, _avoozl_ |
| The same over an API: contents, refs, `update-branch`, a merge into it | by name | Q13 |

**`merge-async`** is how REST enqueues (D spec), with `merge_action` `merge_queue`, or `default` where the branch has a queue:

- 202 `pending`, with `merge_method` and `merge_action` as sent, or `default` (D spec; Q80), then the result `enqueued`, which never changes after (D spec), and is gone after 24 hours as any. Its message is `Pull request was added to the merge queue.` (T _avoozl_), where the description's example has `Pull request is in the merge queue.` (Q18).
- Queued already: 200, `enqueued`, `Pull request is already in the merge queue.` (D spec).
- One that can't be queued is a 202 and then `failed`, `Pull request could not be added to the merge queue: …` (T _avoozl_). A refused attempt is no event, so it is refused by name, as [every failing asynchronous merge](rest-pull-requests.md#writes) is.
- `bypass_rules` with one that would enqueue is refused by name (Q81).
- `direct_merge` on such a branch merges for whoever bypasses the rule and says so with `bypass_rules`, and is refused by name for the rest. `merge_queue` on a branch without one is refused by name (Q18).

## Reading it

### REST

There is no operation for a queue (D spec). It shows in the ruleset's rule and `GET …/rules/branches/{branch}`, in the refs, and in a pull request's timeline as `added_to_merge_queue` and `removed_from_merge_queue`, the latter **without a reason** (T _axiom_, _datanika_). A pull request that lands has the removal and then `merged` (T _aether_).

### GraphQL

| Field | Value |
| --- | --- |
| `Repository.mergeQueue(branch:)`, `PullRequest.mergeQueue` | The branch's, the default branch's without an argument (D schema); null without one. Every reader's (I), but an App's token needs one of `merge_queues`, `pull_requests` and `contents` for a private repository's, as a queue is of its pull requests and branches (believed: no page says what asks for the first) |
| `isMergeQueueEnabled`, `isInMergeQueue` | Whether the base has a queue; whether this is in it |
| `configuration` | The rule's parameters |
| `entries` | By position |
| `url`, `resourcePath` | `/acme/api/queue/main` (W) |
| `position` | From 1 (T _avoozl_), of the entries there now. A cursor of `entries` is of the entry instead, so the next page skips nothing when one ahead has left, and repeats nothing when another jumps in front (I) |
| `state` | `QUEUED` without a group, `AWAITING_CHECKS`, `MERGEABLE` when passed and waiting (D schema), `UNMERGEABLE` [as above](#how-it-runs). `LOCKED` never: a landing takes no time here |
| `headCommit`, `baseCommit` | The group's commit and its parent (T _avoozl_); null without a group |
| `solo` | False: nothing in either API asks for it (D schema) |
| `estimatedTimeToMerge`, `nextEntryEstimatedTimeToMerge` | Not implemented: GitHub's own forecast, whose rule no document gives. Out of the first slice in [scope](scope/graphql.txt) |
| `AddedToMergeQueueEvent` | `actor` and `enqueuer` are who asked (I). `enqueuer` is a `User`, so for an App it is refused by name (Q19) |
| Both events' `mergeQueue` | The queue of the branch it was then, whatever base the pull request has now; refused by name where that branch has none any more (Q60) |
| `RemovedFromMergeQueueEvent` | [`reason`](#what-takes-an-entry-out); there for **every** exit, a merge too (T _axiom_, _aether_). `actor` is who dequeued it, else the bot (T _avoozl_). `beforeCommit` is the group's commit, null where there was none (T _chuggy_ for the null; I). `enqueuer` is who took it out, by the schema's description (D), and not who enqueued it: refused by name but for a `manual` one by a user (Q19) |

- **The mutations' answers.** `enqueuePullRequest` has the entry [as it was asked for](#the-group): `QUEUED`, no commits, even where nothing had to be waited for and `pullRequest` in the same answer reads merged. One that jumps is at position 1. `dequeuePullRequest` has it as it last stood, with its position, state and commits (Q61).
- **`mergeStateStatus`** says nothing of the queue: one that is ready reads `CLEAN` (T _pitboss_, _fabrikant_), a queued one what it would otherwise, `BEHIND` included (T _cfagent_). Two reports expect `BLOCKED` (Q20).
- **`updatedAt`** isn't moved by entering or leaving (T _kenn_), but is by the merge.
- **Node IDs** are the twin's own: `MQ_` of the repository and the branch, `MQE_` of the repository and the event that added it. `node(id:)` finds a queue while the branch has one, an entry while it is queued, and the two events always; else `NOT_FOUND`.
- **An App** reads the queue as anyone who sees the repository, but for a pull request, which needs its own permission (I, Q63).

## Webhooks

Built (`webhook/family_merge_group.go`), as [any event's](webhooks.md) are, whatever the event that moved the queue: `prdomain.MovesQueues` says which types can, and a test holds it to what happens.

| Event | Actions | Notes |
| --- | --- | --- |
| `merge_group` | `checks_requested` | One for each group built, and built again. Needs Merge queues: read, and is an App's alone: no repository's or organisation's own webhook can subscribe (D spec) |
|  | `destroyed`, with `reason` | One for each group that goes: `merged` as it lands, `dequeued` as its pull request leaves for any other reason, `invalidated` as that stays and is built again or not (D spec; what else but an entry ahead leaving, I, Q71) |
| `pull_request` | `enqueued` | Sent by who asked, or by auto-merge's enabler, whoever's report or approval let it through (I). The `auto_merge_disabled` that may come with the latter is withheld (Q83) |
|  | `dequeued`, with [`reason`](#what-takes-an-entry-out) | Every exit, **a merge too** (D _generally available_). Then the pull request in it is merged already (T _legion merge_) |
|  | `closed` | A landing, as any merge |
| `push` | (none) | One for each branch of a group made or deleted (T _buildkite_; the deletion I), and **one for a landing**, whatever it lands. That a group's branch is made is withheld where it has commits another branch had, [W51](webhooks.md#open-questions): behind another group, and with the method `MERGE`, whose commits are the head's too |
| `create`, `delete` | (none) | Withheld for a group's branch (Q70) |

- `merge_group` has `head_sha`, `head_ref` and `base_ref` as full refs, `base_sha` and `head_commit`. `base_sha` is the group's parent (D spec), so for an entry behind another it isn't the base branch's tip. A report of 2022 has it otherwise (T _base_sha_): Q21.
- **Of a protection rule**, `branch_protection_rule`'s `merge_queue_enforcement_level` is `off`, or as strong as the rule's other settings: `non_admins`, or `everyone` with admins included (D spec for the three; which, I, Q111). An edit of the parameters alone is withheld, as [any that the payload doesn't show](webhooks.md#open-questions) (W62).
- **Sender**: the bot for a landing's `push` (D _bot_, T _bot feedback_), and for `merge_group`, a group's `push`, every `dequeued` nobody asked for and the `closed` of a landing (I, Q22), whoever's report or merge brought it on. Who asked, for `enqueued` and a manual `dequeued`.
- **Order** (twin): `push`, the base's first and then the groups' branches, deleted before made; `pull_request` by number, each one's `closed` before its `dequeued`; then `merge_group`'s `destroyed` before any `checks_requested`, both in the queue's order. Reports have both orders of `closed` and `dequeued` (T _legion merge_, _tico_), so a consumer must take either.
- **A landing's commits** aren't `distinct` in its `push`, as their groups' branches brought them (I, from the schema's description; Q72).
- **A group that comes and goes in one event** is never seen, and nothing is sent of it (twin): one whose commit already has a failed check, for example.
- The `check_suite` that the push of a group's branch makes for an App is withheld by name with W36's, [any branch's made without a push](webhooks.md#open-questions).

## A worked example

`TestAppsRunAMergeQueue` is a queue run by two Apps, on GitHub's word alone: a CI that tests heads and groups with git, and a merge bot that queues what is ready, mends what is thrown out and queues it again. What each has to get right:

- **The CI** subscribes to `merge_group`, for which it needs Merge queues: read, and reports with Checks: write. Its check has to pass twice: on the pull request's head, or that can't be queued, and on the group's `head_sha`. Hearing `push` instead isn't enough: a group behind another has its push [withheld](#webhooks).
- It drops what it was to test when that is `destroyed`, as the branch is gone. One removal, timeout or jump has every group behind it tested again, on another commit.
- **The bot** needs Contents: write to queue and to push, and reads the `reason` of `dequeued`: `CI_TIMEOUT` is worth queuing again as it is, `CI_FAILURE` and `MERGE_CONFLICT` aren't, though the pull request may well read `CLEAN`, since its own head passed. A push that mends it is a new head: it needs its check, and its approval where the rule dismisses stale ones, before it can be queued.
- With `HEADGREEN` a pull request that lands may have failed its own check, and one that failed may stay in the queue, `UNMERGEABLE`, for a while.
- **What reads pushes** to deploy gets one for each landing, however many pull requests that has, from a webhook as from [the events feed](events-feed.md). It has to look at `ref`: a webhook sends the groups' branches too.

## Open questions

Each keeps its refusal, or the rule served as said, until [the capture](../tasks/backlog/capture-merge-queue.md).

|  | Question | Until then |
| --- | --- | --- |
| Q1 | What `max_entries_to_build` or `max_entries_to_merge` of 0 does | refused by name |
| Q2 | The rule in a ruleset for `~ALL`, or with an `exclude`, and whether that is a wildcard | `~ALL` refused by name; an `exclude` allowed |
| Q3 | Two queues asked for on one branch | refused by name if they differ |
| Q4 | What an API's write of a protection rule does to a queue set on the web page | refused by name; a deletion of the rule takes it along |
| Q5 | Does protection's queue hold a merge over REST? And who gets past it: admins, as [its other blocks](domain-branch-protection.md#who-gets-past)? Those who may skip the pull request? | it does; admins, unless included; not those |
| Q6 | The merge queue App's ID and its bot's | the twin's own |
| Q7 | Who may `jump` in an organisation that isn't on Enterprise, and the order of two that jumped | an admin; the later first |
| Q8 | Does a ruleset that matches `gh-readonly-queue/**` hold the queue? What if a client made or moved one of its branches? | it doesn't; refused by name |
| Q9 | Is an entry that conflicts with one ahead removed at once, or when it is in front? | in front |
| Q10 | After a landing, from when does the next entries' minimum wait count? | the front entry's enqueuing |
| Q11 | A failure behind the front: when is it removed, and does `HEADGREEN` wait for every entry built or for as many as may land? | in front; as may land |
| Q12 | GraphQL's `reason` for a queue turned off and a merge by a bypass | the entry goes; the field is not implemented |
| Q13 | Closing, drafting or retargeting a queued pull request, a push to its head in a fork, a write to its head over an API, a branch renamed, the parameters edited | refused by name |
| Q14 | From when a group's timeout counts: its building, or the first check's start? | its building |
| Q15 | Who may dequeue: the author too? And the answer for one that isn't queued | write; by name |
| Q16 | Enabling auto-merge on one that is ready: queued, or refused as in clean status? | queued, from `gh`'s manual |
| Q17 | The words of each refusal to enqueue: when `Pull request ` leads, how several are joined (one report has `has failing required statuses and Pull request …`), a draft, a closed one, no queue | [as listed](#refusals), else by name |
| Q18 | The two messages of an `enqueued` result; `merge_action: merge_queue` without a queue, `direct_merge` with one | the reported; by name |
| Q19 | `enqueuer` on the timeline when it was an App, and on a removal nobody asked for (one report has the bot) | refused by name |
| Q20 | `mergeStateStatus` of one that is ready, and of one queued | as without a queue |
| Q21 | `merge_group.base_sha` for a group behind another | its parent |
| Q22 | The `sender` of `merge_group`, of a group's `push`, of a `dequeued` nobody asked for, and of `closed` for a landing; the actor of the timeline's `merged` | the bot; `merged` is who enqueued |
| Q23 | Does a landing close the issues its commits and descriptions name, and as whom? One report doubts it (T _bot feedback_) | it does, as any merge |
| Q40 | A new default branch while pull requests are in the queue of a ruleset for `~DEFAULT_BRANCH` | refused by name while any is queued |
| Q41 | `REBASE`, and an entry whose commits can't be replayed on what is ahead, or are all there already | no group, as a conflict; one that can't be rebased onto the base isn't enqueued, by name |
| Q42 | Enqueuing by hand one that has auto-merge enabled: is that disabled? | refused as any that isn't ready; by name when it is |
| Q43 | A queue whose `merge_method` the repository's settings, or a ruleset's `allowed_merge_methods`, don't allow | the ruleset is taken; enqueuing is refused by name |
| Q44 | Whom a restriction on who may push is asked of when enqueuing: the one who asks or the queue? | who asks |
| Q45 | A fork made while groups exist: does it have their branches? | it does, as any branch |
| Q50 | Stacks: a landing into a branch that is a queued pull request's head, or one of a pull request whose head has a queue of its own | enqueuing is refused by name |
| Q51 | A head to be deleted after the landing that a rule keeps, or that who enqueued it can't push to | refused by name when enqueuing; later, the queue stands still |
| Q52 | Auto-merge enabled on a branch before it has a queue | the queue is refused by name while one waits, and so is a new base with a queue |
| Q53 | What is asked again at the landing: the head's own checks too, if one has failed since? | every requirement but the head's checks and `BEHIND` |
| Q54 | `mergePullRequest`'s words for one that is queued | refused by name |
| Q60 | The timeline events' `mergeQueue` once the queue was turned off, or its branch deleted | that field is refused by name |
| Q61 | The entry `dequeuePullRequest` answers: its state, position and commits once it is out | as it last stood |
| Q62 | The answer to either mutation for a user who may read the pull request and not write | refused by name |
| Q63 | Does an App need Merge queues: read for GraphQL's queue, as for the webhook? | it doesn't |
| Q70 | Is `create`, or `delete`, sent beside the push of a group's branch? | withheld, one for each |
| Q71 | `destroyed`'s `reason` when the base has moved under the queue, or a bypass or the queue's end took the pull request out. The schema has only an entry ahead being dequeued for `invalidated` | `invalidated` for a group whose pull request stays, `dequeued` for one whose leaves |
| Q72 | Are the commits of a landing's push `distinct`? | they aren't |
| Q80 | What the 202 says of a `merge_method` sent with a request that enqueues, as the queue has its own | as sent |
| Q81 | `bypass_rules` with a request that enqueues: ignored, or a merge past the queue? | refused by name |
| Q82 | Enabling auto-merge on one in the queue already | refused by name |
| Q83 | Does the timeline, or a webhook, say that auto-merge was disabled when it enqueues? | the timeline doesn't; the webhook's `auto_merge_disabled` is withheld |
| Q84 | What auto-merge does once the queue it waited for is turned off | merges with the method asked for |
| Q90 | `HEADGREEN`, and an entry between that conflicts with those ahead: do those around it land together? | nothing lands past it; a failure in front of it is removed |
| Q91 | `HEADGREEN`, and the one that passed, or one between, can't land for its requirements: is it thrown out, or the failure in front of it? | it is, at once |
| Q92 | May an App `jump`, and with which permission? | refused by name |
| Q93 | With one that jumped in front, from when does the wait for a minimum count: its enqueuing, or the oldest entry's? | its enqueuing |
| Q110 | Does protection's own queue hold the making of its branch, as a ruleset's does? | refused by name for whoever it holds |
| Q111 | `merge_queue_enforcement_level`: does it follow the rule's `admin_enforced`, as the others do? | it does |
| Q112 | A merge or a push refused under protection's queue for more besides: is the queue named, first, and alone? And REST's `documentation_url` | a merge names it alone, a push first and then the rest, joined by a space; protection's page |

**Which matter most to a consumer**: Q21, for a CI that compares with the base; Q9 and Q11, for a bot that re-queues or repairs what is thrown out; Q13, since a queued pull request can be closed by anyone; Q16 and Q20, for one that decides between merging, enabling and enqueuing.

## Sources

GitHub's:

| Name here | Page |
| --- | --- |
| _managing_ | [Managing a merge queue](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue), with worked examples of success, failure and a jump |
| _merging_ | [Merging a pull request with a merge queue](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/merging-a-pull-request-with-a-merge-queue) |
| _generally available_ | [Merge queue is generally available](https://github.blog/changelog/2023-07-12-pull-request-merge-queue-is-now-generally-available/) (GitHub, 2023): `destroyed`, `dequeued`, who may jump |
| _bot_ | [Merges attributed to the merge queue bot](https://github.blog/changelog/2023-06-21-merges-by-pull-request-merge-queue-now-attributed-to-the-github-merge-queue-bot/) (GitHub, 2023) |
| _staff_ | [Community discussion 46757](https://github.com/orgs/community/discussions/46757), GitHub's staff in the beta |
| spec, schema | `specs/github/`: the `merge_queue` rule, `merge-async` and the webhooks, the same in both API versions, and the GraphQL schema |
| gh | `gh pr merge --help`, pinned CLI 2.106.1, as in [its manual](https://cli.github.com/manual/gh_pr_merge): a branch with a queue enables auto-merge if the required checks haven't passed, and adds to the queue if they have. It sends `enablePullRequestAutoMerge` for both |

Third parties, each one party's report and not GitHub's word. The pages, GitHub's too, were read through a tool that summarises and quotes, so exact words are to be checked against the page before a card relies on them:

- _avoozl_: [1462](https://github.com/mtdowling/avoozl/pull/1462), a live run on a throwaway repository with its output: `merge-async`, enqueuing, a group of two, auto-merge, a refused push. The best there is.
- _chuggy_: [1272](https://github.com/kasofsk/chuggy/pull/1272), answers, states and reasons as an App reads them.
- _ejects_: [developing-today/code 2403](https://github.com/developing-today/code/issues/2403), a queue that threw everything out for a push restriction.
- _buildkite_: [Using GitHub merge queues](https://buildkite.com/docs/tutorials/github-merge-queue), a CI vendor's account of groups, pushes and failures.
- _bypass_, _bypass ignored_: community discussions [208718](https://github.com/orgs/community/discussions/208718), which tested merges, auto-merge and the queue with a bypass and relays GitHub's support, and [203926](https://github.com/orgs/community/discussions/203926).
- _creation_: [193295](https://github.com/orgs/community/discussions/193295); _classic_: [203246](https://github.com/orgs/community/discussions/203246); _bot feedback_: [58673](https://github.com/orgs/community/discussions/58673); _base_sha_: [41939](https://github.com/orgs/community/discussions/41939).
- _tunaos_: [2371](https://github.com/tuna-os/tunaOS/issues/2371); _pitboss_: [709](https://github.com/dev-skill-up/pitboss/issues/709); _fabrikant_: [399](https://github.com/didaskomathetes/fabrikant/issues/399); _cli_: [cli 8352](https://github.com/cli/cli/issues/8352). The direct merge refused.
- _cfagent_: [5570](https://github.com/Qunsultant/cfagent/issues/5570); _hive_: [20259](https://github.com/hivecommons/hive/pull/20259). Refusals to enqueue.
- _dure_: [3094](https://github.com/hebbianai/dure/pull/3094); _legion_: [6532](https://github.com/cybermonklabs/legion/pull/6532); _intent_: [8833](https://github.com/intent-hq/intent/issues/8833). `UNMERGEABLE` entries.
- _aether_: [874](https://github.com/3xDevOps/aether/pull/874); _axiom_: [329](https://github.com/Archright/Axiom/pull/329); _datanika_: [491](https://github.com/datanika-io/datanika-landing/pull/491); _joust_: [1809](https://github.com/WatchMeJoustMyFlags/JoustMania/issues/1809). Reasons and the timeline.
- _legion merge_: [9849](https://github.com/cybermonklabs/legion/pull/9849); _tico_: [2841](https://github.com/ticoteam/tico/pull/2841); _kenn_: [1381](https://github.com/kenn-io/forge/pull/1381). Webhooks and `updated_at`.
- _release-tools_: [165](https://github.com/Algorithmiq/release-tools/issues/165); _rig_: [113](https://github.com/hugoforte/rig/pull/113). The rule refused.
- _unprotectable_: [Merge queue branches can't be protected](https://joshcannon.me/2025/07/03/gh-mq-branches-unprotectable.html); _mergify_: [its docs on rulesets](https://docs.mergify.com/merge-queue/github-rulesets/).
