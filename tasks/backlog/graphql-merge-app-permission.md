# The merge and update-branch App permissions

The two APIs disagree on what an installation token needs, though `mutationWrites` ([mutation.go](../../internal/github/graphql/mutation.go)) says its merge mutations are as REST's. [GitHub's permission table](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps) (read 2026-12-22) lists the merge under Contents and update-branch under Pull requests, both at write.

| Write | REST (`accepted_permissions.txt`) | GraphQL (`mutationWrites`) | GitHub's table |
| --- | --- | --- | --- |
| Merge | `contents=write` | `pull_requests=write` | `contents=write` |
| Update branch | `contents=write` | `pull_requests=write` | `pull_requests=write` |

So the merge mutation and REST's update-branch look wrong. No bot can do either yet, so only the refusal differs (the integration's, or "not implemented"), and `X-Accepted-GitHub-Permissions` on update-branch. Settle it before either is opened to Apps. Found by card 150; see [App writers](../../docs/app-writers.md).
