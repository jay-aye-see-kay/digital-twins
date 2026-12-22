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

- [x] No merge rule is decided in either API's handler.
- [x] Every answer of both APIs is unchanged: existing tests pass with their expectations untouched.
- [x] `mise run verify` passes, and `mise run fidelity`'s report is unchanged.

## Outcome

**One command merges**: `pullwrite.Merge` ([merge.go](../../internal/github/pullwrite/merge.go)) takes the viewer, the pull request, the merge asked for and the API's append function, and returns a `MergeOutcome`: a `MergeResult` (`Merged`, `MergedAlready`, or one of sixteen refusals) and what words it. REST's `pulls/merge` and `pulls/merge-async` and GraphQL's `mergePullRequest` call it, and are left with their input, their gates and one `switch` each. Lint keeps the switches exhaustive (tried: a case taken out fails). The domain's errors are read once, in the command, by which payload was refused.

- **The append** is `s.appender` and `r.appender`, taken out of `commandAll` and `commandAllEvents`, which use them too, so each API's gates (the write gate, an App that can't be rendered, an installation's reach) still stand in front of every append.
- **The asynchronous merge fits**, with two marks. Its rule about an admin without `bypass_rules` is in the command (`asyncBypass`), run only when the merge is asynchronous. The refusal of a merge queue stays in its handler, as input the twin doesn't model, and looks at the caller's role so that a caller without write is still refused for that first.
- **The pattern** is in [event log: commands](../../docs/event-log.md#commands).

**Tests, written and passing against the old code first**:

- `TestMergeAnswers`: one pull request with everything wrong with it, mended a step at a time, so each refusal is seen in its order with the whole answer of all three ways to merge, side by side. Before it, these had no test but the domain's or the replay in at least one API: a shared head in any of them; conflicts and two approvals over REST; a closed pull request, a rebase that can't be made and two approvals over GraphQL; a method turned off and a stacked pull request that can't move over `merge-async`; and the order itself.
- `TestMergeAnswersToUnmodelledInput`, `TestMergeAnswersToUnclearVerdict`, and `TestPullRequestMergeKindsRefused` and `TestMergePullRequestKindsRefused` for the fallbacks no world reaches.

**Differences kept**, each visible in an adapter: a merged pull request merged again (REST's first 200, captured, and a named 501 with a `sha` or a method; GraphQL refuses by name); the words for a conflict; and `merge-async`, which refuses by name what the background run would fail, and answers a closed pull request with the description's 400. No answer changed. What did change can't be reached: were the domain to refuse a merge as already existing, GraphQL would answer a twin error, as REST does, instead of words about opening a pull request.

**Suspected, not fixed**: GraphQL's batch append doesn't answer `prdomain.ErrAppPermission` with the integration's `FORBIDDEN`, as its single append and both of REST's do. No mutation that appends a batch is open to Apps, so nothing shows it today; it must be settled before one is. The [permission the merge needs of an App](../backlog/graphql-merge-app-permission.md) differs between the APIs too, as already recorded.

**Lines** (code without comments and blanks): REST's merge 118 to 87, `merge-async` 171 to 149, GraphQL's file 237 to 212, `pullwrite` 155 to 294, the append plumbing 522 to 536. So 1,203 to 1,278: the command is not less code. About 55 of the lines added are the list of results and the table of reasons.

**Verdict: worth it for some writes, not all.** What it buys is that the order of checks and the meaning of a domain error are written once, a new refusal can't be missed by an API, and differences are easy to see. It pays where both APIs choose between causes or repeat an ordered list of checks, and doesn't for a write of one event whose rules are the domain's `check`, which is most of them. The [next candidates](../backlog/shared-write-commands-next.md) are, in order, updating a pull request, updating an issue, submitting a review and updating a branch. Half of the value here was the side-by-side test, which is worth writing even where the command isn't.

`mise run verify`'s checks pass and `mise run fidelity`'s report is unchanged. Nothing changed in what the agreement suite selects, samples or skips.
