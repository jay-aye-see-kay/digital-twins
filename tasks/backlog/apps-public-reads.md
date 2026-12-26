# An App reading a public repository without the permission

Each REST page's "fine-grained access tokens" part ends, for most reads, with "This endpoint can be used without authentication or the aforementioned permissions if only public resources are requested". Card 328 followed it for git data (`contents`), over REST and GraphQL ([who may read it](../../docs/domain-git.md#who-may-read-it)). For the rest, `installationGate` in `internal/github/rest/apps_auth.go` answers 403 "Resource not accessible by integration" whatever the repository's visibility, and GraphQL `FORBIDDEN`.

- The sentence is on the reads of issues, labels, milestones, assignees, comments, pull requests, reviews, checks, statuses and Actions' runs, and not on the lists of collaborators, a repository's teams or `administration`'s reads (read 2026-12-27). Give the operations table a way to say so; `publicContents` goes by the permission, as every read of `contents` has it.
- GraphQL's `gate.permitted` asks where a value is only for `contents`. Others need to know the repository of an issue, a pull request or a check.
- Tests that expect a refusal on `acme/api`, which is public, need `acme/ops`: the rollup's (`rollup_permissions_test.go`) most of all.
- Settle it with an installation token in the lab ([record-app-auth](record-app-auth.md)).
