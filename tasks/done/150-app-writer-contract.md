# 150: Map installation writes and evidence

Depends on: 081, 140, 143

## Goal

Give each supported PR automation operation an explicit contract before enabling bot writes.

## Context

Start from `botWrites` in `internal/github/rest/apps_auth.go`, `mutationWrites` in `internal/github/graphql/mutation.go`, `auth.MayWrite`, [App auth](../done/081-apps.md) and [PR rules](../../docs/domain-pull-requests.md).

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Create `docs/app-writers.md`. Map marker comments, reviews, inline threads and resolution to both REST versions and GraphQL where equivalents exist. List existing check operations as controls. Use pinned specs, accepted permissions and [GitHub’s permission table](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps); distinguish documented requirements from inferred GraphQL rules.
- Separate installation reach and token permissions, actor ownership, and downstream review consequences. Record alternative grants for PR conversation comments versus plain issues, explicit refusal paths, and unresolved questions including P21.
- Record the blocked writer persona, evidence categories and a synthetic consumer scenario. Map every row to cards 151–158. Flag team-requested reviews and uncertain bot eligibility explicitly.

## Out of scope

Enabling writes, collecting recordings, user-to-server tokens or general App administration.

## Done when

- [x] Every operation has a source or an explicit unknown, expected success/refusal, observable read-back and an owning card.
- [x] An agent can pick up 151–157 without live accounts or private context. Existing human rules and measurement denominators stay intact.

## Outcome

[App writers](../../docs/app-writers.md) is the contract for 151 to 158. It maps every comment, review, thread and control check operation to its grant, answer, refusals, read-back, evidence and card. No write was enabled and no Go code, recording, scope or human rule changed. Agreement selection, sampling and skips are unchanged.

Decisions, all in the document:

- The API checks the token's narrowed permissions, the domain checks the installation's (`BotGrant`), and `BotLevel` stays as it is.
- Verdicts and dismissals are supported first only with `contents:write` and no review rule on the base; 156 takes the rest. Another actor's comments and threads are refused by name.
- Resolving a thread needs `contents:write` as well (inferred from public reports).

Found by reading the code and trying the writes with the gates open in a throwaway test:

- The comment handlers lack the plain issue guard, on both APIs. GraphQL writes outside checks have no reach check, and REST's misses a selected installation's public repositories.
- A thread resolved by a bot breaks its pull request's GraphQL read for every viewer. REST issue events say `performed_via_github_app: null` for a bot's dismissal.
- The pinned specs mark the replies endpoint as not for Apps, against GitHub's own pages.

Public pull requests, read only, show that some bot approvals count towards `reviewDecision`. That is observed, not recorded: P21 stays open.

For later cards: 151's writer with `contents:read` can't have a verdict accepted, dismiss a review or resolve a thread under this contract, so 155 to 158 need a second writer with `contents:write`. 158's retarget is refused while an approval stands under a stale-dismissal rule. The order of the cards holds.

New backlog idea: [the merge and update-branch App permissions](../backlog/graphql-merge-app-permission.md).
