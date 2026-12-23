# 178: CODEOWNERS and the reviews it asks for

Depends on: 166

In parallel with: 171, or any REST or GraphQL protection card.

## Goal

The twin reads a repository's CODEOWNERS as GitHub does, asks the owners to review a pull request that changes their files, and lists the file's errors.

## Context

[CODEOWNERS](../../docs/domain-branch-protection.md#codeowners) has the locations, the matching table, who counts as an owner, when requests are made and what is refused (B17 to B19). Review requests today come from `review_requested` alone, and `ReviewRequest.asCodeOwner` is a constant false (`convert_pr.go`). Changed files are the pull request's ([changed files](../../docs/domain-pull-requests.md#changed-files)).

## In scope

- A new package, `internal/codeowners`: parse (lines, comments, errors with line and column), match (last line wins, gitignore's rules less three), owners of a path. No knowledge of repositories. A table test of the doc's patterns, and the docs page's own example file.
- Who an owner is, in `prdomain`: a user with write, a visible team with write on the repository, an email that is one of a user's. Shared by requests and 179's gate.
- **Requests** as an effect of `pr_opened` (not a draft) and of the event that marks a draft ready, in the domain and the projection: users and teams, less the author; `asCodeOwner` true; the timeline's `review_requested` items by the author; REST's `requested_reviewers` and `requested_teams`; `updatedAt` unmoved beyond the opening's own bump. IDs from the opening's sequence (`ids.Child`). Someone the author also asks isn't asked twice.
- **Refused by name**: a push or a base change that would bring in an owner not already asked (B19), an owner that is an App's bot (B18), a team with review assignment on. Check first that no story or lab repository has such a file.
- `repos/codeowners-errors` with its row (`contents=read`), `ref` honoured, 404 without a file; `Invalid pattern`, `Invalid owner` and `Unknown owner` with the spec's `message` layout.
- A private repository of a Free organisation: the file has no effect (GitHub's plans list code owners beside protection).

## Out of scope

"Require review from code owners" (179). The file view's ownership tooltip.

## Done when

- [ ] The domain and the projection agree on who is asked, after every event.
- [ ] Workflow test `TestConsumerRoutesReviewsToOwners` in `internal/server` (a CODEOWNERS file pushed to `main`, a pull request opened over REST that changes two owners' files: both, one a team, are asked, over both APIs; a draft asks nobody until ready; a bad line shows in `codeowners/errors`), registered in `cmd/contracts`.
- [ ] Docs: [CODEOWNERS](../../docs/domain-branch-protection.md#codeowners), the build state; the rows on `asCodeOwner` in `docs/graphql-pull-requests.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
