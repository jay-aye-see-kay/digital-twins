# Which events' runs meet a required check

GitHub's page ["Troubleshooting required status checks"](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks) (read 2026-12-27) says that the checks of a workflow's jobs are evaluated for a pull request only if its run was for one of six events. The twin does so since card [338](../done/338-dispatch-workflow-runs.md), under a ruleset and under branch protection ([the rule](../../docs/actions.md#re-running)).

What is left needs a capture, with an admin ([A74](../../docs/actions.md#open-questions)): whether it holds under branch protection; whether the rollup, and so `gh pr checks`, leaves such checks out, as the pull request's page does; whether one that failed leaves the pull request `UNSTABLE`; and what GraphQL's `isRequired` says of one, which here goes by its name alone, as for an older run's.
