# 289: Two tidy-ups of the evidence

Depends on: 287

## Goal

A capture script's change is never hidden by a cached test, and no declaration explains what it wasn't written for.

## In scope

- **[Cached capture tests](../backlog/capture-tests-cached.md)**: a test that runs a script of the repository's is run again when that script, or a file it reads, changes. Look for every such test, not only the capture ones.
- **The `web-flow` declaration** ([note](../backlog/web-flow-account.md), its third point): `causeWebFlowAccount` goes, and the two values it still matches, `git-rest` 630 and 636, go to `causeOutsideAccount`, whose steps are named. If the report shows that it covers anything else, say what.
- The backlog notes lose what is done.

## Out of scope

- Any change to what the twin answers, any edit to a capture or recording, and the rest of the `web-flow` note.

## Done when

- [ ] For each test found, a harmless edit to its script makes `mise run t` run it again, shown and then undone.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, with the same totals but for the values that change cause.
