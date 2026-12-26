# 328: GraphQL asks for contents, and a merge commit can be pushed

Depends on: none

## Goal

An App's token that may not read a repository's contents can't read them over GraphQL either, and a push that git takes isn't refused by the twin.

## Context

Both were found reviewing card 325 and are older than it. A token with `permissions: {}`, and the base world's CI App, read a private repository's file text and history through `object(expression:)`, where REST answers 403 and git refuses. And merging another branch into an open pull request's head and pushing the merge was refused with `invalid git object: tree …`, for a person too; the cause isn't traced.

## In scope

- Every GraphQL field that shows what REST guards by `contents`, by the table the twin has of permissions: text, trees, commits and history, blame, comparisons, refs, releases' tags, `mergeCommit` and the rest. What a refusal looks like (`null` with an error, which type) from GitHub's documentation, else believed. Public repositories as REST has them.
- The same comparison for the other permissions, as a test over the two tables: a field whose REST counterpart needs a permission and that asks for none is named, and either fixed or listed with its reason.
- The push: the cause, the fix, and a test with real git of merges into a head: two parents, an octopus, a merge that changes nothing, submodules, a file mode changed, and a criss-cross.

## Out of scope

- Users' tokens and their scopes. New GraphQL fields.

## Done when

- [ ] An App or a job without `contents` gets the same answer to "may I read this" from REST, GraphQL and git, in a table test over public and private repositories.
- [ ] No recording changes; where one speaks to it, it wins.
- [ ] Each of those merges pushes, and reads the same as in git.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
