# A baseline of what the any-step declarations explain

From [card 285](../done/285-declarations-name-steps.md). Needs no account.

A declaration that names its steps can only explain fewer of them, so it can't quietly take a new bug. The ones marked `AnyStep` (a repository's `size`, `temp_clone_token`, budget counts, `pin`, GitHub's own commits, `X-OAuth-Client-Id`) can still grow: a new step that diverges in the value they name is explained with no one looking. Their `Where` is the guard, and card 285 found one that was too wide (budgets took a flagged account's lower `limit` in `root`).

Card 285 didn't build the signal the card asked about, a committed list of the steps each declaration explained that `verify` compares. It would be rewritten by every card that fixes a divergence or adds a capture, since each changes some declaration's steps, and a file every card regenerates gets regenerated without being read. `fidelity declarations` prints the list on request instead.

What could still be worth it:

- A baseline for the `AnyStep` declarations only, and only of growth within a scenario already replayed: a fix shrinks a set, which needs no review, and a new capture adds a scenario, which is reviewed anyway. Measure first how often that would have fired over the last cards.
- `Kind` on the two `AnyStep` declarations that have none (GitHub's signed commits, `body*commit.verification*`): a time under `verification` out of order would be theirs. Splitting them by kind needs the kinds they explain now.
- The parallel-arrival declarations (`ties`, `edges`) name their steps now but match IDs, bodies and times of any kind there. The steps are the ones they explained when card 285 ran, not re-derived from the captures; [replay-parallel-arrival](replay-parallel-arrival.md) would remove them.
