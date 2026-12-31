# 069: Stars and watching: reads

Depends on: 063

Needs test org: to confirm the auto-watch rule and a non-empty subscription read. `org-writes.sh` stars, watches and unwatches.

## Goal

The 10 REST reads of stars and watching are served from events, `stargazers_count`, `watchers_count` and `subscribers_count` are derived from them, and GraphQL's star and watch fields agree.

## Context

- Recorded in `org-users`, both versions: `activity/list-stargazers-for-repo` (the only non-empty one: `sandbox-a` has a stargazer), `get-stargazer-count-for-repo`, `get-stargazer-history-for-repo`, `list-repos-starred-by-authenticated-user`, `check-repo-is-starred-by-authenticated-user`, `list-repos-starred-by-user`, `list-watchers-for-repo`, `get-repo-subscription`, `list-watched-repos-for-authenticated-user`, `list-repos-watched-by-user`.
- GitHub's REST `watchers_count` is the star count; watchers are subscribers (`subscribers_count`), a long-standing GitHub naming quirk ([domain](../../docs/domain.md#repository)). The `application/vnd.github.star+json` media type adds `starred_at`.
- Believed from GitHub's docs: a repository's creator, and a user given push to it, may be subscribed automatically. The lab's watcher lists show what GitHub did; take the rule from them.
- No event exists for these yet.

## In scope

- Events: `repo_starred`, `repo_unstarred`, `repo_subscription_set` (subscribed, ignored, or removed). Derived: stargazer and subscriber counts, `starred_at`, and the automatic subscriptions the recordings show, as a system in the tick, not stored in events. Story builder methods; base world stars and watches.
- The lab tells `sandbox-a`'s stargazer.
- The 10 REST reads, the star media type, and `subscribers_count` on `repos/get` (removed from the omitted fields).
- GraphQL: `Repository.stargazers`, `StargazerConnection` and `StargazerEdge` (`starredAt`), `User.starredRepositories`, `StarredRepositoryConnection` and `Edge`, `Repository.viewerHasStarred`, `viewerSubscription`, `viewerCanSubscribe`, `Repository.watchers`, `User.watching`. Into `fields.txt` and the agreement suite.

## Out of scope

- Star, unstar and subscription writes (card 079).

## Done when

- [ ] The 10 operations are implemented in both versions and match `org-users`.
- [ ] The counts are derived, not constants, and both APIs agree on them in the base world.
- [ ] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` and the specs, and rebased onto cards 067, 072, 066, 075, the review fixes, 070, 078, 068, the tech-health change and 073 (two crashes interrupted it; the merge notes are below).

- **The card was wrong about the recordings.** `sandbox-a` has no stargazer: every star and watch read in `org-users` is empty, in both versions. The counts are 0 everywhere, `subscribers_count` included, on the lab's repositories and on `new-repos`' new ones. So the lab tells no stars, and the automatic-subscription rule the recordings show is "none". The twin makes no automatic subscription and has no subscription system in the tick. The rest of the card stood, so it went ahead rather than stopping.
- **Events.** There are three new user-only events (`events_star.go`):
  - `repo_starred` and `repo_unstarred`;
  - `repo_subscription_set`, whose state is `subscribed`, `ignored` or `removed`. Removing needs no read access.

  The domain refuses a duplicate star, an unstar of nothing and a repeated state, so each event changes something; card 079's handlers decide GitHub's always-204. The projection's new `stars` and `subscriptions` tables cascade with the repository (`apply_star.go`). The counts, `starred_at` and subscription `created_at` are read from them (`read_star.go`), never stored.

- **Bump.** A star or unstar bumps the repository's `updated_at` (believed); a subscription bumps nothing. `TestBumpRulesThroughTheAPIs` has three cases for these. Card 079's context believes the opposite ("a star doesn't bump"); neither is captured, and 079's first star write settles it.
- **Removing a collaborator unstars** (card 075's note; GitHub's description of remove-collaborator: "Unstars the repository", believed): `collaborator_removed` takes the removed user's star back in the domain and the projection, bumps nothing, and leaves their subscription (`TestRemovedCollaboratorUnstars`). Losing access any other way still keeps both (open question 41, `stars-when-access-goes.md`).
- **Blocks** (card 078's request, believed from GitHub's docs, [domain: blocks](../../docs/domain.md#blocks)): a block, an organisation's or a user's, takes the blocked user's stars and subscriptions on the blocker's own repositories, in the domain and the projection, and `repo_starred` and a watch or ignore there are refused (`ErrInvalid` with `ErrBlocked`) until it is lifted; an unstar or a removal stays allowed. `TestBlockTakesStars`. Card 079's handlers map the refusal.
- **Story and base world.** The story builder gains `Star`, `Unstar`, `Watch`, `Ignore` and `Unwatch`. The base world gets `tellStars`, told last on 2025-06-03 ([base world](../../docs/base-world.md)). acme's repositories are starred in their existing `updated_at` order, so the repository orders other tests rely on don't move. Seeds and stories were regenerated; they now end with the star events, so seeds that count events shifted, but no earlier ID moved.
- **REST: the 10 operations, both versions** (`service_star.go`):
  - the stargazers (oldest first), the count, and the weekly history (Sunday-UTC weeks, newest first, `per_page` at most 30, `page` past 100 a 501);
  - the starred lists (`sort` created or updated, `direction`) and the check (204 or 404);
  - the subscribers, the viewer's subscription (404 when there is none), and both watched lists. Someone else's empty list is a 204 with no body, as captured.

  Other details:
  - **Star media type.** `application/vnd.github.star+json` wraps the items as `{starred_at, user}` or `{starred_at, repo}`, written past the encoder. `gen`'s new `defaultMedia` drops that media type from the description, because ogen can't generate its anyOf. On any other operation the media type is a 501.
  - **Link aliases.** `/user/{id}/starred` and `/user/{id}/subscriptions` now alias, like `/user/{id}/repos`. The agreement suite found that the Link targets 404ed.
  - **Counts.** `stargazers_count`, `watchers_count` and `watchers` are counted (REST's watchers are its stars). `subscribers_count` is served on the full repository and taken out of the omitted fields. The constants table, `TestConstantsNameTheirLimit` and `TestConstantsInBodies` were updated.

- **GraphQL** (`resolver_star.go`):
  - **Repository fields:**
    - `stargazerCount` is counted;
    - `stargazers(orderBy)`: oldest first, or `STARRED_AT` in either direction, with `starredAt` on each edge;
    - `viewerHasStarred`;
    - `viewerSubscription`: `SUBSCRIBED`, `IGNORED` or `UNSUBSCRIBED`, and null for the bot;
    - `viewerCanSubscribe`: true for users, false for the bot;
    - `watchers`.
  - **User fields:**
    - `starredRepositories(orderBy, ownedByViewer)`, with `isOverLimit` always false;
    - `watching`, using the repositories filters and orders. `affiliations` and any `ownerAffiliations` other than the default answer NOT_IMPLEMENTED.
  - **Constants and tests.** `stargazerCount` is no longer a constant. `TestNoMergeMethodCause` now guards only the merge methods.
- **Agreement.** Nine new entities, in a new `stars` shard (10.5 s full and 3.1 s `-short`, serial, on the shared machine):
  - stargazers, stargazer count, user's and viewer's starred repositories, viewer's star;
  - watchers, viewer's subscription, user's and viewer's watched repositories.

  The column changes:
  - `subscribers_count` is compared with `watchers.totalCount` on the repository's page;
  - `watchers_count` and `watchers` are now REST-only as "stargazers_count again";
  - the star history is REST-only (`restUnmatched`), and `viewerCanSubscribe` is GraphQL-only (`gqlUnmatched`).

- **Fidelity.** charlie, the flagged account, gets a 404 on the public `sandbox-a`'s stargazers and subscribers, while the count and history answer (steps 553, 555, 1154 and 1156). This is declared under `causeFlagged`. No other star or watch read diverges beyond known causes.
- **Docs:**
  - [domain](../../docs/domain.md#stars-and-watching): the new section, the naming quirk, and open question 41;
  - [REST organisation](../../docs/rest-organisation.md), [GraphQL organisation](../../docs/graphql-organisation.md), [base world](../../docs/base-world.md), [projection](../../docs/state.md), [REST codegen](../../docs/rest-codegen.md#bodies-written-past-the-encoder) and [API agreement](../../docs/api-agreement.md).
- **Backlog:** `order-by-stars.md` (GraphQL `STARGAZERS` and forks `sort=stargazers` or `watchers`, still not implemented) and `stars-when-access-goes.md`.
- **Believed, not captured.** Each would be confirmed by `org-writes.sh` (stars, watches and unwatches) and these reads:
  - **a star bumps `updated_at`:** `GET /repos/{o}/{r}` before and after a star;
  - **automatic subscriptions:** a creator's and a new push collaborator's `/subscription` with the account's auto-watch setting known (none was subscribed in `org-users`; the setting may have been off);
  - **a non-empty subscription:** `GET /repos/{o}/{r}/subscription` after a watch and after an ignore (`reason`, `created_at`, and whether `created_at` moves when the state changes);
  - **non-empty lists:** the stargazers, subscribers, `/user/starred` and `/users/{u}/subscriptions`, with the star media type, for each one's order (same-second ties, `sort=updated`, and the watchers' and watched lists' order), each list's `Link` path (`/user/{id}/starred` and `/user/{id}/subscriptions`) and the wrapped bodies;
  - **the history with stars:** each week's `days` and `total`, and whether an unstar takes a star out of the history;
  - **anonymous reads** of each list;
  - **GraphQL:** `viewerSubscription`, `viewerCanSubscribe` and `viewerHasStarred` as the App's bot, `isOverLimit`, `watching`'s default `ownerAffiliations`, and `stargazers`' default order and cursors;
  - **stars and watches when access goes:** the user removed from a private repository, or the repository made private (open question 41).
  - **removing a collaborator unstars:** a collaborator's star read as an owner before and after remove-collaborator, with `updated_at` and their `/subscription`.
- **Fidelity, milestone 1** (recomputed after rebasing onto 073):
  - before (main at 073): REST 84 of 139 implemented; GraphQL 281 of 501 fields, 7 of 19 mutations; values 156,300 compared, 146,786 matched, 8,415 not implemented, 396 fixable, 703 nothing to fix, 0 unexplained; `org-users` 93.9%;
  - after: REST 94 of 139 (recorded 93 and 84); GraphQL 303 of 501, 7 of 19 mutations; values 156,128 compared, 147,724 matched, 7,277 not implemented, 396 fixable, 731 nothing to fix, 0 unexplained; `org-users` 94.6%, total 76.9%;
  - fewer values are compared because a 204 or 404 has fewer than the 501 it replaced. Nothing-to-fix rose by charlie's 28;
  - not MET.
- **Rebase.** Hand-merged: `operations.txt` and `coverage_test.go`'s `restUnmatched` (075's collaborator writes, then the stars); `bumpRules` grew past `funlen` with 075's rules, so the collaborator and invitation rules moved to `collaboratorBumpRules`, beside `starBumpRules`. The stale `proj-viewer-repos-pending` and `proj-membership-self` mutants' texts were updated to the code they target (below). Onto 070, 078, 068 and 073: `gen/trim.go` runs 073's `oneErrorBody` and the star `defaultMedia` on each operation, and keeps both helper sets; `createRepo` takes 078's `scopeRepo`; `state.go`, `module.go`, `schema.go` (`starTables` after `blockTables`), `constants.go`'s `orgSafe`, `accepted_scopes.txt`, `coverage_test.go` and the docs took both sides; `bumpRules` took main's split (`orgBumpRules`, `teamBumpRules`) plus `starBumpRules`, so 075's split was dropped; `tellStars` is told after `tellTeams`, and after 068's `tellSocial`, so the star times in the GraphQL and REST tests moved 32 s; the stories' star steps come before the blocks, which take what a blocked dave can still read; `orgproj_test`'s star steps are `starSteps` (`funlen`); `notBot` and `gqlUser` are 068's (`social_entities.go`), shared. Generated files took main's side and were regenerated (`mise run -f gen`, recordings included; `RecordingVersion` stays 7).
- **Checks.** `mise run verify` passes every step (`TestGhCLI` and `TestGhDifferential` with mise's pinned gh); `mise run fidelity` exits 0 with the numbers above.
- **Mutants** (the new `stars` shard changes what the suite runs; `mise run mutants -- -j 1` under `GOFLAGS=-p=4`, 34 runs, after rebasing onto 068; the tech-health change and 073 add write tests only, and leave `scores.txt` as it was). The gate passes and `scores.txt` is updated:

  |               | exhaustive   | verify | check, seed 1 | check, 200 seeds |
  | ------------- | ------------ | ------ | ------------- | ---------------- |
  | 30 realistic  | 27 (main 26) | 27     | 27            | 27.0             |
  | 3 adversarial | 3            | 2      | 2             | 2.0              |

  The matrix grew from 320,784 cells to 403,692 (068's social shard included). Requests after a change: exhaustive 936,008, verify 273,300 and check at seed 1 50,341, up from 757,170, 206,359 and 44,016. The extra kill is `proj-membership-self`, which card 070 had listed as a known gap (`gapSelfMembership`). The mutant lives because `membershipRefused` accepted REST's 403 to a non-member who asks about their own membership. Card 065 made that self-read the rule, so the difference now leaves out the viewer's own membership. The base world kills the mutant, and the gap and its constant are gone. The other three known gaps are unchanged (`rest-needs-push-readers`, `proj-fork-count-public` and `proj-shared-private-fork`), and `adv-rest-private-filter-archived` is still caught only by the exhaustive matrix.

For later cards:

- Card 079 (writes): the domain refuses a duplicate star, an unstar of nothing and a repeated subscription state, so the handlers answer GitHub's idempotent 204 by appending nothing. The bump rule disagrees with 079's context (above). `RepoSubscriptionSet`'s `removed` needs no read access.
- Card 071 (search): `stars:` and `sort=stars` can count `stars` rows as `orgproj.StarCounts` does; `order-by-stars.md` is the same key for the repository connections.
- Card 082: the star and watch Repository fields are done here (`stargazerCount`, `stargazers`, `viewerHasStarred`, `viewerSubscription`, `viewerCanSubscribe`, `watchers`); take them off its list.
