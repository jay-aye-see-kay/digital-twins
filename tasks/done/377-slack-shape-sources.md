# 377: Where a Slack twin's shape comes from

Depends on: none

## Goal

A builder of the Slack twin has, in `specs/slack/`, the best machine-readable statement of Slack's Web API, events and scopes that there is, pinned, and knows how a route for every documented method is generated from it and what such a route answers.

## Context

Slack is the fourth service wanted ([more twins](../ideas/more-twins.md#slack)), and that note says "no maintained machine-readable spec is known, which weakens generating the shape". The owner accepted "design only today": no twin code, no captures. Buildkite's twin wrote [a description of its own](../../docs/buildkite.md#the-description) and npm's [copied npm's and added to it](../../docs/npm.md#the-description); this card says which of the two Slack's is. The design itself is card 378.

## In scope

- Judge each source for age and coverage: Slack's archived `slack-api-specs`, the reference pages of docs.slack.dev, the Java, Node and Python SDKs, Bolt's types.
- `specs/slack/`: what is worth copying, with its pin, licence and date, and a `refresh.sh` as the other three have. `mise run gen` verifies it.
- `docs/slack.md`, begun: the sources, what is copied, how the route table would be generated, and what a documented method that isn't served answers, given that Slack answers HTTP 200 with `{"ok": false, "error": "..."}`.

## Out of scope

- The twin, its generator and any Go. The design of the model, the surfaces and the cards (378).

## Done when

- [x] `specs/slack/refresh.sh` verifies offline what is committed, and `mise run gen` runs it.
- [x] Each source has a verdict with numbers a reader can check against the copies.
- [x] The answer for "not implemented" is proposed with what Slack's own clients do with each candidate.
- [x] `mise run verify` passes.

## Outcome

No twin code, and nothing captured: every rule in the new page is believed, with its source.

**Found.** [More twins](../ideas/more-twins.md#slack) said no maintained machine-readable description is known. Slack's own has been archived since 2021 and has 164 of today's 384 methods. But every reference page of docs.slack.dev is served as Markdown with front matter (a method's HTTP method, rate tier and scopes by kind of token) and a regular body (arguments with type and whether required, errors by name), and the Java SDK keeps a sample of the answer of 372 of the 384 methods, of 96 events and of 9 payloads of interactivity. The judgement of all seven sources, with the numbers, is in [the design](../../docs/slack.md#the-sources-judged).

**Built**

- `specs/slack/`: `methods.json` (384 methods), `events.json` (122), `message-subtypes.json` (32) and `scopes.json` (133), indexes of what the pages state as fact, made by `pages.awk`; the Java SDK's tiers and its samples of events and interactivity, and Slack's archived OpenAPI and AsyncAPI descriptions, both MIT, with their notices; `pins.env`; and `refresh.sh` (`verify`, `samples`, `diff`, `update`, `archive`). The SDK's samples of the Web API's answers are 46 MB and aren't committed: `refresh.sh samples` fetches them at the pinned commit into `specs/slack/sdk/api/`, which is ignored. `refresh.sh diff` was run once whole against the site: 671 pages in three and a half minutes, and nothing differed.
- `mise run gen` verifies it (`gen:specs`).
- [`docs/slack.md`](../../docs/slack.md), begun: two decisions for the owner, the sources, what is copied, how the route table and the checks of answers would be generated, the answer for "not implemented", two open questions, sources. Linked from AGENTS.md, and [the labels](../../docs/labels.md) have a column for it.

**Decided, and where**

- No page of Slack's documentation is copied, as the site reserves all rights: only what each states as fact. Whether that index may be committed is [the owner's](../../docs/slack.md#decisions-to-make), with the way out if not.
- "Not implemented" is HTTP 200 with `{"ok":false,"error":"twin_not_implemented"}`, a header and a list at `/_twin/unserved`, and not a 501: Slack's Node client tries any status but 200 and 429 again ten times over about thirty minutes (read in its source). [The table of candidates](../../docs/slack.md#not-implemented).
- No server is to be generated, only the route table and the checks: a method's answer has no schema in any current source.

**Found to differ.** The pages and the Java SDK give different rate tiers to 38 of the 372 methods they share (L1). The twin is to take the page's.

**Not done.** The Node SDK's and Bolt's types and the manifest's JSON schema (`slackapi/manifest-schema`) aren't copied: nothing would be generated from TypeScript, and the manifest's schema wasn't read. No generator exists: that is the first card of the list that card 378 writes, `tasks/backlog/slack-cards.md`.

The agreement suite selects, samples and skips what it did.
