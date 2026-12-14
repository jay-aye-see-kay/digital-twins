# 112: Tags, contributors, hash algorithm, forks, templates and commit search

Depends on: 107, 109, 111

Needs test org: partly. `repos/create-fork` is in `forks`, and `repos/list-tags` is in `page-cap` (cli/cli, not replayed). Nothing records `repos/create-using-template`, `repos/list-contributors`, `repos/get-hash-algorithm` or `search/commits` in the lab yet (card 051 part 2). Their answers are believed from the descriptions until a recording lands, and are labelled so.

Shared files: `internal/github/rest/service_repo_git.go`, `internal/github/rest/service_search_commits.go`, `internal/eventlog/orgdomain` (the template event), `operations.txt`, `internal/fidelity/declarations_112_repo_git.go`.

## Goal

The rest of milestone 3's REST operations answer: `repos/list-tags`, `repos/list-contributors`, `repos/get-hash-algorithm`, `repos/create-fork`, `repos/create-using-template` and `search/commits`.

## Context

- `repo_forked` already exists (card 037), so `create-fork` is a command handler over it. The fork's answer is 202 with the repository, before its git exists.
- `create-using-template` copies the template's default branch (or all branches with `include_all_branches`) as one new root commit per branch, authored by the caller. That rule is believed and needs a recording.
- `list-contributors` counts commits per author email that maps to an account. Anonymous contributors appear only with `anon=1`.
- `get-hash-algorithm` is `sha1` for every repository the twin makes.
- `search/commits` searches commit messages and qualifiers on the default branch, with the search lag rules of card 049's toggles.

## Done when

- [x] Each operation answers. The `forks` scenario's `create-fork` steps replay, with divergences fixed or declared.
- [x] Believed answers are labelled in `docs/` and the code.
- [x] `mise run verify` passes.

## Outcome

- **REST** (`service_repo_git.go`): `repos/list-tags` (newest version first; the ref's node ID and the repository's `updated_at` as Last-Modified, captured in `git-rest` 236 and 563, which now replay), `repos/list-contributors` (believed), `repos/get-hash-algorithm` (`sha1`, believed), `repos/create-fork` over `repo_forked` (the `forks` scenario replays with no unexplained divergence) and `repos/create-using-template`.
- **Templates**: a new event, `repo_generated` (`orgdomain/events_template.go`), checked against the template (readable, `is_template`) and the owner (as a create). Its repository is no fork: its own network, default labels, and one new root "Initial commit" per branch taken, authored by the caller and committed by GitHub, built by `prdomain.GeneratedHistory` for both the domain's index and the projection (`TestGeneratedFromTemplate`). All believed: nothing records it. Refusals GitHub's answers aren't known for are not implemented.
- **Commit search** (`search/commits.go`, `service_search_commits.go`): default branches' commits by message keywords and the user, org, repo, author, committer, name, email, date, merge, hash, parent, tree and is qualifiers; best match or the two date sorts. An item's committer is a git user (the description's example), believed and open. A search delay above 0 is not implemented: the twin keeps no index time for a commit. The only recordings are the flagged admin's 422, which `flaggedSearch` gives.
- **Agreement**: `TestForkReadsBackAcrossAPIs` and `TestGeneratedReadsBackAcrossAPIs` send the writes and compare the new repository over both APIs. The reads and the search have no GraphQL counterpart (`restUnmatched`), and are tested in `repo_git_test.go` and `search_commits_test.go`.
- **Docs**: [domain-git.md](../../docs/domain-git.md#tags-contributors-forks-templates-and-commit-search).
