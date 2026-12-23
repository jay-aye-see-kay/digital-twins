# 196: A CODEOWNERS story

Depends on: 194, 195

## Goal

A seed anyone can start the twin with shows code ownership end to end, so the feature is seen without writing a seed.

## Context

No story or lab repository has a CODEOWNERS file ([base world](../../docs/base-world.md#boundary-stories)). The base world itself stays as it is: a new event in it moves every later ID, and recordings are replayed against it.

## In scope

- A story, `code-owners`, built with the fluent builder on the base world: a CODEOWNERS file on a protected branch naming a user, a team and an unknown owner; a rule with "require review from code owners"; pull requests in each state worth reading (owners asked and waiting, approved by a team's member and mergeable, a later push that brought in a second owner, a draft that asks nobody, one whose only owner is its author).
- Builder verbs it needs, if any are missing.
- The story's test, and a section in the base world doc saying what each pull request shows.

## Out of scope

Changing `base.jsonl`.

## Done when

- [ ] `github-twin -seed-file internal/world/stories/code-owners.jsonl` starts, and the story's test reads each state over REST and GraphQL.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.
