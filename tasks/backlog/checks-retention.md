# Checks, runs and statuses that GitHub deletes

GitHub's pages on retention ([a repository's Actions settings](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository), read 2026-12-27) say that from 2026-10-01 check runs and suites, workflow runs and commit statuses, any App's, are deleted after the same 90 days as logs, and before that after 400 or more. A repository or an organisation can choose 1 to 90 days, or to 400 for a private one, for what comes after.

The twin does it for [logs](../../docs/actions.md#logs) alone, with the default. What is open:

- Whether it is so: the pages may be ahead of GitHub. [Public repositories](../../docs/public-ci.md) had runs of two months, and no older one was looked for. One anonymous list of runs `created:<` 100 days ago tells.
- What a rollup, a required check and a list then read, and what an ID answers: a 404 or a 410.
- By default or as a setting of the harness: a seed that tells years of runs would lose most of them.
- The retention as a setting (`actions/get-…-retention-settings…`), which logs and artifacts want too.
