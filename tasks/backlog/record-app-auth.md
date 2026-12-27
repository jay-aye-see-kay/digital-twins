# Record App auth

Needs test org: yes: the reader App's key from 1Password, and card 048's capture library for Apps.

Split from card [081](../done/081-apps.md), which modelled App authentication from GitHub's docs because card 048 wasn't done and no machine it ran on had the App key. Everything below is believed in the twin until a recording settles it ([server: Apps](../../docs/server.md#apps)):

- **The JWT's operations as the App:** `GET /app`, `GET /app/installations`, `GET /app/installations/{id}`, the three installation lookups (`/orgs/{org}/installation`, `/repos/{o}/{r}/installation`, `/users/{u}/installation`), with their bodies (the App's `permissions`, `events`, `installations_count`), and `GET /apps/ghtwin-app-reader` with a JWT and with the installation token.
- **The JWT's refusals:** an expired `exp`, one more than ten minutes away, an `iat` in the future, a bad signature, an unknown `iss`, the App ID against the client ID as `iss`, and a JWT on an operation that takes a token. Their messages and headers.
- **Making a token:** `POST /app/installations/{id}/access_tokens` bare and narrowed (`repositories`, `repository_ids`, `permissions`), its 201 body (`expires_at`, `repository_selection`, `repositories`), and the 422s for a repository or permission the installation doesn't hold. Revoking it (`DELETE /installation/token`) and the 401 after.
- **The token reading:** `X-Accepted-GitHub-Permissions` on each milestone 1 read (the twin's operations table is from GitHub's permissions page), what `allows_permissionless_access` looks like, and the token's `/user/...` 403s.
- **`GET /users/ghtwin-app-reader[bot]`** and GraphQL `node(id:)` of the App (`A_` ID) and its `App` fields, as the bot and as the owner.
- **The App's registration time** (`GET /app`'s `created_at`): the lab tells it a minute before the installation (`internal/fidelity/lab/app.go`).
- **A public repository without the permission** ([server](../../docs/server.md#apps)): with a token narrowed to `metadata`, `GET` of its issues, pulls, check runs, statuses and workflow runs, and the same over GraphQL by a field and by `node(id:)`; then of a private one. The twin serves the first and refuses the second.

The "not permitted" side needs the narrower App in [github-app-auth](github-app-auth.md).
