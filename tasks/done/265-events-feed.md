# 265: The events feed

Depends on: 250, 253, 264.

## Goal

`activity/events`: a consumer that polls a repository's, an organisation's or a user's events (`GET /repos/{owner}/{repo}/events` and its siblings), as older bots and dashboards do, reads them from the twin.

## Context

The feed is another view of the stream [webhooks](../../docs/webhooks.md) are made from, with payloads of its own (the pinned description's `event` schema, and GitHub's "GitHub event types" docs, which differ from the webhook payloads). Believed throughout. Read [rate-limits](../../docs/rate-limits.md) for ETags: the feed's `X-Poll-Interval` and conditional requests are how consumers poll it.

## In scope

- Decide and write down, in a domain doc section, how a feed item is derived: from the event log in the tick, as a webhook's notice is, frozen then. Its ID from the sequence, so order matches GitHub's tie-break.
- The operations of `activity/events` that the docs settle: the repository's, the organisation's, the public ones, a user's performed and received events, public and private by viewer. Which exist in each REST version, from the descriptions.
- The event types whose cause the twin has and whose feed payload the docs give (`PushEvent`, `PullRequestEvent`, `IssuesEvent`, `IssueCommentEvent`, `CreateEvent`, `DeleteEvent`, `ForkEvent`, `WatchEvent`, `MemberEvent`, `PublicEvent`, `PullRequestReviewEvent`, `PullRequestReviewCommentEvent`, `ReleaseEvent` only if releases exist: whichever apply). Another type is left out of the feed by name in the doc, with an open question, numbered from E1 in the new section.
- Pagination and caps as documented (the 30-day and 300-event limits, `per_page`), `X-Poll-Interval`, and ETags as the rest of the twin does them. The feed's documented delay is a [consistency](../../docs/consistency.md) toggle if cheap, else a question.
- Who sees what: a private repository's events only for those who can read it.

## Out of scope

Notifications, starring and watching operations beyond what exists, GraphQL (it has no feed), webhooks.

## Done when

- [x] A workflow test: a poller reads a repository's feed, gets a 304 with its ETag when nothing happened, and sees a push, a pull request opened and a comment in order after they happen; a reader without access gets what GitHub gives.
- [x] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [x] The doc section, linked from the index if it is a new doc.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 256 and 266.

## Outcome

`activity/events` serves a first slice, frozen in the tick from the rules webhooks are made from. The rules, what is left out and the questions are in [the events feed](../../docs/events-feed.md), a new doc. All of it is believed; the 30 days, the 300 events and `X-Poll-Interval` are from memory, not a pinned document (E10).

**Built.**

- Five of the nine operations, alike in both versions: a repository's, an organisation's, a user's, a user's public ones and everyone's.
- Eight types: `PushEvent`, `CreateEvent`, `DeleteEvent`, `PullRequestEvent`, `IssuesEvent`, `IssueCommentEvent`, `WatchEvent` and `PublicEvent`.
- `webhook.Stream`, which hands the catalogue's notices to a listener with no webhook. The outbox runs its rules through the same code.
- `events_delay`, a consistency setting for the documented latency, up to 6 hours.

**Refused or left out by name.** The network's events, an organisation member's and both received lists are a 501 (E13), as are an App on a private repository (E7), a page past the 300th event (E9), the feed of a repository made public for a viewer with only read (E6), and the feed of an organisation, a bot (E11) or a flagged user (E12). Reviews, review comments, forks, members and releases (E1), a repository made (E2), a tag moved (E3), a merge (E4) and a pull request whose fork is gone (E5) make no event.

**Compatibility.** `GET /_twin/consistency` ends with `events_delay`. Seeds load as before. In Go, a twin needs `twin.Config.Feed` (`rest.NewFeedItems()`) to have a feed; the binary sets it.

**Tests.** `TestPollEvents` is the workflow and the contract; `TestEventsFeeds`, `TestEventsFeedLimits` and `TestEventsFeedLeavesOut` cover who sees what, the limits, and both versions' schemas. In the agreement suite five reads joined the list of REST-only operations; what it selects, samples and skips of the rest didn't change.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
