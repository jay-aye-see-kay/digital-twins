# Webhooks

Milestone 7 (decided 2026-12-21: webhooks before package registries, because they cut across every domain). Webhooks from the event stream: delivery to a consumer's URL, signatures, retries and redelivery, with the webhooks REST category (`orgs/webhooks`, `repos/webhooks`, `apps/webhooks`), which is later in [milestones scope](../../docs/milestones-scope.md).

Why now, and why before packages:

- A webhook is a view of the event stream, so every domain built before webhooks needs its payloads retrofitted (organisations, issues, git pushes, pull requests, checks). After this milestone, each new domain ships its webhook events with its REST and GraphQL, from the start.
- It unblocks twin-to-twin wiring without polling (a Buildkite twin learning of `push`, `pull_request`, `check_suite: requested` and `check_run: rerequested`), check suite rerequests (milestone 5), `auto_merge_enabled` (milestone 6), and triggering an Actions runner later.
- Outbound delivery is a design problem: retries, redelivery and timing on the simulated clock, deterministic and replayable, with outbound access under the test's control (deliveries recorded as events or as an outbox the harness drains; to be decided when scoped). Settle how the twin talks out before adding more surface.

Scope it like card 138 did milestone 5: scope rules, a domain doc, numbered cards, a capture card and a milestone check.

Write endpoints are no longer here: the twin takes writes now, by milestone ([writes now](../../docs/writes-now.md)). Pushes over git are events since card 114 ([pushes](../../docs/git.md#pushes)).
