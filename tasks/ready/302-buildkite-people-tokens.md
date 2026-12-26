# 302: Buildkite: who there is, and tokens

Depends on: 297, 298

## Goal and scope

`cmd/buildkite-twin` and `internal/buildkite`: organisations, users, membership, API tokens with scopes, as events, a projection and a story builder. `GET /v2/user`, `/v2/access-token`, `/v2/organizations`. Bearer tokens only; a missing scope's 403; `Link` pagination; both rate limits' headers and the 429.

The 32 MB cap on a body is in `internal/server`, not in the shared control plane: the second twin needs one too.

## Context

Card K2 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A token without `read_user` is refused in Buildkite's shape.
- [ ] A seed loads and saves to the same bytes.
- [ ] `/_twin` works as the GitHub twin's does.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
