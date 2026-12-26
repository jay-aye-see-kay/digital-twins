# Which events' runs meet a required check

GitHub's page ["Troubleshooting required status checks"](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks) (read 2026-12-27) says that the checks of a workflow's jobs are evaluated for a pull request only if its run was for `push`, `pull_request`, `pull_request_review`, `pull_request_target`, `deployment` or `deployment_status`. Those of a `workflow_dispatch` run "do not appear in the pull request's checks section" and "do not satisfy a required status check in a branch ruleset". A merge queue needs `merge_group`.

The twin counts a run for any event ([the rule](../../docs/actions.md#re-running)). To settle: whether that holds under branch protection too, as the page names a ruleset; whether the rollup leaves them out; and whether a newer dispatched run hides an older one for a pull request.
