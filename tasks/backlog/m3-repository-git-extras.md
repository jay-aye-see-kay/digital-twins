# Proposed 112: Tags, contributors, hash algorithm, forks, templates and commit search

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

- [ ] Each operation answers. The `forks` scenario's `create-fork` steps replay, with divergences fixed or declared.
- [ ] Believed answers are labelled in `docs/` and the code.
- [ ] `mise run verify` passes.
