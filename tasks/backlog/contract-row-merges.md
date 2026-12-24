# Contract rows that merge without a hand

`cmd/contracts/contracts.txt` merges as the union of both sides' lines, which is right for two cards that each add a row. It is wrong for a row one card edits (its limitations, as a later card builds what it said was missing) while another card adds a row beside it: the union keeps the edited row, the old row and the new one, and `TestRegistry` fails with the name listed twice. The main session has removed the older by hand several times (the merge queue's rows, cards 257 to 260).

The loader now says which cells of the two differ and how to find the older (the one the merge base has). That makes the fix quick; it doesn't remove it. What would:

- **Fix it in `verify`.** A script, run by `mise run verify` only, that for a name listed twice drops the row the merge base has verbatim (`git merge-base HEAD MERGE_HEAD` during a merge, `HEAD^1 HEAD^2` after), and leaves two new versions for a person. It needs the merge still to be findable, so it helps the session that merges, which is who has had to.
- **Take the churn out of the row.** Most edits are to the last sentence of limitations, the list of what isn't built yet ("not webhooks, merge-async, auto-merge or HEADGREEN"), which every card of a milestone shortens. A row that says what it covers and what is believed, and leaves "not yet" to the domain doc's open questions, would rarely be edited after it lands. This is a rule for cards, with nothing to enforce it.
- **Limitations in a file of their own**, one per row, named by the test: two cards editing one then conflict as text, which is the honest answer, and adding a row touches the table alone. More files, and the report reads two places.
- **A merge driver** that knows a row by its name. It has to be configured in every clone and worktree, so a merge on a machine without it falls back to something else: not worth it for one file.

Measure first: of the merges since card 240, how many needed the hand, and whether each was an edit beside an addition (the first idea fixes all of those) or two edits of one row.
