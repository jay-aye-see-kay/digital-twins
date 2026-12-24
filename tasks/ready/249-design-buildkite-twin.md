# 249: Design a Buildkite twin

Depends on: none.

## Goal

A design the human can decide from in one read: what a Buildkite twin on this engine would be, its first slice, and the questions only he can answer. Not a decision, and nothing built.

## Context

[More twins](../ideas/more-twins.md) is an exploration from 2026-12-23 and 24 that keeps the options open, and [the backlog note](../backlog/buildkite-twin.md) is older. AGENTS.md names a Buildkite twin "on the same engine" as later work. The GitHub twin's designs for [packages](../../docs/packages.md) and [rulesets](../../docs/rulesets.md) are the pattern: a doc with sources, open questions, a scope, and a card list.

## In scope

- `docs/buildkite.md`, marked as a proposal: the surfaces (REST, GraphQL, the agent API, webhooks, the link to GitHub by webhooks and commit statuses), the model as causes and derived state, what the twin does by itself (dispatch, waits, timeouts on the simulated clock), a first slice a consumer could use, and what is refused by name.
- For each choice the exploration left open (same repository and binary or not, one log or two, twins talking over real HTTP, where the engine's seams are, how to run real jobs or not), the options, a recommendation with its reason, and what it costs to change later.
- Where the shape comes from without an official OpenAPI file, and what evidence would be: which Buildkite account, plan and tokens captures would need, as a list for the human.
- What the GitHub twin must have first (repository webhooks, `push` and friends: [webhooks](../backlog/webhooks.md)).
- `tasks/backlog/buildkite-cards.md`: the first slice's cards in order.

## Out of scope

Code, moving packages, any change to the GitHub twin. Slack.

## Done when

- [ ] The human's decisions are a numbered list at the top of the doc, each with a recommendation.
- [ ] Every fact about Buildkite names its page and the day it was read; nothing is called captured.
- [ ] `mise run verify` passes.
