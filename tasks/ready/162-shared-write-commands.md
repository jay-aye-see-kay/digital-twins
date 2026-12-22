# 162: One command per write, tried on merge

Depends on: 159

## Goal

Merging a pull request is one command that REST and GraphQL both call. Each API only translates its input, its errors and its response.

## Context

`PullsMerge` and `MergePullRequest` each load the pull request, handle one already merged, call `pullwrite.Merge`, find the required approvals, build the causes and append them. A rule fixed in one can be missed in the other, and the agreement suite can't see a mistake both share. `pullwrite` and `reviewwrite` already hold the shared refusals.

## In scope

- A merge command that takes the viewer, the pull request and the merge asked for, and returns a typed outcome: merged, already merged, or a typed refusal carrying what either API needs to word it. It appends through the one append function, all or nothing.
- REST's and GraphQL's merges on it, and REST's asynchronous merge if it fits without bending the command.
- Where the two APIs differ on purpose (REST answers a repeated merge with the first one's 200, captured; GraphQL refuses it by name), the difference stays, visible in the adapter.
- A short doc section on the pattern: what belongs in a command and what in an adapter. Then a verdict on using it for the other writes, with a backlog card listing which come next, or saying why not.

## Out of scope

Moving any other write. Changing any answer.

## Done when

- [ ] No merge rule is decided in either API's handler.
- [ ] Every answer of both APIs is unchanged: existing tests pass with their expectations untouched.
- [ ] `mise run verify` passes, and `mise run fidelity`'s report is unchanged.
