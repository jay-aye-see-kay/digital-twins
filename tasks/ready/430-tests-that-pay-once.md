# 430: The tests pay once

Depends on: none

Branch: `follow-ups`.

## Goal

What took a tenth or more of a package's time for nothing goes, and so do tests of a migration that is over.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- `TestActionsRunsCounted` on a commit of no pull request.
- The review ownership suites and attribution by operation; `cmd/fidelity report` stays byte for byte.
- Blocked scenes from an image. `docpages` reads its pages once. `webhooktest.listed`. The two tests of 421 that fail now and then.
- The agreement suite's request counter, if nothing reads it.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- A single tier for the agreement suite: Jack, 2026-12-31, says no. `recordings/` stay in git.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
