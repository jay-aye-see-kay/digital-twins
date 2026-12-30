# 417: Names that say what is there

Depends on: 413, 416, with nobody working beside it

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

No package, type or doc is named for the event log or the projection, which are gone.

## Context

[408's proposal](../done/408-delete-the-log.md#proposal-names-at-the-end), with files and uses counted. Before the check (414) and the reviews (415), so that they read the code as it stays.

## In scope

- The proposal's table, by one script that is kept until the merge, so that it can be run again on a branch.
- The small domains (faults, consistency, hooks; Buildkite's and npm's pairs) as one package each.
- What the script can't do: comments that say 'the domain' for a check, 'appended' for written, the docs' names and links.
- What 408 found dead on main too, and `execOne`, `exec` and `one`, which are `Tx.Exec`, `ExecAll` and `Get`.

## Out of scope

- Anything that changes what the code does.

## Done when

- [ ] `grep` finds 'projection' and 'event log' in history alone, and `mise run verify` passes.
