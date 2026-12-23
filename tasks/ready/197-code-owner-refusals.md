# 197: The CODEOWNERS refusals that are left

Depends on: 194, 195

## Goal

Each remaining "not implemented" around code ownership is either served from a cited source or kept, with the reason it can't be believed yet.

## Context

[CODEOWNERS](../../docs/domain-branch-protection.md#codeowners) and its open questions B17, B18, B43, B44; [an App's reads of a team's request](../backlog/app-team-request-events.md) (W27); a team with review assignment on ([team write extras](../backlog/team-write-extras.md)).

## In scope

- For each: what GitHub's docs, pinned specs and third parties' reports support. Serve what they settle; leave the rest refused, saying what a capture must ask.
- An App's bot as a code owner (B18); a team with review assignment on, as an owner and as a team asked by hand; an App without Members: read listing the events of a pull request that asked a team; `codeowners/errors` for a file with no effect (B44); a renamed file's old name (B17).

## Out of scope

Anything a source doesn't support: no invented defaults.

## Done when

- [ ] Each case has a row in the doc: served with its source, or refused with the open question.
- [ ] Tests for each case served, over both APIs.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.
