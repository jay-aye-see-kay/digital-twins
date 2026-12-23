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

- [x] `github-twin -seed-file internal/world/stories/code-owners.jsonl` starts, and the story's test reads each state over REST and GraphQL.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

**Built**

- [`code-owners`](../../docs/base-world.md#code-owners), in [`codeowners.go`](../../internal/world/codeowners.go): `acme/checkout`, public, with a CODEOWNERS file naming a team, two people and nobody (`@zoe`), and `main` asking for one approval and a code owner's. Its five pull requests are the card's five states. The builder had every verb it needed.
- `TestCodeOwnersStory` reads each state over both APIs, and what merging each answers. It is registered as a contract, as is the test below. The binary was started on the seed by hand and read over HTTP.

**194 with 195.** The two cards disagree about a draft made ready after a team member's review ended the team's request: 195 says it is refused (B40), 194 that it is served. No test had both. `TestTeamReviewedThenItsFilesChange` has them, over both APIs:

| After a member's review ended the team's request | The twin                           |
| ------------------------------------------------ | ---------------------------------- |
| A push that touches more of the team's files     | Served: the team isn't asked again |
| A draft made ready                               | Served: the team isn't asked again |

194 is right, and 195's note for it is out of date. Both follow 194's rule, that an owner who has reviewed isn't asked again; for a team it is inferred. No behaviour changed. The domain doc didn't say it of a team, and now does.

- Also found: a team **never asked** whose member has reviewed is asked when a change brings in its files, where a user in that place is refused (B19). The doc said "an owner" was refused. It now says a user, with the team's case as inferred, and B19 asks it. The capture list has these cases.

**Main was red** where 194 and 195 meet: `TestOwnersAskedByLaterCauses` and `TestCodeOwnersAgree/later`. Their story, `askedLaterStory`, had carol approve and then bob withdraw her team's request, which her review now ends.

- The withdrawal comes first now. #1 still has a withdrawn owner (`@core`) and one who reviewed (carol), and #2 both asked still. Every earlier expectation is unchanged.
- A new #8 has a team reviewed for, then pushed to, made a draft, pushed to and made ready: only the new owner is asked, once.
- No other test or story withdraws a team's request after a member's review: every use of the event was read, and `verify` passes.

**Decisions**

- The payments owner is dana, not mia: mia is in `platform`, under `engineering`, so her review of a pull request that asks both is refused (P24).
- #5 is approved by bob, to show that his approval isn't enough.

**Not shown**: merging the draft is a 501, as for any draft.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** What it selects, samples or skips didn't change: it doesn't load the stories.

[197](../ready/197-code-owner-refusals.md) is as planned.
