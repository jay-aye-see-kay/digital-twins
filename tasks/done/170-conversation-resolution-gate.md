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

- [x] The domain and the projection agree after every event, in the test that checks the other gates; cases for each trigger above, and a thread outdated by a push.
- [x] Workflow test `TestConsumerResolvesToMerge` in `internal/server` (the rule set over REST; an approved pull request with an open thread is `BLOCKED` and a merge a 405; resolved over GraphQL, `CLEAN` and merged; unresolving another blocks again), registered in `cmd/contracts`.
- [x] Docs: the conversations bullet in [what a rule does to a merge](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge); the build state.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** `required_conversation_resolution` holds a merge while a review thread is unresolved, from a seed and over REST. All of it is believed: no capture has such a rule, and the refusal's words are a guess (B1).

- **The block**: `prdomain.ConversationsOpen` in [conversations.go](../../internal/eventlog/prdomain/conversations.go), asked by the merge (`Domain.conversationsGate`, after the reviews and before the checks) and by the projection. Who gets past it is `WhoPasses`: an admin the rule doesn't include; not a bypasser.
- **The state**: the `checks_gate` system also keeps `pulls.conversations_open`, now in the tick of a review, a thread resolved or unresolved and a review comment deleted too. `Pull.MergeState` reads it as `BLOCKED`, under the push lag as well.
- **The refusal**: `ErrConversationsOpen` is `pullwrite.MergeConversationsOpen`: REST's 405 with the protected branches article, and GraphQL's `UNPROCESSABLE`. `merge-async` refuses it by name, an admin's without `bypass_rules` too.
- **Tests**: `TestConversationsOpen`, `TestMergeConversations` (which threads, whom, in what order), `TestMergeStateFromConversations` (every trigger, checked against the domain after every event), `TestMergeStateConversationsUnderLag`, `TestConsumerResolvesToMerge`, and `TestConsumerAppHoldsMerge`, where an App's thread alone holds a person's merge, over each API. The last two are registered as contracts.

**Decisions**, in [what a rule does to a merge](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge):

- A closed pull request keeps its last state, as for the checks, and is worked out again when it is reopened.
- Where an App's unknown verdict makes the state `UNKNOWN`, an open thread makes it `BLOCKED`, as a required check does. The merge itself still meets the reviews first, so it is refused by name.
- B10's minimized comment can't happen: the twin minimizes no review comment.

**Existing tests changed:**

- `TestUnbuiltProtectionSettings` and `TestProtectionUnbuilt`: the rows for conversations are gone, as it is built.
- `TestProtectionEvents`: two more writes, the setting on and off again.
- `TestMergePastProtection` and `TestWhoMergesPastARule`: a block more, and every pull request in them now has an open thread, which only the rule that asks minds. Nothing they expected before changed.
- The domain and projection oracle compares the new column on open pull requests.

**Fidelity**: unchanged, 95.8%: 562,801 values compared, 23,632 diverged, 0 unexplained.

**Agreement suite.** Nothing it selects, samples or skips changed.

**For later cards:**

- [171](../ready/171-app-pull-merges.md): an App's merge meets the block with no more work. `TestMergePastProtection` has the App rows at the domain.
- [172](../ready/172-app-gate-protection.md): add `"required_conversation_resolution": true` to the `PUT`. Dana's thread in the `app-writers` story is open from the start, so it holds the merge until someone resolves it, and an App can't (another actor's thread is refused by name). `gate`'s own comment on the diff (step 4) starts a thread too, and `gate`, without `contents:write`, can't resolve it: a person has to.
- [177](../ready/177-graphql-protection-mutations.md): `requiresConversationResolution` needs only the input.
- 164 and 169 link this card in `ready/`.
