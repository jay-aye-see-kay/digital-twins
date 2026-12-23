# Rulesets

GitHub's newer way to protect branches and tags, beside branch protection. In milestone 6 but not carded: `later` in `internal/scope` until the card that scopes it (19 REST operations: `repos/rules`, `repos/rule-suites`, and the same for `orgs/`, which need a paid plan; `RepositoryRuleset` and its rules and bypass actors, and three mutations).

What makes them different ([about rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets), read 2026-12-23): any number apply at once and combine, the strictest version of each rule winning, together with branch protection; up to 75 a repository; targeted by include and exclude patterns, `~DEFAULT_BRANCH` and `~ALL`; an enforcement status (active, disabled, evaluate on Enterprise); bypass actors that are roles, teams and Apps, "always" or "for pull requests only"; readable by anyone who can read the repository; and every evaluation is kept as a rule suite.

What [branch protection's model](../../docs/domain-branch-protection.md) leaves open for it:

- The blocks and violations are pure functions of a list of settings, so a ruleset is a second source of the same list. The refusals' words differ (believed `GH013: Repository rule violations found`, no source read), so a violation needs to say where it came from.
- The effective rule is one per branch; rulesets need all that match. `GET /rules/branches/{branch}` is that list, for a branch that needn't exist, without protection's own rule.
- An App as a bypass actor is explicit there, which avoids B13.
- `merge_queue`, `workflows`, `code_scanning` and the metadata patterns are rules the twin has no domain for: refuse the ruleset that has one.

First useful slice: a repository's rulesets with `pull_request`, `required_status_checks`, `deletion`, `non_fast_forward`, `required_linear_history`, `creation`, `update`, and bypass actors.
