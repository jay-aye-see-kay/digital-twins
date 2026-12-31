# 424: A write looks at what it can have changed

Depends on: none

Branch: `follow-ups`.

## Goal

No write of a pull request, a push, a comment or a star costs what the repository or the world has of others.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

- GitHub's own description says of a repository's `size` that it is "calculated hourly", and captures show storage on disk. So nothing ties it to a merge group's landing, and it may move as the group's commits are made (Jack: what real GitHub does decides).

## In scope

- `reviews`, `effective_rules` and `branch_layers` look at the write's own, with a story for each case that `TestNarrowSystemsMissNothing` didn't catch (the last push, a rule that came or went).
- One function says which branch a write moved.
- Webhook rules read `ref_moves`; pull requests' refs are found when asked for; a commit's files come from its parent's; open pull requests by an index, if it is worth its column.
- `open_issues` and pending bumps without a scan; `runLatestPush` only where a ref moved.
- `repo_size` in one statement, its column of the write type table gone.
- The bumps and event writers that are written out five times. `Asks.Checks`, which nobody reads.
- A push loads the store less often (416's last).

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
