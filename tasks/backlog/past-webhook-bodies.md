# Past webhook deliveries make a world load slower

Low priority (Jack, 2026-12-30): pick it up only if somebody notices.

## Context

Since [407](../ready/407-all-state-as-rows.md) a delivery's body is made with the write that causes it, also for what a world's history caused before it began. It was made when somebody asked for it.

- It costs about 0.3 ms a delivery in Buildkite's twin (34,000 of them: 20 s to load, for 9.4) and 1.2 ms in GitHub's. A world with no webhook pays nothing.
- It should hardly be met once [413](../ready/413-no-more-events.md) is done: a set-up script registers its webhooks last, and a snapshot has the bodies already.

## Idea

Make no body for a past delivery, and have the list of webhooks say so. That changes what the list shows of the past, so ask Jack first.
