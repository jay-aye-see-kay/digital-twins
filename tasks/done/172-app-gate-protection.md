# 172: The App review gate on GitHub's own protection

Depends on: 168, 170, 171

In parallel with: 173.

## Goal

`TestAppReviewGate` runs without the control plane for its rules: the owner protects `main` through GitHub's API, the App's check, approval and unresolved thread hold the merge because GitHub's rule says so, and the App merges.

## Context

The point of milestone 6 for its first consumer: developing an App that reviews pull requests against the twin. [The test](../../internal/server/app_review_gate_workflow_test.go) and its [walkthrough](../../docs/app-writers.md#a-review-gate). Today step 1 seeds the rules with `/_twin/events`, an unresolved thread blocks only by the consumer's own policy, and bob merges. `acme` is on the Team plan in this story (166), as a private repository's protection needs. Milestone 7's last card drives the same App from webhooks, so keep the consumer's steps callable on their own.

## In scope

- Step 1: owen's `PUT /repos/acme/shop/branches/main/protection`: one approval, stale ones dismissed, `gate` required and pinned to the App `gate` by `app_id`, conversations resolved, nothing else. Read back by owen over both APIs; `BLOCKED` after it.
- Step 7: `mender`'s thread blocks by the rule. Show it alone: with the check green and an approval in place, the merge is still refused with the conversation's words; keep the failed check as a step after.
- Step 9: resolving, approving and passing the check, each shown to be needed; then `mender` merges, not bob. `gate`, without `contents:write`, is refused first.
- `/_twin` is left only for the two hours.
- `TestAppReviewGateRefusals` gains what an App may not do to the rule: `mender` reading and writing protection without `administration`.
- The hand-run recipe in the doc sets the rule with `curl`.

## Out of scope

Webhooks. New twin behaviour: a gap found here goes to its own card's area as a fix, or a backlog idea.

## Done when

- [x] `rg '_twin/events|rule_created' internal/server/app_review_gate_workflow_test.go` finds nothing; the steps and their registrations in `cmd/contracts` match; `mise run contracts` passes.
- [x] Docs: [a review gate](../../docs/app-writers.md#a-review-gate): its table, the bullets on who blocks and who merges, the recipe.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** `TestAppReviewGate` is held by `main`'s own rule, set and read back by owen over GitHub's API, and `mender` merges. `/_twin` only lets two hours pass. No code of the twin changed: tests, contracts and docs alone. All of it is believed.

The ten steps and their names are as they were. What changed in them:

- **1**: owen's `PUT`: one approval that a push dismisses, `gate` pinned to the App by `app_id` (read from `GET /apps/gate`), conversations resolved, nothing else. Read back over both REST versions and GraphQL, then `BLOCKED`.
- **2 to 4**: As before.
- **5**: The refusal goes from the approval, to dana's thread, to `gate`'s, to the check. Alice resolves both threads.
- **6**: As before, but `gate`'s outdated thread is resolved.
- **7**: `mender` starts its thread, approves, and `gate` passes the check: the thread alone holds the merge. Then `gate` fails the check, and bob dismisses the approval.
- **8**: As before.
- **9**: Alice answers; `mender` approves, then resolves; `gate` passes the check; the refusal names what is left after each. `gate`'s merge is no-grant over both APIs, and `mender` merges.
- **10**: As before, with the rule among what is replayed and what an outsider can't find, and who merged among what everyone reads alike.

`TestAppReviewGateRefusals` gains `the-rule-without-administration`: `mender` reads, sets, changes and removes the rule over REST and reads it over GraphQL, each no-grant. Its world is protected by the same `PUT`.

**Decisions**

- **bob dismisses `mender`'s approval at the end of step 7.** The twin refuses a change of base while an approval stands under a rule that dismisses stale ones, so step 8 needs it gone, and an App's dismissal under a review rule is refused by name.
- **Approving comes before resolving in step 9.** Reviews are named before conversations, so in the other order nothing shows that resolving was needed.
- **Every refused merge is tried by bob and by `mender`**, over both APIs, and the state is `BLOCKED` each time.
- **GraphQL's read of the rule leaves out `requiresConversationResolution`**, which it doesn't serve until [176](../ready/176-graphql-protection-reads.md). An App's GraphQL mutations of a rule wait for [177](../ready/177-graphql-protection-mutations.md).

**Expectations changed**, all in `app_review_gate_workflow_test.go`:

- Step 5: with both approvals, the merge was refused for the check in progress; now for the threads first, then the check, in the same words as before.
- Step 6: `gate`'s outdated thread was unresolved; it is resolved, by alice in step 5, or step 5 couldn't end `CLEAN`.
- Step 7: gains an approval, a passed check and a dismissal before it ends as it did, with the check failed.
- Step 9: bob merged; `mender` does.
- `blocked` is `unsettled`: it says whether the consumer's own thread is open, and no longer what blocks.

**Hand-run recipe**: run as written on another port, from the doc's own text. It ends in `blocked` and the refusal for the missing approval.

**Fidelity**: unchanged, 95.8%: 562,801 values compared, 23,632 diverged, 0 unexplained.

**Agreement suite.** Nothing it selects, samples or skips changed.

**No gap found** in what 166 to 171 built, and no new backlog idea.

**For later cards:**

- [192](../ready/192-example-reviewer-app.md): `gateRule` is the rule as a `PUT` body, and `protectsMain` finds the App's ID as an owner would. The consumer's acts are each a method (`startRun`, `completes`, `marks`, `approves`, `startsThread`, `settlesThread`, `merges`), apart from what the steps assert. With an App that both approves and leaves a thread, a person must dismiss the approval before anyone changes the base.
- [176](../ready/176-graphql-protection-reads.md) and [177](../ready/177-graphql-protection-mutations.md): `graphRule` can read the conversations setting, and `ruleRefusals` can try the mutations.
- 164, 168, 170 and 171 link this card in `ready/`.
