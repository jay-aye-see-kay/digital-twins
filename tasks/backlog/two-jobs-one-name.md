# Two jobs of one name in a workflow run

A plan with two jobs of one name is refused by name, as is one whose `matrix_name` is another job's name. GitHub takes it, and lists both, each with its ID ([seen](../../docs/public-ci.md#actions), file 014). What isn't known is what else shows of them ([A10](../../docs/actions.md#open-questions)): `filter=latest` and the rollup take the latest run of each name in a suite, which would hide one, perhaps the one that failed, and a required check of that name might ask for either or both.

The plan, the events and the state of a run already tell jobs apart by their place in the plan, so what is left is the reads by name (`prproj`'s `checkRuns`, `gateReports` in `prdomain`, the story builder's `Job`), once [a capture](capture-actions.md) says what they should answer.
