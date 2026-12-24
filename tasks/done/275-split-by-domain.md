# 275: Split rest/service.go and graphql/resolver.go by domain

Depends on: none

`internal/github/rest/service.go` (about 1,070 lines) and `internal/github/graphql/resolver.go` (about 760) still hold the organisation domain's reads for users, organisations, repositories and the shared helpers (`s.user`, `s.repo`, `s.org`, `fail`, the root resolvers). Cards 069 to 083 add fields and helpers beside them, so they are the files most likely to conflict between cards in flight, even though the writes now go in a file per domain (`service_<domain>_write.go`, `mutation_<domain>.go`).

Split them as the newer domains already are (`service_team.go`, `resolver_team.go`, `service_social.go`): `service_repo.go`, `service_org.go`, `service_user.go`, and the shared plumbing (exchange helpers, `user`, `repo`, `org`) in `service.go`; the same for the resolver (`resolver_repo.go`, `resolver_org.go`, `resolver_user.go` exists). A pure move, done between cards when nothing is in flight, so it conflicts with nothing; `git log --follow` and `git blame -C` keep the history.

## Done when

- [ ] A pure move: no function's body changes, and `git diff --stat -M -C` shows only moves. Nothing else is in flight while it runs.
- [ ] What is left in `service.go` and `resolver.go` is the shared plumbing.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

A pure move: every declaration went whole, with its comment, and the only lines added are each new file's `package`, imports and a two-line header comment (checked by cancelling the diff's added lines against its removed ones: nothing else is left over).

REST, out of `service.go` (1,118 lines, now 140):

- `service_org.go` (new): `OrgsGet`, `OrgsListForAuthenticatedUser`, the member and public-member lists and checks, the memberships, the pending invitations, the outside collaborators, and their helpers (`twoFactorFilter`, `orgPath`, `membership`, `invitation`, `invitations`).
- `service_repo.go` (new): `ReposGet`, the collaborators and their permission level, the four lists of repositories and forks, their helpers (`repoOrder`, `minimalRepos`, `affiliations`, `viewerRepoSelection`, `sinceBefore`, `repositories`), and `AppsListReposAccessibleToInstallation`, which is a list of repositories built with the same helpers.
- `service_users.go` (existing, card 067's): `UsersGetAuthenticated` and `UsersGetByUsername`. The card says `service_user.go`, but the user reads already had this file, and a second one a letter apart would be worse.
- Left in `service.go`: the `service` type, the words of the query parameters, `optLink`, `bot`, `user`, `org`, `repo`, `simpleUsers` and `needsPush` (the last two are used from six and three other files).

GraphQL, out of `resolver.go` (849 lines, now 338):

- `resolver_org.go` (new): `organizationResolver` and its fields.
- `resolver_repo.go` (new): `repositoryResolver` and its fields, and what the repositories connections share (`repositoriesField`, `repoArgs`, `repoQuery`, `defaultAffiliationsQuery`, `defaultAffiliationsRepos`, `affiliationsOf`, `repoConnection`).
- `resolver_user.go` (existing): `userResolver` with `AvatarURL`, `Organizations` and `Repositories`, and `botResolver`.
- Left in `resolver.go`: `Resolver`, the `ResolverRoot` methods, `viewerOf`, `isBot`, `fail`, and `Query`'s fields with `node` and `nodes` behind them.

gqlgen constrains nothing here: the resolvers are hand-written methods on types that embed the generated `Unimplemented…` backstops, and no generated file or layout rule names the file they are in. `scripts/gen-check.sh` names `resolver.go` only as a file no generator reads, which is still so.

Found:

- One change that isn't a move: the mutation gate names a file for each mutant, and `adv-rest-private-filter-archived` edits `ReposListForOrg`, so `scripts/mutants/mutants.go` now points it at `service_repo.go` (a new `restRepos` constant). Its text still occurs exactly once there, and `rest-needs-push-readers`'s still once in `service.go`, both counted by hand, since the gate's own check only runs with the gate. The card changes nothing in what the agreement suite selects, samples or skips; the next gate run is the first to exercise the new path.
- `tasks/backlog/order-by-stars.md` says `ReposListForks` is in `service.go`; it is now in `service_repo.go`. The package comment in `rest.go` and the links in `docs/rest-organisation.md`, `docs/graphql-organisation.md` and both codegen docs still name `service.go` and `resolver.go` as the domain's home, which holds for the types but no longer for the operations; left alone, as the card is a move.

`mise run verify` passes; fidelity 96.3% in total, 0 unexplained, and no recording moved.
