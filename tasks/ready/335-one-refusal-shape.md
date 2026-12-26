# 335: One shape of refusal for every twin

Depends on: 329, 330

## Goal

A write is judged once, by the domain, and the API says its refusal in the service's words, in one way for Buildkite's and npm's twins.

## Context

Findings 7, 8 and 9 of [the tech health review](../ideas/tech-health-2026-12-27.md): Buildkite's REST checks a write from the projection and the domain checks it again from its own state, so a disagreement is a 500; HTTP statuses stand in the domain; and `Refusal` types sit where npm's twin can't import them. GitHub's `command` maps the domain's refusal instead. npm's writes come next and would copy it.

## In scope

- `Refusal` in the engine's packages, with no status in it; Buildkite's handlers map a domain's refusal to the page's status and words in one place, and check nothing twice but what only the request says.
- The event's own time used wherever a rule asks for now.
- A forced choice, in the type table, of whether each derived system runs for an event type, where a hand-kept switch decides today (finding 8).

## Out of scope

- Moving GitHub's packages under `internal/github`. GitHub's own handlers.

## Done when

- [ ] No answer of Buildkite's changes, by a comparison made before anything moves, or each that does is listed with its page.
- [ ] A write that the domain refuses for a reason no handler names answers 500 in a test only, never on a path that random writes reach.
- [ ] `mise run verify` and `mise run gen:check` pass; `mise run fidelity`'s total is unmoved.
