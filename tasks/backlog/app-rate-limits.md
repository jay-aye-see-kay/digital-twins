# App rate limits and budget controls

The twin's [rate limits](../../docs/rate-limits.md) give an App installation a user's budgets (5000 core and GraphQL points an hour), believed from GitHub's docs: no capture has an App persona.

- Capture with `ghtwin-app-writer`'s installation token: `GET /rate_limit`, a REST read and a GraphQL query, so the installation's resources, limits and headers are recorded. Add an App persona to `scripts/capture/lib.sh`.
- GitHub scales an installation's budget with repositories and users (up to 12,500 on github.com, 15,000 on Enterprise Cloud); model it if a consumer depends on it.
- Budgets can be overridden only through `twin.Config.RateLimits`. A `-rate-limit` flag or a `/__control/rate-limits` control (to set a small budget mid-test, or reset one) would let a black-box harness test its throttling without a fault rule. Budgets are request-derived state, not writes, as fault hits are.
