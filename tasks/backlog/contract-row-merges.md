# Contract rows that merge without a hand

`cmd/contracts/contracts.txt` merges as the union of both sides' lines, which is right for two cards that each add a row. It is wrong for a row one card edits (its limitations, as a later card builds what it said was missing) while another card adds a row beside it: the union keeps the edited row, the old row and the new one, and `TestRegistry` fails with the name listed twice. The main session has removed the older by hand several times (the merge queue's rows, cards 257 to 260).

Measured on 2026-12-24 by making each of the 114 merges in the history again as a union: three left a name twice, four rows in all. Two rows were an edit beside an addition (the ruleset rows, main into card 235), where the union keeps the merge base's row with its newer version. Two were two edits of one row (the merge queue's at card 258, "Seed a ruleset" at card 226), where it keeps both sides' versions and the base's is gone.

**Taken: the first kind is fixed in `verify`.** `go run ./cmd/contracts merged`, verify's first step, drops the row a merge base has to the letter, while the merge is in progress (`MERGE_HEAD`) or is `HEAD` itself, and only where that leaves the name once and with the same test. Anything else is left, and the loader refuses it as before: the "listed twice" check is unchanged.

Left, and what blocks it:

- **Two edits of one row** need a person or a rule: neither version is the merge base's, and which sentence of each to keep is a judgement. What would make them rare is below.
- **A merge that is no longer `HEAD`** (a commit made on top before `verify` ran) isn't settled: the tool would have to guess which merge left the row, and a guess could drop a row someone meant. Run `verify` on the merge.

What would remove the rest:

- **Take the churn out of the row.** Most edits are to the last sentence of limitations, the list of what isn't built yet ("not webhooks, merge-async, auto-merge or HEADGREEN"), which every card of a milestone shortens. A row that says what it covers and what is believed, and leaves "not yet" to the domain doc's open questions, would rarely be edited after it lands. This is a rule for cards, with nothing to enforce it.
- **Limitations in a file of their own**, one per row, named by the test: two cards editing one then conflict as text, which is the honest answer, and adding a row touches the table alone. More files, and the report reads two places.
- **A merge driver** that knows a row by its name. It has to be configured in every clone and worktree, so a merge on a machine without it falls back to something else: not worth it for one file.
