# 109: Commits: list, get, compare, branches where head

Depends on: 106 (and 107 for refs as `sha`)

Needs test org: no for REST: `git-rest`'s "branches and commits" section (297 to 341, 624 to 668), `new-repos`, `merge-ok` and `forks` (which call `repos/list-commits`). GraphQL's history and `Comparison` need card 051's `git-graphql` recording; until then they are believed.

Shared files: `internal/projection/prproj` (`read_git.go`, history walks), `internal/github/rest/service_commit.go`, `internal/github/graphql/resolver_commit_history.go`, `operations.txt`, both `fields.txt`, `internal/fidelity/declarations_109_commits.go`.

## Goal

`repos/list-commits`, `repos/get-commit`, `repos/compare-commits` and `repos/list-branches-for-head-commit` answer as GitHub's do. GraphQL's `Commit.history` and `Repository`'s comparison answer the same over GraphQL.

## Context

- The twin already computes a pull request's commits and files (`pull_git`), and serves `pulls/list-commits` and `pulls/list-files` ([REST pull requests](../../docs/rest-pull-requests.md)). The repository commit body is the same commit with `files` and `stats` on a single read.
- `list-commits` filters by `sha` (a branch, tag or SHA), `path`, `author`, `committer`, `since` and `until`, and orders by git's default walk (committer date, then topology). Find which of these the recordings show, and mark the rest believed.
- `compare-commits` takes `base...head` and `base..head`, cross-repository `owner:ref`, and its own `status`, `ahead_by`, `behind_by`, `merge_base_commit`, `commits` and `files`, plus the diff and patch media types. Card 093's `Link` pagination rules apply to its commits.

## In scope

- The four REST operations, both versions, with their media types (`.diff`, `.patch`, `.sha` for `get-commit` if a recording has them), their 404s and 422s, and their pagination.
- GraphQL: `Commit.history` (`CommitHistoryConnection`, with its `path`, `author`, `since` and `until` arguments), `Repository.ref(...).compare(headRef:)` (`Comparison`, `ComparisonCommitConnection`), and the `Commit` fields the scope lists that come from the model (`additions`, `deletions`, `changedFilesIfAvailable`, `parents`, `tree`, `message*`, `committedDate`, `authoredDate`, `authors`).
- The replay: the steps of `new-repos`, `merge-ok` and `forks` that `repos/list-commits` answers, and `git-rest`'s commit reads.

## Out of scope

- `Commit.associatedPullRequests` and the pull requests of a commit (milestone 4). Statuses and checks (a later milestone). `Blame` (card 113).

## Done when

- [x] The commits steps of `git-rest`, `new-repos`, `merge-ok` and `forks` replay with their divergences fixed or declared.
- [x] The agreement suite compares a repository's commits between REST and GraphQL.
- [x] `mise run verify` passes.

## Outcome

- **Model** (`gitmodel/log.go`, `prproj/read_history.go`): `Store.Log` walks a history as `git log` does (committer date, then topology); `Reader.History` filters it by path, author or committer (a login's emails or an email, ignoring case), since and until; `GitObjects.Compare` is git's three-dot range with its merge base and GitHub's four statuses; `CommitFiles` is a commit's changes against its first parent.
- **REST** (`service_commit.go`): the four operations with the diff, patch and `sha` media types, list-commits' own `Link` (next and last on every full page, captured), 404s for two dots and missing ends, the 409 of an empty repository and get-commit's 422. A repository's initial commit is now committed by `GitHub <noreply@github.com>`, as GitHub's are.
- **GraphQL** (`resolver_commit_history.go`): `Commit.history` (path, author, since, until), `additions`, `deletions`, `changedFilesIfAvailable`, and `Ref.compare` with `Comparison` and its commits. Believed until `git-graphql` is recorded.
- **Replay**: every commit step of `git-rest`, `new-repos`, `merge-ok` and `forks` replays with no unexplained divergence. New causes (`declarations_109_commits.go`): a commit linked to an account outside the test org (nothing to fix), GitHub's web-flow account as committer (new backlog card [web-flow account](../backlog/web-flow-account.md)), and the abbreviated SHAs of a comparison's permalink, which the normaliser leaves. Step 314 (branches where head) stays under card 111's blanket, since `contents-a` lacks the contents API's commits.
- **Agreement**: `commit_entities.go` compares a repository's history (whole and by path), one commit with its stats, and six comparisons; the harness learned list-commits' `Link`. `list-branches-for-head-commit` has no GraphQL field and is tested by `TestCommitReads`.
- **Not implemented**: a page of a commit's or comparison's files, comparisons over 250 commits, across forks or with no merge base, a merge commit's patch, non-RFC 3339 dates, `Comparison.id` and `authorCount`.
