# An App reading a public repository without the permission

Each REST page's "fine-grained access tokens" part ends, for most reads, with "This endpoint can be used without authentication or the aforementioned permissions if only public resources are requested" (read 2026-12-26 for Actions' runs, jobs and workflows; the same sentence is on others). `installationGate` in `internal/github/rest/apps_auth.go` answers 403 "Resource not accessible by integration" whatever the repository's visibility.

- Read which pages have the sentence, and give the operations table a way to say so.
- See whether GraphQL does the same, since agreement compares them.
- Settle it with an installation token in the lab ([record-app-auth](record-app-auth.md)).
