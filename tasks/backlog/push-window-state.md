# Push window state

Card 032 hides a push from its pull requests for `push_visibility_delay` (`prproj/lag.go`, [consistency](../../docs/consistency.md#the-push-lag-captured)): the head, commits, files, counts, `mergeable` and the bump. Some of what the push changes is still at once in the window, where GitHub's would presumably wait for the push too (believed; no capture reads them inside it):

- a stale approval's dismissal (`DISMISSED` and `reviewDecision` show at once, dated at the push until it arrives: card 281);
- review threads' `isOutdated` and lines, recomputed against the new head;
- a review or comment made in the window takes the new head as its commit;
- `refs/pull/N/head` in clones.

And the window keeps one state back: a second push in it moves the moment, so the first never shows on its own, and a delayed bump (a review) in it is dropped. A queue of pending states would fix both. Worth it if a consumer polls faster than a push lands; a capture that pushes twice within a second, and reviews right after a push under dismiss-stale-reviews, would show what GitHub does.

More, found in review (2026-12-02):

- **`mergeable` hidden at the push.** `holdBefore` decides `before_conflicting` when the push happens: if `mergeable` was hidden until T (an earlier change's window) and T falls inside the push's window, reads between T and the arrival still show `null`, where the earlier change's result was known. Store `before_mergeable_hidden_until` with the before state and decide at read time, as `shownConflicting` does for the current one.
- **A base push in a head push's window.** It moves `before_visible_at` to the base push's arrival, but the head push's pending bump keeps the earlier moment, so `updatedAt` moves while the old head still shows.
- **A merge in the window** merges the head that hasn't shown yet: reads then show the pull request merged, with the old head and counts.
