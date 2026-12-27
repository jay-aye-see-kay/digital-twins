# 364: Who runs a job's steps

Depends on: none

## Goal

A short design note that says what "a tag push deploys a release, no mocking or manual steps" needs of the twin, weighs the ways a job's steps could really run, and picks one, as a decision the owner can overturn.

## Context

The owner's requirement of 2026-12-28: "We should be able to set up a repo so it deploys to a release using gha as realistic as possible, no mocking or manual steps." [Actions](../../docs/actions.md#decisions-to-make) decided that the twin never plays the runner, and left open whether a program that executes workflows is wanted.

## In scope

- `docs/actions-runner.md`: the flow, whose half each piece is, the options (GitHub's `actions/runner`, a runner of our own, `nektos/act`), what each is faithful to and fakes, the decision, what it does with `uses:`.
- The index, and a backlog idea for the option that isn't built.

## Out of scope

- Building any of it: cards 365 and on.

## Done when

- [x] The note is in `docs/`, linked from the index and from Actions' own doc.
- [x] The decision is recorded as the owner's to overturn, with what he has to decide.

## Outcome

[`docs/actions-runner.md`](../../docs/actions-runner.md) is the note, linked from the index and from the third of Actions' open decisions, which it answers.

- **Decided, for the owner to overturn**: a runner of our own, a program beside the twin (`examples/runner`), and never in the twin's binary. GitHub's `actions/runner` is the most faithful and can't be built honestly without captures of a protocol that no spec has; `nektos/act` plays GitHub's half itself, which is the half the twin is for.
- **`uses:`**: an action runs for real where a runner could fetch it from the twin, `actions/checkout` has a stand-in of the runner's own, and anything else is refused by name.
- **Found owing**: GitHub hands a runner its job's contexts, and the twin keeps none after planning. Card 365 gives them.
- **For the owner**: the four decisions at the note's end.
- **Backlog**: `actions-real-runner.md`.
- No test changed; the agreement suite selects what it did.
