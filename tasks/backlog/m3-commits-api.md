# Proposed 109: Commits: list, get, compare, branches where head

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

- [ ] The commits steps of `git-rest`, `new-repos`, `merge-ok` and `forks` replay with their divergences fixed or declared.
- [ ] The agreement suite compares a repository's commits between REST and GraphQL.
- [ ] `mise run verify` passes.
