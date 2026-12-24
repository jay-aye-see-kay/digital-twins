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

- [ ] A workflow test: a poller reads a repository's feed, gets a 304 with its ETag when nothing happened, and sees a push, a pull request opened and a comment in order after they happen; a reader without access gets what GitHub gives.
- [ ] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [ ] The doc section, linked from the index if it is a new doc.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 256 and 266.
