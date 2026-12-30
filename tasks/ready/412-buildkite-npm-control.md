# 412: Buildkite's and npm's worlds by `/__control`

Depends on: 409

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

The same for the other two twins.

## Context

The rule is the same: only what the service's API can't do. Buildkite's twin has no agent API, so an agent's reports are told here; npm's download counts have no API to set them.

## In scope

- Buildkite: users, organisations, members, tokens; what an agent reports of a job (taken, started, log, artifact, finished) if runner rules can't say it.
- npm: users, organisations, tokens, counts of downloads.
- The same shapes as GitHub's where the thing is the same.

## Out of scope

- An agent API as Buildkite has it.

## Done when

- [ ] Each twin's example world can be told by a script over HTTP alone, a month of builds included.
