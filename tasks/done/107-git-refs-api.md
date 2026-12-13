# 107: Refs

Depends on: 106

Needs test org: no for REST (`git-rest`'s refs sections, steps 046 to 059, 162 to 208 and 239 to 249, and the b-version's). GraphQL's `Ref` and the ref mutations need card 051's `git-graphql` recording; until then they are believed from the schema and the REST answers.

Shared files: `internal/eventlog/prdomain` (a new `events_ref.go`), `internal/projection/prproj` (`schema_ref.go`), `internal/gitrepo` (which refs it writes), `internal/github/rest/service_git_ref.go`, `internal/github/graphql/resolver_ref.go` and `mutation_ref.go`, `operations.txt`, both `fields.txt`, `internal/fidelity/declarations_107_refs.go`.

## Goal

A repository holds refs, not only branches: `refs/heads/*`, `refs/tags/*` and any other `refs/...` a client creates. They are read and written over REST and GraphQL as GitHub does, and a clone advertises them.

## Context

- `gitmodel.Store` has branches only, and `gitrepo` writes `refs/heads/*` and `refs/pull/<n>/head`. A branch is a ref under `refs/heads/`, so branch events (`commits_pushed`, `head_ref_deleted`, merges) keep working.
- `git-rest` records how GitHub reads and writes refs. Some of what it shows:
  - `git/ref/heads/main` is found. `git/ref/heads`, `git/ref/refs/heads/main` and an unknown name are 404s, with the operation's `documentation_url`.
  - `matching-refs/` lists everything, `matching-refs/heads/ma` matches by prefix, and `matching-refs/refs/heads/main` is `[]`.
  - `create-ref` refuses a name without `refs/` and a SHA that doesn't exist. `update-ref` refuses a non-fast-forward unless `force`.
  - A ref may name a tag object.
  - A ref's `node_id` (`REF_…`) is msgpack of the repository ID and the ref name (decode it to confirm).
- The writes go through milestone 1's write pattern: [event log: the pieces every write uses](../../docs/event-log.md#the-pieces-every-write-uses), `botWrites`, `mutationWrites`, the accepted scopes and permissions.

## In scope

- Events `ref_created`, `ref_updated` (with `force`) and `ref_deleted`, which name a full ref and a SHA. The refusals are GitHub's, in its order. A branch ref moved here counts as a push for `pushed_at` and for open pull requests (the systems that follow `commits_pushed` follow it too). Record which of those effects `git-rest` shows and which are believed.
- REST: `git/get-ref`, `git/list-matching-refs`, `git/create-ref`, `git/update-ref` and `git/delete-ref`, plus the `GET /repos/{o}/{r}/git/refs` list that `git-rest` step 056 calls (find its operation). Answer with GitHub's bodies, 404s and 422s, for every viewer `git-rest` shows.
- GraphQL: `Ref` (`id`, `name`, `prefix`, `target`, `repository`, `associatedPullRequests` if it is in scope), `Repository.ref(qualifiedName:)` and `refs(refPrefix:)` with their connections, and the mutations `createRef`, `updateRef`, `updateRefs` and `deleteRef`.
- `gitrepo` writes every ref, so a clone sees tags and other refs.
- The story builder: `w.Repo(...).Ref(...)` and `Tag(...)` for lightweight tags.

## Out of scope

- Tag objects (card 108). Branch protection, which is its own milestone; `git-rest`'s protected-branch refusals stay declared.

## Done when

- [x] The refs steps of `git-rest` replay with their divergences fixed or declared with a root cause, and `causeM3` is narrowed to leave them out. (Those that read or name a Data API object stay under `causeM3` for card 108: see the Outcome.)
- [x] The agreement suite compares refs between REST and GraphQL.
- [x] A clone advertises the twin's refs.
- [x] `mise run verify` passes.

## Outcome

Done 2026-12-14. [Domain-git's refs](../../docs/domain-git.md#refs) describes the model; what was built:

- **Events** `ref_created`, `ref_updated` (`force`) and `ref_deleted` in `prdomain` (`events_ref.go`), with GitHub's refusals in its order. A branch is still a `git_branches` row, so a ref write to one is a push without commits (the open pull requests from it move; `pushed_at` moves, believed); any other ref is a `git_refs` row. Deleting a branch that only closed or merged pull requests name is `head_ref_deleted` (`Reader.RefDeletion`), found when the `ties` teardown deleted a closed pull request's head. The bump rules: a ref update to a pull request's head bumps it as a push (believed), the rest bump nothing (`TestBumpRulesThroughTheAPIs` has a case each).
- **REST**: the five operations and `GET /git/refs`. An empty prefix (`matching-refs/` and the alias) lists every ref: ogen's router needs the parameter, so it gets a stand-in (`everyRefPath`). A read sends `X-Poll-Interval: 300` and the repository's `Last-Modified` (captured). `git/list-matching-refs`'s 404 sends its accepted scopes (captured).
- **GraphQL**: `Ref`, `Repository.ref` and `refs`, and the four mutations, believed from the schema and the REST answers.
- **Story builder**: `CreateRef`, `Tag`, `MoveRef`, `DeleteRef`. **Clones** advertise every ref (`TestCloneAdvertisesEveryRef`). **Agreement**: `ref_entities.go` (shard `comments`) and `writes_ref_test.go`.
- **Fidelity**: recording version 12 binds a SHA an earlier answer gave in a request body, so a ref made at GitHub's main is made at the twin's. The lab's setup branches are now `branchMade` acts (create-ref), which the replay's own writes take the place of (`WriteEffects`). Six divergences in `diffs`, `diff-lines` and `pr-bumps` are declared under `causeGitData` (the ref's create answer names objects those scenarios don't model). `causeM3` now leaves out 70 of `git-rest`'s 629 steps (`gitRESTDone`): the setup, the ref reads and writes on commits the lab world has, the lists of every ref, and the 404s and 422s that name no object. The rest of the refs sections (162 to 208, 232 to 249 and the b-version's) make or read refs at Data API commits, trees, blobs and tag objects, so they stay under `causeM3` until card 108, which should narrow it again.

Not modelled, each answering not implemented: `refs/pull/<n>/merge` in a list or a read, deleting the default branch or a pull request's base or open head, a SHA-256 name, and `refs(query:)`, `direction` and ordering by tag commit date.
