# A declaration that names no step hides what it wasn't written for

> Found by [card 281](../done/281-future-dated-values.md). Needs no account.

`contentsDeclarations` (`internal/fidelity/declarations_111_contents.go`) declares `pushed_at` out of order for the whole of five scenarios (`pr-bumps`, `edges`, `merge-gate`, `new-repos`, `review-extras`), with no steps named. Its reason is a contents write's second. In card 281 a change to a new repository's set-up times moved `pushed_at` at `new-repos` 003, 004 and 016, which are reads after a creation and no contents write, and the declaration covered them: the report would still have said 0 unexplained.

To do:

- Give that declaration the steps its reason is about, and see what the report then says.
- Measure how many declarations name a scenario and no steps, and for each whether its `Where` is narrow enough that only its cause can match. A declaration that matched a step in one run and a different set in the next is the signal: the report could print, per declaration, the steps it explained, and `verify` could fail when that set changes without the declaration changing.
- The same for [`sentAt`](../../docs/fidelity.md#writes), which card 281 added to the replay: a repository's creation is sent two seconds before its answer. It is the harness that moved, on a believed rule, so say in the report how many steps it applies to.
