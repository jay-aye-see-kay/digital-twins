# Token lifecycle

Tokens are `token_issued` writes (card 008). Card 081 added `token_revoked`, the one-hour installation-token expiry and an installation token dying with its installation. A user's token still never expires, and a consumer's handling of that is worth testing.

- A user's token expiring or revoked mid-sync (a fine-grained or OAuth token's expiry, the harness's `token_revoked` for a user's token, and GitHub's revoking a user's token via the API, which isn't modelled), so a consumer sees 401 "Bad credentials" and has to recover.
- Scopes are done for classic tokens as far as the personas show them (card 028); what's left is in [token-scopes](token-scopes.md), [fine-grained-tokens](fine-grained-tokens.md) and [github-app-auth](github-app-auth.md).
- A classic PAT against an OAuth app's token: both send `X-OAuth-Scopes`; only an OAuth app's sends `X-OAuth-Client-Id` (believed: the personas' gh tokens are OAuth app tokens, so a PAT's headers aren't captured). `token_issued` takes the client ID as optional for this.
- Basic auth with a token as the password, which GitHub accepts and the twin answers with 401 `Requires authentication`.
- What GitHub returns for a malformed header like a lone `Bearer` (only `Bearer ` with a trailing space and an empty token were observed).
