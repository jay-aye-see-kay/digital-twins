# Consistency settings

> How a harness turns on GitHub's delays through `/_twin/consistency`: a delayed `updatedAt` bump that is readable late and drops a second one, `mergeable` reading `null` after a change, and a push reaching its pull requests late, a new issue reaching the search index late, how long GitHub takes to set a new repository up, and the one setting that takes GitHub's REST issue lists' pull requests out. The settings are events, all but the set-up's are off by default, and each delay is fixed when the event it delays happens.

The twin is consistent by default and inconsistent on request ([AGENTS.md](../AGENTS.md)): every value is readable in the tick that computes it, unless a setting says to show it late the way GitHub does. These are the inconsistencies that make a sync miss something. A consumer's test turns them on to prove it doesn't.

## Setting them

```sh
curl -X POST localhost:8080/_twin/consistency -d '{"updated_at_delay": 10, "mergeable_delay": 3, "mergeable_push_delay": 1, "push_visibility_delay": 2, "search_delay": 5}'
curl localhost:8080/_twin/consistency   # {"updated_at_delay":10,"mergeable_delay":3,"mergeable_push_delay":1,"push_visibility_delay":2,"search_delay":5,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}
```

| Setting | Seconds that | Captured on GitHub |
| --- | --- | --- |
| `updated_at_delay` | a delayed cause's bump of the pull request's `updatedAt` waits before it is readable. A second delayed bump that arrives while one is pending is **dropped** | About 10 s, and the drop, for reviews, replies, dismissals and review comment deletes ([updatedAt](domain-pull-requests.md#updatedat)) |
| `mergeable_delay` | `mergeable` reads `null` (`UNKNOWN`) after the pull request is opened, reopened or given a new base, or its base branch moves | `null` 2 s after `created_at`, known by 3 s; about 2 s of `null` after a base move |
| `mergeable_push_delay` | the same once a push to its head or base branch reaches it, or a merge moves either | `null` for about a second after the push shows, then known (push-lag, pr-bumps, merge-gate); a few pushes took longer |
| `push_visibility_delay` | a push takes to reach the open pull requests whose head or base it moved: until then they read the old head SHA, commits, changed files, counts and `mergeable`, and no bump | 2 s after the push, all at once ([below](#the-push-lag-captured)) |
| `search_delay` | an issue or pull request, once opened, takes to reach the search index: until then `GET /search/issues` and GraphQL's `search(type: ISSUE)` don't find it; and a star or unstar takes to reach repository search's `stars:` and `sort=stars` ([below](#search)) | For stars, 1 to 6 s (search 082 to 088; the lab uses 5 from the search chapter on). For issues not seen: no capture shows it ([below](#search)) |
| `anonymous_cache` | GitHub's shared cache answers an anonymous REST read with an identical earlier read's answer ([below](#the-shared-cache)) | 7 s after a repository was made private, an anonymous read had the public answer of the read before ([below](#the-shared-cache)); its cache-control says `max-age=60` |
| `webhook_delay` | after its cause every webhook delivery is due ([webhooks](webhooks.md#faults-and-disorder)) | Not seen. GitHub's docs say that deliveries may be late |
| `events_delay` | an event takes to reach the [events feed](events-feed.md#reading-it) | Not seen. GitHub's description says 30 s to 6 h |
| `repo_setup_delay`, **2 by default** | GitHub takes to finish creating a repository: its `updated_at`, `pushed_at` and initial commit are then, and nothing can be pushed to it before ([below](#repository-set-up)) | 1 to 3 s, over six repositories |
| `workflow_run_delay` | the runs of workflow files take to come after a push, or whatever else starts them, with their checks: until then there are none ([below](#workflow-runs)) | That there are seconds without a check on a new head: from memory, not captured, nor how many |
| `issue_lists_exclude_pulls` (a boolean) | leaves pull requests out of REST's four issue lists ([below](#issue-lists-and-pull-requests)) | GitHub never does: its lists always have them (every recording) |

`POST` appends a `consistency_set` event and answers as `POST /_twin/events` does. A field left out keeps its value, `at` schedules the change, and the delays run from 0 to 3600 seconds, `events_delay` to 21600. `GET` answers the settings in force at the clock's now. Only the harness (`twin`) may cause the event, so a seed line works too: `{"actor":"twin","type":"consistency_set","payload":{"updated_at_delay":10}}`. A story sets them with `w.Delays(consistdomain.Settings{...})`, and `repo_setup_delay` with `w.SetupDelay(seconds)`.

## How they behave

**The delay is fixed in the tick.** A system reads the settings when it applies the event it delays, and writes down when the value becomes readable. Changing a setting later doesn't move a value that is already waiting, and a rebuild from the log gives the same projection (`TestDelaysAreFixedWhenTheEventHappens`).

**Hiding is a visibility rule, not a background job.** Nothing runs when a delay ends. Each read is made at the clock's now (`projection.ReadNow`), and it compares now with the time the tick wrote down ([projection](projection.md#reads-see-only-what-is-visible)). So a manual clock moved past the delay shows the value with no event in between, and a wall clock shows it on time.

**No read shows a time to come.** A tick that dates something later than its event keeps that time in a column of its own, and a read takes it once the clock reaches it; before, the value has the event's time. An edit in between moves the event's side only, so `updatedAt` never goes back. Two tests hold every feature to it, over the base world, every story and the lab: `TestNoStoredTimeIsLater` (`prproj/shards/worlds`) fails on any column that holds a time after its event and isn't listed there with why no read shows it, and `TestNoReadIsLater` (`internal/world`) reads both APIs after each event. An expiry or a due date is a time to come and says so. Two things break the rule, both of [a repository's set-up](#repository-set-up): the initial commit's date and the creation's own answer.

**Delayed bumps** (`prproj/bump.go`): a pull request row keeps its readable `updated_at`, plus `pending_updated_at` and `pending_visible_at`.

- A delayed bump with nothing pending becomes pending, readable at its time plus the delay.
- A delayed bump while one is pending is dropped: the pull request keeps the earlier time, which is how a sync windowed on `updatedAt` misses a review on GitHub.
- A bump at once (a comment, a label) supersedes a pending delayed one, which is never later than it, so the readable value never goes back. A push's bump on its way (below) is later than it, so it stays pending.
- A child's own bump in the same rule is at once either way (a dismissed review's `updatedAt`), as captured.
- Lists ordered by `updated` sort and build cursors on the readable value, so for the window a pull request sorts by its stale time, as on GitHub.

**`mergeable`** (`prproj/mergeable.go`): an open, a reopen, a new base, a head move or a base move makes the test merge again and sets `mergeable_hidden_until`. Until then `mergeable` is `null` on REST and `UNKNOWN` on GraphQL, `potentialMergeCommit` is null and REST's `merge_commit_sha` is what [Mergeability](domain-pull-requests.md#mergeability) says. After it, the value is the new test merge's. A head push that leaves a known conflict hides it too, for one read on GitHub (merge-gate 124). The time a move takes effect is `movedAt`: the event's, plus the push lag for a push.

**The push lag** (`prproj/lag.go`): a push reaches the open pull requests whose head or base it moved `push_visibility_delay` after it. The tick does all the work, as for the other delays, and keeps what a read before the push saw: the pull request row's `before_` columns (head SHA, merge base, counts, `mergeable` and `merge_commit_sha` as read then) and the `pull_commits_before` and `pull_files_before` tables, readable until `before_visible_at`. Until then a read has the old head, commits, files, counts and `mergeable`, and REST's whole diff and patch of the old range. From then it has all of the new at once:

- `updatedAt` is that moment (the push's bump is pending until then, in the delayed bump's slot, and a comment in between doesn't drop it);
- `mergeable` is `null` for `mergeable_push_delay` from that moment, then the new test merge's, for a head and a base push alike;
- stale approvals are dismissed with that moment as their `updatedAt` (captured: review-decision, the dismissed review's `updatedAt` is the pull request's after the push) and their `review_dismissed` event's time (believed: the same moment). The dismissal itself shows at once ([left](#the-push-lag-captured)), dated at the push until that moment (the twin's own: no capture reads it inside the window).

A second push before the first arrives keeps the first's before state and moves the moment to its own: the twin keeps one state back, not a queue, so the first push never shows on its own. Clones, branches and the repository's `pushed_at` see the push at once, as on GitHub (the contents and refs APIs answered with it).

## Repository set-up

GitHub answers a repository's creation only once it has set it up, so on GitHub no read comes before (captured, new-repos: the answer's `Date` is a second after its `pushed_at`). The twin's creation is instant, so a read can. `repo_setup_delay` is how long the set-up takes, fixed in the tick that creates the repository:

| What | Its time | Before the clock reaches it |
| --- | --- | --- |
| `updated_at`, `pushed_at` | `created_at` + `repo_setup_delay` (captured: 1 to 3 s over six of the lab's repositories, empty ones too) | `created_at`, or a later change's time for `updated_at` |
| The initial commit | The same (captured: new-repos) | **Its own date, which is to come** |
| The ten default labels | Five a second after the set-up, five a second later (captured twice: 1 to 3 s after `pushed_at`, new-repos) | The repository's `created_at`, for all ten until the last is made, so they keep their order |
| A push or a contents write | From the set-up on | Refused, with the setting and the way on in the message: a 501 of the contents API and of `createCommitOnBranch`, a declined push |

**A clock that steps waits for it.** On the default clock, and on any that steps with each write, the creation's own write steps until the set-up is over (`eventlog.Taker`), as GitHub's answer comes then. So the next write is taken: with steps of a second and the default 2 s, it is 2 s later, not 1. It has no part in the other rows of this section: they are for a clock that stands still or runs by itself, steps of 0 among them, and for a creation told with a time of its own (`at`).

With 0 all of them have `created_at`, and a push can come in the same second. A copy of a template is made at once whatever the setting; its labels follow as above, from its creation. A fork has neither a set-up nor labels.

It is the one delay that is on by default, because the order it gives (`created_at`, then `pushed_at`, then the labels) is GitHub's in every recording. The dates shown before are the twin's own, believed only in that GitHub shows no time to come: on GitHub the labels may be missing in those seconds. The twin lists them at once, because on a manual clock a consumer that creates a repository and labels an issue would otherwise wait for ever.

An organisation's three default issue types are the same, 2 s after it (captured once: issues-rest) whatever the setting.

**The exceptions.** The creation's own answer has the set-up times at once, because GitHub gives it when the set-up is done (captured: every 201 has `pushed_at` and `updated_at` after `created_at`; GraphQL's `createRepository` is believed the same). A read just after it, before the clock moves, has `created_at` for both, and so has the `repository` webhook's `created`, on any clock (twin).

The initial commit's date is part of its SHA, which has to be the one a later read has, so no read-time rule can hold it back: for `repo_setup_delay` seconds the commit reads as made in the future. Hiding the commit instead would make a new `auto_init` repository read as empty until the clock moves. A harness that minds sets 0.

Open: what a read between the creation and the last label shows on GitHub ([to capture](../tasks/backlog/capture-repository-set-up.md)).

## Workflow runs

With 0, the default, [the runs that an event starts](actions.md#what-a-workflow-file-starts) are there with the event. A bot that pushes and then asks "is everything green?" always finds the queued checks, which hides what it does when it finds none. With `workflow_run_delay` at 5 it finds none for 5 seconds: no run, no check, no delivery of either, a rollup that is null, and a required check that is still expected.

- **They are made late, not hidden.** The clock brings an event, `workflow_runs_due` (`of`, the sequence of the event they are for), that they follow, so their `created_at` is that time, and `next_due` in `GET /_twin/status` says when ([`actions_held.go`](../internal/eventlog/prdomain/actions_held.go)).
- **They are of what was**: the commit, the files, the filters and `github.event` as the event left them, whatever comes in between.
- **What stops them meanwhile**: the workflow turned off, [the switch](actions.md#the-switch), the repository deleted, or somebody telling of the run.
- **What can't be started is missing only then**: `GET /_twin/actions` and the header say nothing before.
- **A dispatch's and a schedule's runs come at once**: the answer to the first can name the run, and the second has a time of its own.
- It is apart from `push_visibility_delay`, which is how long the pull request shows its old head. For a new head without checks, that one has to be the shorter.

## Issue lists and pull requests

REST's issue lists hold pull requests as issues, each with a `pull_request` object: `GET /repos/{o}/{r}/issues`, `GET /issues`, `GET /user/issues` and `GET /orgs/{org}/issues`. GitHub does it in every recording (`issues`, `issues-rest`), and a consumer has to filter them out, which is the inconsistency AGENTS.md lists as a toggle. Its two settings:

- **`issue_lists_exclude_pulls: false`**, the default: the lists have pull requests, as GitHub's. This is the one setting whose zero is GitHub's behaviour and not the consistent one, because the fidelity replay scores the twin against the recordings, and a consumer's own end-to-end assertions have to pass against both the twin and the test org.
- **`issue_lists_exclude_pulls: true`**: the four lists hold plain issues only, as a consumer that never met the quirk would expect. It is the twin's own, not a mode GitHub has, and no capture shows it; it exists so a test can tell code that filters pull requests from code that relies on the lists not having them.

Like the other settings it is an event and applies to reads at the clock's now (a read doesn't depend on when the event it hides happened, since nothing is fixed in a tick). It changes only the lists: `issues/get` of a pull request's number still answers with the pull request as an issue (GitHub's answer, captured), `open_issues_count` and a milestone's counts keep counting them, and GraphQL's issue connections never held them. A harness that wants the twin to behave as GitHub does leaves it off; the replay never turns it on.

## Search

`search_delay` makes a new issue, or a pull request, searchable that many seconds after it is opened: the tick that opens it writes `issues.search_visible_at` (its time plus the setting then in force), and `prproj.Reader.SearchableIssues` leaves out the rows the clock hasn't reached, as a read of a delayed `updatedAt` does. So a test turns it on, opens an issue, searches (and finds nothing, over REST and GraphQL alike), moves the clock and searches again. Everything else reads the issue at once: its page, the repository's lists and GraphQL's `Repository.issues`, which GitHub reads from the database, not the index.

- **Stars lag repository search too.** The `star_index` system gives a repository a new indexed star count, readable `search_delay` seconds later, whenever its live count changes, whatever changed it (a star, an unstar, a block, lost access), and repository search's `stars:` and `sort=stars` read the newest one the clock has reached (`orgproj.Reader.IndexedStars`). The item's `stargazers_count` is read live, as GitHub's was: a search in the second of alpha's unstar still matched `stars:>=1` with `stargazers_count` 0 (search 087). Captured: a search in the second of the star didn't find sandbox-a, one 6 s later did, and one 31 s after the unstar didn't. The lab sets 5 s from the search chapter on; the issue scenarios before it keep 0.
- **Edits are searchable at once.** The twin keeps no earlier version of an issue to search instead, so a closed issue is `is:closed` as soon as it is closed, where GitHub's index may still call it open. A delay on edits would need that history.
- **Labels aren't delayed.** `GET /search/labels` reads the label table: nothing shows a label search lagging.
- **Not seen.** `issues-rest` calls the search "the index lags writes", but its answers don't show a lag: the first pass's search found bravo's first issue and none of admin's six minutes after they were opened, and the second pass, six minutes later still, found one more of bravo's and again none of admin's. The missing issues are the ones GitHub also leaves out of the repository's lists (`causeListHidden`), for a reason the captures don't show, so the twin's default is no delay, and the length of a real lag is for the test org to measure (Outcome).

## The shared cache

GitHub tags an anonymous read `cache-control: public, max-age=60`, and serves it through a shared cache. In `org-writes-repo-1`, admin made `cap-writes` private (015), and an anonymous `GET /repos/ghtwin-lab/cap-writes` 7 s later (016) got the public 200 of the read before the change (013): the same body, `Date`, weak `ETag` and `Last-Modified`. Its `x-ratelimit-used` was one more than 013's, and its request ID was new.

`anonymous_cache` is that, in `internal/server/cache.go`. While it is on, the server keeps each anonymous GET's public answer, keyed on its URL, `Accept` and `X-GitHub-Api-Version`. An identical anonymous GET within that many seconds of it runs as usual, spending its caller's budget, then answers the kept status, headers and body, with its own `X-RateLimit-*` and `X-GitHub-Request-Id`. The kept `Date` is thus the earlier moment, as on GitHub ([the clock's](server.md#concurrency)). A rate-limit refusal is the request's own. Unlike the delays, nothing is fixed in a tick: what the cache holds depends on the requests served, as the fault rules' counts do, so it lives under the twin's lock in the order requests are served, and is empty when the twin starts. The lab turns it on at 60 s, the `max-age`.

Not shared: a read with credentials (`private`), a conditional request (its 304 is the caller's), any write, and GraphQL. Believed, not observed:

- whether the key has the `Accept` and version headers in it;
- whether every route is cached: only `repos/get` has been seen;
- whether a write flushes it early: 7 s on, it hadn't.

## Evidence and what isn't modelled

The [fidelity replay](fidelity.md) runs the lab world with GitHub's values (10, 3, 1 and 2). They explain the delayed-review lag in `pr-bumps` and `review-decision`, and the push lag in `push-lag`, `pr-bumps`, `review-decision`, `merge-gate` and `forks`. Turning any delay off in the lab fails the replay with unexplained divergences, so the declarations can't hide a regression.

### The push lag, captured

`push-lag` (2026-12-02) pushes three times through the contents API to sandbox-a #9 and reads it back to back on REST, GraphQL and REST's `/commits`. Times are each read's `Date`, against the push's moment `P`: the repository's `pushed_at` after it, which was the commit's date in all three (04:03:56, 04:04:17, 04:04:39; the third answered a second later, at :40).

| Read | Push 1 | Push 2 | Push 3 | What it had |
| --- | --- | --- | --- | --- |
| REST `pulls/9` | P+1 | P+1 | P+1 | everything old: `head.sha`, `commits`, `additions`, `updated_at`, `Last-Modified`, `mergeable` (`null` after push 1, `true` after 2 and 3, with the old `merge_commit_sha`) |
| GraphQL | P+2 | P+2 | P+2 | everything new: `headRefOid`, `commits.totalCount`, `additions`, `updatedAt`; `mergeable` `UNKNOWN` |
| REST `/commits` | P+3 | P+2 | P+3 | the new commit |
| REST `pulls/9` | P+3 `true` | P+3 `true` | P+3 `null` (GraphQL `MERGEABLE` at P+4) | new head and counts, and the new test merge once known |
| `updatedAt` | P+1 | P+1 | P+2 |  |

Each field moved with the others: no read had the new head with the old counts, commits or `updatedAt`, or the reverse, so REST and GraphQL disagreed only by when they were read. `changed_files` stayed 1 (the same file each time). So the rule is one moment for all of it, 2 s after the push, with `mergeable` known a second later. The other pushes agree:

- `pr-bumps`: the contents push (03:50:03) read old at P+1 and new at P+2 with `updated_at` P+1 and `mergeable` `null`, `true` by P+5; the force push (03:50:37) read old at P+1, its bump P+1, and even the repository's `pushed_at` was still the earlier push's (declared).
- `merge-gate`: the head push (04:03:12) read old at P+1 and new at P+2, `updatedAt` P+2, `UNKNOWN` once, then the known conflict again at P+3. The two base pushes (04:02:03, 04:02:34) read the old `mergeable` at P+1, unknown from P+2 (once at P+1, on GraphQL) and the new test merge at P+4 and P+3.
- `review-decision`: `updatedAt` P+2 and P+1; `forks`: P+2.

`updatedAt` was P+1 for four pushes and P+2 for four, but never read before P+2: it lands in the second before reads see it. The twin's whole-second clock makes it P+2, where it shows; the replay compares timestamps' order, which is the same.

The lab tells each push at its `pushed_at` (`contentsPush`), not at the contents API's `Date`. That is the commit's date or the answer's, about evenly (push-lag and merge-gate's first base move the commit's; merge-gate's second, review-extras and new-repos the answer's).

What is left, declared:

- **The `mergeable` window varies.** After push-lag's first two pushes, merge-gate's head push and its second base move it was known a second after the push showed; after the first base move two. pr-bumps' Git Data pushes were still `UNKNOWN` 4 s after the push, review-decision's `null` 6 s after, the fork's 8 s after, and push-lag's third a second later than its others. The lab's 1 s fits the most reads.
- **Reads inside a second.** merge-gate 081 read `UNKNOWN` on GraphQL in the second its REST read still had the old value, and 051 `null` a second after the other base move's window. push-lag 009, the first read of #9 since it opened, had `null` where later pushes kept the old value (believed: GitHub works `mergeable` out when first asked).
- **Not hidden in the window**: a stale approval's dismissal (it shows at once, dated at the push until the arrival), review threads' `isOutdated` and current lines, a review comment's diff `position`, a review's or comment's commit, and `refs/pull/N/head` in clones all follow the new head in the push's tick. A delayed bump (a review) while a push is on its way is dropped, as one is while another delayed bump is pending. Another change to the pull request's git state in the window (a base edit) shows when the push does. A merge moves its branches' pull requests at once: no capture shows a lag.
- **The sort key's own lag** (`ties` steps 18 and 19). Three pull requests bumped by comments in one second: one sorted by its old time for a few seconds while the other two sorted by the new one. That's an index catching up unevenly, and no rule reproduces it deterministically. It stays declared. A consumer's test can get a sort on stale values with `updated_at_delay`.
- **Writes that straddle a second** (a review whose `updatedAt` is a second after its `createdAt`) stay declared as GitHub's asynchronous writes.
- **Search lag** for users and repositories ([backlog](../tasks/backlog/search-extras.md)); issue search's is [above](#search).
