# One row per event type: the columns left

> The two plain lists are a table now. The bump rules and the handlers, which are code, are still decided file by file.

Taken on 2026-12-25: [`internal/eventlog/typetable`](../../internal/eventlog/typetable/typetable.go) has a row per event type, in a file per domain, union-merged: `type | constants | webhook`. `webhook`'s silent types and reasons and `rest`'s lists of types reviewed against its constants are read from it, so `silent.go` and `constants.go`, which 22 and 24 of the 326 commits before it changed, are no longer edited for a new type. The commit that added the table has two tests showing its rows equal to the hand-kept lists; the next took the lists and those tests away.

Whoever adds an event type still decides, each in another file:

- which projection feature applies it (`TestEvery...EventTypeIsHandled`);
- its `updatedAt` bump rule (`TestEveryEventTypeHasABumpRule`, in `orgproj` and `prproj`), and the agreement suite's `bump_test.go`;
- the rule in each webhook family it causes, when its row says `family`;
- its line in a domain doc ([pull request events](../../docs/pull-request-events.md)).

Each is a decision someone has to make, and the tests that fail on a missing one are the point. The first three are code in the feature's own files (card 160), so a column could only say that the decision was made:

- **A `bump` column** (`none`, or the name of what moves) checked against the features' rules by `projection.Wire`. It would put the decision beside the others, and be a second copy of what the rule's code says: worth it only if the cell replaces the copy `TestUpdatedAtFollowsTheDoc` or `bump_test.go` keeps, and `bump_test.go` is the agreement suite's, whose mutation gate would need running.
- **The families a type is in**, in place of `family`. The catalogue could check them, and it would be one more list to keep beside each family's `Causes`.
- **AGENTS.md's list of union-merged lists** doesn't name the table yet (`.gitattributes` has it).

Risk: low for a `bump` column that is only checked, medium if a test's copy is derived from it. Measure first: how many commits change `bump.go` files and `bump_test.go` without their feature's handlers.
