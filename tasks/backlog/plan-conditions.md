# Conditions in a run's plan

[Planning a run from a file](../../docs/actions.md#conditions-a-plan-has-no-word-for) proposes it, with its replay and compatibility: `if` in a planned job, for what the five words of `when` can't say, and `outputs` in the report that ends a job. It comes before, or as the first part of, the card that starts runs from pushes and pull requests ([card 11](actions-cards.md)): without it that card refuses each file with `!failure() && !cancelled()`, a `needs.x.result` beside a status function, or a `needs.x.outputs.y` in a job's `if`, all common.

`workflowplan.Condition.Holds` is there and tested. What is left is the two fields and their checks in `prdomain` (`PlannedJob`, `CheckRunUpdated`, `runs`, `born` and `Stop.ends` once card 308 is in, `checkFollowing`), a column for each in `prproj`, and the story builder's words for them. Not beside another card that changes `actions_plan.go`.
