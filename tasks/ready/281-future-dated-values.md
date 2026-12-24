# 281: Future-dated values

Depends on: 275

Some values are stored with a time after the event that made them and are readable from that event's tick, so a read can see a timestamp later than the clock's now. GitHub never shows a time it hasn't reached. Found in review (2026-12-02):

- **Repository set-up** (card 033, `orgdomain.SetupTime`): a new repository's `updated_at` and `pushed_at` are created + 2 s, and its default labels' `created_at` and `updated_at` created + 3 to 4 s (`prproj/labels.go`), all readable from the creation's tick. On GitHub the creation's answer comes after the set-up (new-repos: `Date` a second after `pushed_at`), so no read sees them early there; the twin's creation is instant.
- **Stale dismissals under the push lag** (card 032): `reviews.updated_at` of an approval a push makes stale is the push's arrival (P+2), readable at P.
- **A later edit moves it back**: a review edit at once inside that window sets `reviews.updated_at` to the edit's time (P+1), before the dismissal's P+2. prproj's bumps of a child have no `MAX`, so its `updatedAt` goes back.

Fix: hide each until the clock reaches it (a `*_visible_at`, as the push lag does), or date it at the event and make the set-up and dismissal times a read-time rule; and take the maximum where a bump can land before a pending one.

Also, `SetupTime` is a hard constant, unlike every other asynchronous rule: a test can't set it to 0. Make it a consistency setting (`repo_setup_delay`, default 2 s as captured), so a test can create a repository and push in the same second. The domain's refusal of a push before set-up (`prdomain.CommitsPushed.check`) would read the setting too.

## Done when

- [ ] An invariant test: after every event of the base world and each story, no read shows a time after the clock's now.
- [ ] A child's `updatedAt` never goes back.
- [ ] `repo_setup_delay` is a consistency setting, 2 s by default as captured, and 0 lets a test create a repository and push in the same second.
- [ ] [Consistency](../../docs/consistency.md) has the rule, each part captured or believed.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
