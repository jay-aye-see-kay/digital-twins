# 334: An event the twin makes and refuses doesn't break it

Depends on: 318

## Goal

A follow-up, a deadline or a runner rule's event that turns out refused is dropped where everybody can see it, and the twin goes on; a saved log loads to the same state.

## Context

Finding 3 of [the tech health review](../ideas/tech-health-2026-12-27.md): `internal/eventlog/log.go:428` breaks the twin for good, and most events of an Actions or a Buildkite world are now made by it. Findings 10 and 11 are the engine's too.

## In scope

- What a refusal of the twin's own event means: a fault of ours, never of the caller. It is logged, counted in `/_twin/status`, listed with its reason beside `/_twin/dropped`, and never makes a state that a load wouldn't make. In tests it still fails loudly, so that no suite passes over one.
- What must still break the twin (the projection refusing what the domain took), and how a user gets their world back then: said in the docs and in the error.
- One caught-up rehearsal log for scheduling, `Save` and batches in place of a replay for each (finding 10), measured.
- `GET /_twin/webhooks`: a page, a filter by state, and bodies when asked (finding 11); nobody's present call breaks, or the release notes say so.

## Done when

- [ ] A toy twin whose rule makes a refused event goes on, reports it, and loads to the same bytes; both twins too, with a refusal injected at random.
- [ ] Every test that uses a twin fails if one was dropped, unless it says it expects it.
- [ ] Scheduling an event and saving at 50,000 events, before and after, are in the Outcome.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
