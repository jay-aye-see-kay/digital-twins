# Proposed 107: Refs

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

- [ ] The refs steps of `git-rest` replay with their divergences fixed or declared with a root cause, and `causeM3` is narrowed to leave them out.
- [ ] The agreement suite compares refs between REST and GraphQL.
- [ ] A clone advertises the twin's refs.
- [ ] `mise run verify` passes.
