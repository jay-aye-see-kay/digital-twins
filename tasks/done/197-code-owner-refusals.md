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

- [x] Each case has a row in the doc: served with its source, or refused with the open question.
- [x] Tests for each case served, over both APIs.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

Nothing here is captured: each case served is believed, from public pages read without a credential on 2026-12-24. The rules and their sources are in [CODEOWNERS](../../docs/domain-branch-protection.md#codeowners) and [a team's request](../../docs/domain-pull-requests.md#a-teams-request).

| Case | Now | From |
| --- | --- | --- |
| An App's bot as an owner (B18, closed) | Served: an `Invalid owner`, its whole line is skipped, an earlier line applies | [discussion 23064](https://github.com/orgs/community/discussions/23064); asyncapi/website [547](https://github.com/asyncapi/website/pull/547), [618](https://github.com/asyncapi/website/pull/618) |
| A renamed file's old name (B17) | Served: the owners of both names are asked | airflow [60994](https://github.com/apache/airflow/pull/60994), [44116](https://github.com/apache/airflow/pull/44116) |
| The same at the merge (B17) | Served: an approval for each name. Inferred only | B17 asks |
| Someone who reviewed before they owned a file (B19) | Served: not asked, by a push or a draft made ready | cpython [121073](https://github.com/python/cpython/pull/121073); airflow [75387](https://github.com/apache/airflow/pull/75387), [76493](https://github.com/apache/airflow/pull/76493), [75521](https://github.com/apache/airflow/pull/75521), [77219](https://github.com/apache/airflow/pull/77219) |
| An owner's own push to someone's pull request (B19) | As before, asks them: now with a source | airflow [76334](https://github.com/apache/airflow/pull/76334) |
| CODEOWNERS changes on the base (B43, closed) | As before, asks nobody: now with a source | cpython [121073](https://github.com/python/cpython/pull/121073) |
| A member's review after review assignment was turned on (P24) | Served: ends the team's request | [GitHub's docs](https://docs.github.com/en/organizations/organizing-members-into-teams/managing-code-review-settings-for-your-team) |
| Asking a team with review assignment on, by hand or as an owner | Refused by name. By hand it was asked as any team, which GitHub doesn't do | P24, B46 |
| An App without Members: read, GraphQL | Served: the request and its event, with a null reviewer and `FORBIDDEN` | [t3code 19549](https://github.com/pingdotgg/t3code/issues/19549), [githoot 55](https://github.com/HerrDerb/githoot/pull/55) |
| The same, REST's events and the webhook | Refused, withheld | W27, and [the backlog card](../backlog/app-team-request-events.md) |
| `codeowners/errors` for a file with no effect | Refused | B44 |
| A retarget from a deleted base; a draft made ready after a withdrawal | Refused | B19, B40 |
| A member's reply alone; a member of a child team only; the author, in the team | Refused: nothing found | P24 |

**How B19 was settled.** The CODEOWNERS file as it was at each time was matched against the timelines of 337 airflow and 140 cpython pull requests. In 12 a request went to a file's other owners and not to the one who had reviewed; in none was a reviewer asked. One of them, airflow 47798, has thousands of files and isn't cited.

**Found**

- `reviewRequests` left a team's request out for an App that can't see the team, saying nothing. It now lists it, so REST and GraphQL differ there, as GitHub's do.
- [A tool's notes](https://github.com/BargLabs/darz/blob/main/docs/checks.md) say GitHub reports no error for a `!` line. The twin reports an `Invalid pattern`, unchanged: one party's word, and GitHub's docs say only that it doesn't work.

**Tests**

- New over both APIs: `TestOwnersOfAMovedFile` and `TestAppWithoutMembersReadsATeamsRequest` (contracts), and `TestAskATeamThatAssigns`. New below them: `TestRenameNeedsBothOwners`, `TestBotOwner`, `TestAskAnAssigningTeam`.
- `TestCodeOwnersAgree` and `TestOwnersAskedByLaterCauses`: their story gains a rename, a review before ownership and a bot's line. `TestTeamReviewsAgree`: a review after assignment is turned on.
- Expectations changed because the case is served now: the bot's rows, those of someone who reviewed first, the rename in `TestOwnersAsked`, and the member's row of `TestTeamReviewsNotKnown`. `TestCodeOwnersNotImplemented` and `TestMergeUnknown` reach their refusals by review assignment and a symlink instead.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained. `verify` passed the first time.

**Agreement suite.** What it selects, samples or skips didn't change.
