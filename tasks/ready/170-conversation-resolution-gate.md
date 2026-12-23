# 170: Conversation resolution in the merge gate

Depends on: 167

In parallel with: 168. Not with 169 (both add to the merge's gate); whichever is second asks 169's function who skips it.

## Goal

A rule with `required_conversation_resolution` holds the merge while a review thread is unresolved, and lets it go when the last one is resolved. An App that starts a thread blocks a merge with it.

## Context

[What a rule does to a merge](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge), the conversations row and bullet; B10 for outdated threads, which count. Threads and their resolution: [review threads](../../docs/domain-pull-requests.md#review-threads-and-comments); `resolveReviewThread` and `unresolveReviewThread` are served for people, and for an App on its own threads ([App writers](../../docs/app-writers.md#inline-comments-and-threads)).

## In scope

- `conversations` off the refused list; the switch in `PUT` and in the rendered rule needs nothing but that.
- The block, pure and shared by domain and projection: any thread of the pull request that isn't resolved, on a line or a file, outdated or not. Threads of a pending review aren't there until it is submitted. A deleted thread is gone.
- Placed after reviews and before checks. `BLOCKED` in both APIs, recomputed in the tick of a review, a comment that starts a thread, a resolution, an unresolution, a deletion, and a rule change. The refusal is a 405 and `UNPROCESSABLE` with the doc's words, marked W.
- An admin skips it, a bypasser of pull requests doesn't.

## Out of scope

Who may resolve a thread (unchanged). A thread resolved by another App: still refused by name.

## Done when

- [ ] The domain and the projection agree after every event, in the test that checks the other gates; cases for each trigger above, and a thread outdated by a push.
- [ ] Workflow test `TestConsumerResolvesToMerge` in `internal/server` (the rule set over REST; an approved pull request with an open thread is `BLOCKED` and a merge a 405; resolved over GraphQL, `CLEAN` and merged; unresolving another blocks again), registered in `cmd/contracts`.
- [ ] Docs: the conversations bullet in [what a rule does to a merge](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge); the build state.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
