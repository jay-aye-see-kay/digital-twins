# 281: Future-dated values

Depends on: 275

Some values are stored with a time after the event that made them and are readable from that event's tick, so a read can see a timestamp later than the clock's now. GitHub never shows a time it hasn't reached. Found in review (2026-12-02):

- **Repository set-up** (card 033, `orgdomain.SetupTime`): a new repository's `updated_at` and `pushed_at` are created + 2 s, and its default labels' `created_at` and `updated_at` created + 3 to 4 s (`prproj/labels.go`), all readable from the creation's tick. On GitHub the creation's answer comes after the set-up (new-repos: `Date` a second after `pushed_at`), so no read sees them early there; the twin's creation is instant.
- **Stale dismissals under the push lag** (card 032): `reviews.updated_at` of an approval a push makes stale is the push's arrival (P+2), readable at P.
- **A later edit moves it back**: a review edit at once inside that window sets `reviews.updated_at` to the edit's time (P+1), before the dismissal's P+2. prproj's bumps of a child have no `MAX`, so its `updatedAt` goes back.

Fix: hide each until the clock reaches it (a `*_visible_at`, as the push lag does), or date it at the event and make the set-up and dismissal times a read-time rule; and take the maximum where a bump can land before a pending one.

Also, `SetupTime` is a hard constant, unlike every other asynchronous rule: a test can't set it to 0. Make it a consistency setting (`repo_setup_delay`, default 2 s as captured), so a test can create a repository and push in the same second. The domain's refusal of a push before set-up (`prdomain.CommitsPushed.check`) would read the setting too.

## Done when

- [x] An invariant test: after every event of the base world and each story, no read shows a time after the clock's now (but the initial commit's date, and a creation's own answer: below).
- [x] A child's `updatedAt` never goes back.
- [x] `repo_setup_delay` is a consistency setting, 2 s by default as captured, and 0 lets a test create a repository and push in the same second.
- [x] [Consistency](../../docs/consistency.md) has the rule, each part captured or believed.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

One rule: a tick dates what it makes at its event and keeps a later time in a column of its own, and a read takes the later time once the clock reaches it. Bumps then only move the event's side, so nothing goes back and none needs a `MAX`.

**The invariant tests**, written first and run on the code as it was. `TestNoStoredTimeIsLater` (`prproj`) looks at every column of every table after each event, with a list of the ones that may be later and why no read shows them. `TestNoReadIsLater` (`internal/world`) reads both APIs. Both run over the base world, every story and the lab. They found the card's three (repositories, default labels, a stale review's `updated_at`) and three more:

- An organisation's default issue types were dated 2 s after it. Fixed (`issue_types.made_at`).
- The stale dismissal's `review_dismissed` event, on the timeline and in REST's issue events, was dated at the push's arrival. Fixed (`issue_events.lands_at`).
- The initial commit's author and committer dates are the set-up's. **Not fixed**: the date is in the commit's SHA, so no read-time rule can hold it back, and hiding the commit would make a create followed by a clone look empty on a still clock. `repo_setup_delay: 0` avoids it. The API test reads no commits and skips `author` and `committer` for this.

No world has an `updatedAt` that goes back; `TestStaleDismissalIsDatedWhenThePushArrives` tells the card's case.

**What changed**

- Repositories have `set_up_at`; `updated_at` and `pushed_at` read as `created_at` before it. The two indexes by them are gone, as the sort is worked out at the read.
- The default labels read as made at `created_at` until the last is made, all ten together, so their order never changes on the way.
- `repo_setup_delay` is a consistency setting, 2 by default, read by the projection, the initial commit's date and the domain's refusal of an early push. A story sets it with `w.SetupDelay`.
- A creation's own answer (REST's 201, GraphQL's `createRepository`) still has the set-up times, so it can be 2 s ahead of the clock. The recordings require it: without it the replay had 16 unexplained divergences, as GitHub answers only once the set-up is done. The repository's `AsSetUp` does this and nothing else uses it.

**The replay changed too.** It sent every step at its answer's `Date`. A repository's creation over REST is now sent 2 s (`orgdomain.SetupTime`) earlier (`sentAt` in `internal/fidelity/replay.go`, [fidelity](../../docs/fidelity.md#writes)), because GitHub answers it only after the set-up. Without that, new-repos 003, 004 and 016, read within 2 s of the creation, showed `created_at` for `updated_at`, `pushed_at` and `Last-Modified`: nine values, which a declaration about contents writes happened to cover, so the report would still have said 0 unexplained. No recording or declaration was edited.

**A wart left**: on a clock that stands still, the creation's answer has `updated_at` 2 s on and a read straight after has it at `created_at`, so a consumer sees it go back between the two. Showing the later time in both breaks the card's rule, and the earlier in both contradicts the recordings.

**Believed**: what a read shows inside those seconds (dates at the creation; GitHub may have fewer labels or none), the dismissal's dates between the push and its arrival, and GraphQL's creation answering as REST's. [The capture](../backlog/capture-repository-set-up.md) would settle the first.

The card changes nothing in what the agreement suite selects, samples or skips. Two of its tests now wait for the set-up before they read a new repository's times (`TestBumpRulesThroughTheAPIs`, `TestRepoWritesReadBackAcrossAPIs`), as two in `internal/github/rest` do. Repository, label and issue type reads now depend on the clock through SQL. Every mutant's text still occurs in the file it names (a text check; the gate wasn't run).

`mise run verify` passes; fidelity 96.3% in total, 0 unexplained, and the report is line for line what it was before the card.
