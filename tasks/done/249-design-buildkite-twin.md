# 249: Design a Buildkite twin

Depends on: none.

## Goal

A design the human can decide from in one read: what a Buildkite twin on this engine would be, its first slice, and the questions only he can answer. Not a decision, and nothing built.

## Context

[More twins](../ideas/more-twins.md) is an exploration from 2026-12-23 and 24 that keeps the options open, and the backlog note is older. AGENTS.md names a Buildkite twin "on the same engine" as later work. The GitHub twin's designs for [packages](../../docs/packages.md) and [rulesets](../../docs/rulesets.md) are the pattern: a doc with sources, open questions, a scope, and a card list.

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

## Outcome

Nothing was built here and no package moved. The owner accepted the plan on 2026-12-26 ([CI plan](../../docs/ci-plan.md)), and the twin was built by cards 297 to 330.

**Written**

- [The Buildkite twin](../../docs/buildkite.md): a proposal. Ten decisions at the top, each with its options, a recommendation and what changing it later costs; the surfaces; builds and jobs as causes and derived state; follow-ups and deadlines; a first slice; refusals; where the shape comes from; the accounts and tokens evidence needs, by role; what the GitHub twin must have first; 16 open questions.
- [The CI plan](../../docs/ci-plan.md): Actions and Buildkite together. What is one piece of engine (the shell, the outbox, runner rules) and what only looks alike (the plan of jobs, the file, the executors), the link between the twins, both designs' decisions in one list of 20, nine waves of work, and what needs the owner's hands.
- [Buildkite cards](../backlog/buildkite-cards.md): three for the engine and ten for the first slice.

**Recommended** ([with reasons](../../docs/buildkite.md#decisions-to-make)): the same repository with a binary for each twin; two write logs on one clock, in one process when linked; twins that talk only over HTTP; the engine opened by parameter without moving GitHub's packages; jobs run by the story or a runner rule, a real agent late; a REST description written from the documentation; REST before GraphQL; jobs derived, not writes.

**Found**

- Buildkite publishes no OpenAPI description of its REST API but for `/v2/analytics`. Its documentation repository does have a `schema.graphql`; the file and its licence weren't read.
- The Agent API is not public beyond metrics and stacks, and its documentation says it may change unannounced. The Stacks API is fully documented.
- Buildkite documents no API for a webhook's past deliveries, so capturing payloads needs a receiver that answers.
- A repository webhook subscribed to `deployment`, which Buildkite's setup asks for, is refused by the GitHub twin today.
- The plan of jobs is better not shared with Actions: the two differ in everything a consumer can see.

**Evidence.** Buildkite's public documentation, 55 pages read on 2026-12-25 through a summarising fetch, each named where it is used; two GitHub pages read again for Actions. No account, no credential, no API call. Nothing is captured, and the pages not read are listed.

**For other cards.** [Actions' list](../backlog/actions-cards.md) would change if the plan is accepted: [the changes](../../docs/ci-plan.md#what-would-change-in-the-actions-cards) are listed, not made. `docs/actions.md` still says the plan's function might be shared. The older backlog note is superseded by the design.
