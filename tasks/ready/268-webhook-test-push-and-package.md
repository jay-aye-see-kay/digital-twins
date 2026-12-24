# 268: A hook's test push, and `package` for own webhooks

## Goal

The two parts of [the webhooks backlog](../backlog/webhooks.md) that need no new domain: a repository webhook's test push (W94 in [the design](../../docs/webhooks.md)), and the `package` event for a repository's and an organisation's own webhooks.

## Context

Card 251 built own webhooks and refused the test push by name under W94. Cards 192 and 253 send `registry_package` to Apps; `package` is the event a repository's or organisation's own webhook subscribes to for the same causes, and nothing can subscribe to it yet. `workflow_run` and `workflow_job` need an Actions model and stay out. All of this is believed: the sources are the pinned REST description and webhook schemas, and GitHub's docs as the design cites them.

## In scope

- `POST /repos/{owner}/{repo}/hooks/{hook_id}/tests`: what the pinned description and docs say it does (a `push` of the latest commit to the hook, if it subscribes to `push`), as a cause in the log, not an effect. What they don't settle is refused by name with a question.
- `package` for own webhooks: subscribing, and deliveries for the causes that already send `registry_package`, checked against the pinned schema. Actions the schema has but the twin has no cause for are withheld by name.
- Both REST versions; workflow tests as a consumer; a contract row.

## Out of scope

`workflow_run`, `workflow_job`, twin to twin, captures, the milestone check.

## Done when

- [ ] The test push is served or each unsettled part is refused by name, with W94 updated.
- [ ] An own webhook can subscribe to `package` and is sent it; payloads pass the pinned schema.
- [ ] `docs/webhooks.md` and `tasks/backlog/webhooks.md` say what is built and what is left.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
