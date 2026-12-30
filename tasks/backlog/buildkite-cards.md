# Buildkite cards

[The Buildkite twin](../../docs/buildkite.md) is the design. Card 249 made the list of its first slice, a backend that starts builds and hears of them, and all of it is done, as cards 297 to 330. What is left is what was never carded.

## Not carded, and why

- **Flow control** (`if`, `trigger`, `group`, matrix, parallelism, concurrency, intermediate builds, schedules): the next slice.
- **Who may do what** (teams, pipeline permissions): a design section first.
- **GraphQL**: with its own codegen card.
- **The link to GitHub**: with an engine card for two twins on one clock: one lock over both shells, and a step that finds the next due time in either before it moves the clock (shown to be missing in card 297's review). The outbox ([card 301](../done/301-split-webhook-outbox.md)) lacks for it: a method other than POST (updating a check run is a PATCH); an order kept for one commit if a status is tried again later (`pending`, `success`, `pending` was seen in a sketch), so either no retry or an order key; and a token fetched at the send, as headers are frozen when the call is caused.
- **The Stacks API, metrics, the Agent API, a real agent**: late milestones, the last from the agent's source.
- **Captures**: [what to capture](capture-buildkite.md), by role, for when the owner has [an account](../../docs/buildkite.md#evidence).
- **What Buildkite's own clients lack**: [a list](buildkite-client-gaps.md), from running them.
