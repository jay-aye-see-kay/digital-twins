# 336: What v0.0.9 has to say

Depends on: every card merged before it

## Goal

A user of v0.0.8 who upgrades is surprised by nothing, and somebody new runs each twin in five minutes.

## Context

Findings 4, 5, 6 and 14 of [the tech health review](../ideas/tech-health-2026-12-27.md).

## In scope

- `docs/releases/v0.0.9.md`: every Outcome since v0.0.8 read for answers, defaults and webhooks that changed, not only logs that don't load. First what most people meet: runs that start by themselves, checks by a workflow's newest run, time limits, permissions over GraphQL and REST, `buildkite-twin` itself and that each twin has its own clock.
- `buildkite-twin` on its default clock refuses the 51st read for ever: the image and the quickstart use one that doesn't, or the default changes; the note says which.
- `README.md`, `AGENTS.md`, `docs/releasing.md`, `docs/event-log.md`: what is no longer true (finding 14 has the lines), the title and tag message of the release for several twins.
- How to make a world of one's own: a page a newcomer can follow for each twin, with a catalogue of the event types generated from the payloads.
- One table of labels for the three designs, and AGENTS.md's.

## Out of scope

- Splitting the long docs. Tagging.

## Done when

- [ ] Every command in the README and the new page is run by a test.
- [ ] Each changed answer found has its line, and the list of Outcomes read is in this card's Outcome.
- [ ] The release gate passes on GitHub's machines (`gate.yml`) on the commit to be tagged.
