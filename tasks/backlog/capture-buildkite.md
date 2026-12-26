# Capture Buildkite

Needs an account: a new organisation on the Free plan and the roles of [Evidence](../../docs/buildkite.md#evidence), none of which there is yet. Slice 1 is built and can be rehearsed on the twin: [`examples/buildkite`](../../examples/buildkite/main.go), `go-buildkite` and `bk` run against both, so most of a sitting is these against `api.buildkite.com`, whole answers kept. No recording format or replay exists for this twin; the first card makes one, as [GitHub's](../../docs/fidelity.md). At 50 requests a minute.

The questions are [K1 on](../../docs/buildkite.md#open-questions). By role, and in the order of what they would change most:

1. **`owner-token`, reads alone**: each served `GET` once, for fields and nulls that no page shows (K1), dates (K18), the last page's links (K19, K24), the orders of lists (K30, K40), a query parameter nobody knows (K39), a build's ID in place of its number in each kind of address (K70), `view_teams`. About 60 requests.
2. **`narrow-token`**: a missing scope, an organisation that isn't its, a token revoked: the words and their order (K13).
3. **`owner-token`, writes**: pipelines and their refusals (K22, K29, K31, K33), a build with `author` as `{}`, a name alone and a stranger, `env` and `meta_data` of each type (K37), cancelling, rebuilding (K51), and an unblock with `?Fields=`.
4. **`agent-token`**, with a `buildkite-agent` on any machine: a build of [the example world's](../../docs/buildkite.md#the-example-world) `web`: its flaky tests retried by rule and by hand, whose jobs are read before and after (K47), a log before its job starts (K43), a timeout (K53), a cancelled job (K52), a block beside a failure (K38), uploads (K41, K49), an environment (K44).
5. **`hook`**, a receiver on the internet: the same build, every event asked for: the bodies whole (K11, K67), which are sent and when (K60 to K66, K68), and one that fails, for whether it is sent again (K7).
