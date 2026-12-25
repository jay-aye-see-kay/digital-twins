# 285: A declaration explains only what it was written for

Depends on: 281

## Goal

A divergence that a declaration wasn't written for shows as unexplained, and the report says what each declaration and the replay's own time shift cover.

## Context

Found by [card 281](../done/281-future-dated-values.md). Needs no account.

`contentsDeclarations` (`internal/fidelity/declarations_111_contents.go`) declares `pushed_at` out of order for the whole of five scenarios (`pr-bumps`, `edges`, `merge-gate`, `new-repos`, `review-extras`), with no steps named. Its reason is a contents write's second. In card 281 a change to a new repository's set-up times moved `pushed_at` at `new-repos` 003, 004 and 016, which are reads after a creation and no contents write, and the declaration covered them: the report would still have said 0 unexplained.

Card 281 also added [`sentAt`](../../docs/fidelity.md#writes) to the replay: a repository's creation is sent two seconds before its answer. It is the harness that moved, on a believed rule.

## In scope

- Give that declaration the steps its reason is about, and see what the report then says. What it then leaves unexplained is fixed or declared for its own cause.
- Measure how many declarations name a scenario and no steps, and for each whether its `Where` is narrow enough that only its cause can match. Narrow those that are too wide where that is cheap; list the rest in the Outcome or a backlog note.
- The signal for the future: a declaration that explained one set of steps in one run and another in the next. The report could print, per declaration, the steps it explained, and `verify` could fail when that set changes without the declaration changing. Build it if it is small and doesn't make every card regenerate a file; if not, say why and leave a note.
- The report says how many steps `sentAt` moves.

## Out of scope

- Any change to what the twin answers, and any edit to a recording.
- The capture of a repository's set-up ([note](../backlog/capture-repository-set-up.md)).

## Done when

- [x] `contentsDeclarations` names its steps, and breaking a new repository's `pushed_at` on purpose (as card 281's change did, then restored) shows as unexplained.
- [x] The Outcome has the count of declarations without steps and what was done with each kind.
- [x] The report shows how many steps the replay sends early.
- [x] [fidelity](../../docs/fidelity.md) says how a declaration should be scoped.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

A declaration now either names its steps or says why its cause is at every step, and a test holds each to it without a replay.

**The contents declaration.** Its five scenario-wide lines name the one exchange in each capture that first shows `pushed_at` after a contents write: `pr-bumps` 008, `edges` 005, `merge-gate` 080, `new-repos` 054, `review-extras` 005. Those were the only steps it explained, so the report left nothing unexplained: card 281 had already moved the replay (`sentAt`), and `new-repos` 003, 004 and 016 no longer diverge. `TestContentsWriteExplainsOnlyItsSteps` keeps the card's case: `pushed_at`, `updated_at` or `Last-Modified` out of order at those three steps is explained by no declaration, and 054 still is.

**Broken on purpose.** With a new repository's `pushed_at` made to read `created_at` after the set-up (`orgproj`'s `repoPushedAt`, restored, not in the commit), the report said 270 unexplained, 22 of them in `new-repos`, starting at `new-repos` 003 `body.pushed_at`. That break is wider than card 281's change was, which only moved the reads inside the set-up's two seconds; the test above is the exact case.

**The count.** Of 173 declarations, 30 named no steps.

- **10 were given steps**, the ones each explained in this replay: the five contents lines above; `new-repos`' signed `download_url` (020, 021, 043, 044); the two parallel-arrival lines (`ties`, 11 steps; `edges`, 15), whose `Where` matches IDs, bodies and times; the milestone bumped late (`issues-rest` 267); and `limits`' `rateLimit.resetAt` order (038). The last three kinds are about time or order, which the rule no longer allows without steps.
- **20 stay without steps**, each now with an `AnyStep` reason, because the cause is the value itself wherever it is read: a repository's `size` (4), `temp_clone_token` (1), `X-OAuth-Client-Id` (2), budget counts (3: `limits` twice, `root`), a minted token's redaction (1), `pin` before its rollout (5), GitHub's own commits' `verification` and `committer` (3), a comparison's `permalink_url` (1). None is of kind `order`.
- **One of those was too wide, and hid something.** `whereBudgets` was `body.rate.*|body.resources.*`, which takes a `limit` for a count. Narrowed to `used`, `remaining` and `reset`, it left 24 values unexplained in `root`: charlie's lower limits on twelve resources at its two reads of `/rate_limit` (023, 025), the flagged account's cause that `scopes` 140 and `org-users` 355 already declare. **Newly written declaration**: `causeFlagged`, `root` steps 23 and 25, `body.resources.<the twelve>.limit`, kind `value` (`declarations_044_root.go`). The twelve resources' names are now in one place (`whereFlaggedLimits`). No twin bug was found; nothing the twin answers changed and no recording was touched.

**The report** has two new lines under the totals: `sent early: 10 steps`, each a repository's creation over REST sent 2 s before GitHub's answer, with the steps (`new-repos` 2, 15; `org-writes` 54, 73; `org-writes-create` 4; `issues-graphql` 2, 3; `issues-rest` 2; `git-rest` 2, 3); and `declarations: 174, of which 20 name no steps`. `go run ./cmd/fidelity declarations` lists every declaration with the steps it explained (`Report.Explained`, which replaces `Used`), marked `~` when it names none.

**The signal.** Built as a rule, not a baseline: `Declared.CheckScope` and `TestDeclarationsNameSteps` (part of `check`) refuse a declaration that names no steps without an `AnyStep` reason, one with `AnyStep` and no `Where`, and one with `AnyStep` whose kind is `order` or `tie-order`. A declaration with steps can only explain fewer, so its set can't grow unseen. Not built: a committed list of each declaration's explained steps that `verify` compares. Every card that fixes a divergence or adds a capture changes some declaration's steps, so the file would be regenerated by most cards and read by none. What it would still catch, an `AnyStep` declaration reaching a new step, is in a [backlog note](../backlog/declaration-step-baseline.md), with two smaller leftovers: the two `AnyStep` declarations with no `Kind` (`verification`), and the parallel-arrival lines' wide `Where`.

**Unsure of.** The steps given to the parallel-arrival, `download_url`, milestone and `resetAt` declarations are the ones they explained when this card ran, not re-derived from the captures one by one; each matches what its reason names.

[Fidelity](../../docs/fidelity.md#scoping-a-declaration) has the rule. The card changes nothing in what the agreement suite selects, samples or skips: it touches `internal/fidelity`, `cmd/fidelity` and docs only.

`mise run verify` passes; fidelity 96.3% in total (5258 steps, 562699 values, 20959 diverged, 0 unexplained), every score as before the card, with 24 values moved from the budgets' cause to the flagged account's.
