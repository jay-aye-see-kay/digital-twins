# 275: Split rest/service.go and graphql/resolver.go by domain

Depends on: none

`internal/github/rest/service.go` (about 1,070 lines) and `internal/github/graphql/resolver.go` (about 760) still hold the organisation domain's reads for users, organisations, repositories and the shared helpers (`s.user`, `s.repo`, `s.org`, `fail`, the root resolvers). Cards 069 to 083 add fields and helpers beside them, so they are the files most likely to conflict between cards in flight, even though the writes now go in a file per domain (`service_<domain>_write.go`, `mutation_<domain>.go`).

Split them as the newer domains already are (`service_team.go`, `resolver_team.go`, `service_social.go`): `service_repo.go`, `service_org.go`, `service_user.go`, and the shared plumbing (exchange helpers, `user`, `repo`, `org`) in `service.go`; the same for the resolver (`resolver_repo.go`, `resolver_org.go`, `resolver_user.go` exists). A pure move, done between cards when nothing is in flight, so it conflicts with nothing; `git log --follow` and `git blame -C` keep the history.

## Done when

- [ ] A pure move: no function's body changes, and `git diff --stat -M -C` shows only moves. Nothing else is in flight while it runs.
- [ ] What is left in `service.go` and `resolver.go` is the shared plumbing.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
