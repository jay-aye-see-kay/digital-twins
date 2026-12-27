# 378: The design of a Slack twin

Depends on: 377

## Goal

The owner can accept or change a page in five minutes, and five agents can then build a Slack twin's first slice side by side without him deciding the basics again.

## Context

The fourth service ([more twins](../ideas/more-twins.md#slack)), headless: a person is an actor like any other. No captures can be made, so everything rests on Slack's documentation and is believed. The designs to follow in form are [Buildkite's](../../docs/buildkite.md) and [npm's](../../docs/npm.md), and the card lists [theirs](../backlog/buildkite-cards.md). Card 377 found where the shape comes from.

## In scope

- `docs/slack.md`: decisions for the owner first, each with a recommendation; the surfaces; scopes, pagination, rate limits and faults; the model as causes and derived state, with how a `ts` is made; what the twin does by itself; which events each cause owes to which app, over HTTP and Socket Mode; interactivity; how a person is played; a first slice; the relations that stand in for an agreement suite; refusals by name; what evidence needs.
- `tasks/backlog/slack-cards.md`: the engine's opening if any, slice 1 as cards with what each depends on, slices 2 and 3 as headings.
- `tasks/backlog/capture-slack.md`.

## Out of scope

- Any Go, any capture, any account.

## Done when

- [x] Each decision has a recommendation and why; the ones that most need an answer are named.
- [x] Each rule says what it rests on: a page, an SDK's source, belief, memory, or the twin's own choice.
- [x] The cards of slice 1 say what each depends on and which can run side by side.
- [x] `mise run verify` passes.

## Outcome

A design and two backlog files. No Go, no capture, no account: every rule is believed, and says what it rests on.

**Written**

- [`docs/slack.md`](../../docs/slack.md): eleven decisions with a recommendation each and the five that most need an answer; the surfaces; the Web API's conventions, scopes, pagination, rate limits and faults; the model, as causes by slice and what is derived, with IDs, `ts`, conversations, threads, edits and reactions; what the twin does by itself and what is only read off the clock (a `trigger_id`'s 3 seconds, a `response_url`'s 30 minutes); what is sent, as one rule (subscription, scope, membership) and a table of causes to event types, with the request's signature, retries, Socket Mode, interactivity, incoming webhooks, files and OAuth; how a person is played and what `/_twin` shows in a screen's place; a first slice of 21 methods and 6 event types, and why it stops there; slices 2 and 3; twelve relations that stand in for the agreement suite; refusals; evidence by role; fifteen open questions; sources, with how much of each page was read.
- [`tasks/backlog/slack-cards.md`](../backlog/slack-cards.md): one engine card (a held connection for the outbox, wanted by Socket Mode and not by slice 1), thirteen cards of slice 1 with what each depends on and which run side by side, slices 2 and 3 as headings.
- [`tasks/backlog/capture-slack.md`](../backlog/capture-slack.md): seven steps by role, reads first.

**Decided here, for the owner to accept or change** (all in [the page's decisions](../../docs/slack.md#decisions-to-make)): one listener; a person is an event and there is no UI; one workspace served, `team_id` everywhere, Grid refused; HTTP before Socket Mode; limits at the documented floor with no burst, and the real clock by default; `ts` from the event's time and the channel's last, not from the sequence; blocks validated strictly or refused, so slice 1 is text alone; search not planned.

**Found while reading**

- Slice 1 needs no opening of the engine: the outbox already keeps an answer's status, headers and body, which URL verification, `X-Slack-No-Retry` and redirects need, and a retry is a call owed for an attempt.
- Bolt refuses a request signed more than five minutes from its own clock (its source). With Buildkite's lesson of a consumer told to wait, that makes the real clock the default.
- Bolt filters out its own bot's messages by default, so Slack sends them, and the twin must.
- 31 errors are on all 384 methods' pages; the twin answers seven of them by itself.
- The dev shell has no Python, so the Python SDK isn't a consumer to test with yet.

**What is weakest.** Remembered, with nothing read, and marked so: what Slack does to a message's text (L15, the first thing to capture), the order of `conversations.replies` and a deleted parent (L8), IDs' letters (L7), what an unknown argument answers (L2), a `response_url` past its time (L10). The pages of Block Kit, of the objects and of the manifest weren't read; nor the Free plan's limits (L13).

**For other cards.** Nothing in `ready/` is made wrong. `tasks/ideas/more-twins.md` says no machine-readable description of Slack is known: card 377 found three.

The agreement suite selects, samples and skips what it did.
