# Token scopes beyond the personas'

Needs test org: new classic tokens with fewer scopes, approved by a person as personas (1Password, or a browser session as the persona).

Card 028 models what the persona tokens can show: `token_issued` carries scopes, every user's response has `X-OAuth-Scopes` and `X-Accepted-OAuth-Scopes` from a captured per-operation table, and GraphQL refuses `User.email`, `Organization.requiresTwoFactorAuthentication` and `Organization.pendingMembers` with `INSUFFICIENT_SCOPES` before it runs ([server](../../docs/server.md#token-scopes)). Every persona token has `repo`, `read:org` and `gist`, so the rest is still unknown:

- **REST enforcement.** What a token without `repo` gets on a private repository (404 like a stranger, or a 403 naming the scope), and without `read:org` on concealed members and memberships. No REST scope refusal has been captured: the persona 403s are permission refusals. The twin enforces no scope in REST.
- **GraphQL fields gated by `repo` or `read:org`.** Private repositories, `membersWithRole` for concealed members, `viewerPermission`: refused statically like `email`, filtered at execution, or answered as if public? Only the `user` and `admin:org` families are captured.
- **`public_repo` alone**, gh's narrowest repository scope, and a token with no scopes at all (`X-OAuth-Scopes: ` empty: believed).
- **`X-Accepted-OAuth-Scopes` on a 404 for operations never captured 404ing.** The twin omits the header there rather than guess (`internal/github/rest/scopes.go`).
- **Scope implications** (`repo` includes `public_repo`, `admin:org` includes `read:org`, `user` includes `user:email`) are from GitHub's docs, believed. A token with `write:org` but not `read:org`, or `user` but not `read:user`, would show them.
- **Under an abstract fragment.** Captured: `repositoryOwner { ... on User { email } }` and `node(id:) { ... on User { email } }` skip the check. Believed: everything beneath such a fragment is skipped, nested object fields included.
- **Order and cost.** Whether the node limit or the scope check comes first, and what a refused query costs beyond the 1 point every captured one cost.
- **OAuth headers on refusals the twin makes itself**: rate limits (primary and secondary), scripted faults, 401s. Captured only on API answers.
- **The persona whose scopes change.** GitHub reads scopes when the request arrives; a token's scopes can be edited in place. The twin's are fixed when issued (a `token_scopes_changed` write would model it).

Recording plan: a fresh classic PAT per persona with `public_repo` only, one with `repo` but no `read:org`, and one with no scopes; rerun `scripts/capture/scopes.sh` with each, plus a GraphQL pass over `repository`, `membersWithRole` and `viewerPermission`.
