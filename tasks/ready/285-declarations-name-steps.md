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

- [ ] `contentsDeclarations` names its steps, and breaking a new repository's `pushed_at` on purpose (as card 281's change did, then restored) shows as unexplained.
- [ ] The Outcome has the count of declarations without steps and what was done with each kind.
- [ ] The report shows how many steps the replay sends early.
- [ ] [fidelity](../../docs/fidelity.md) says how a declaration should be scoped.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
