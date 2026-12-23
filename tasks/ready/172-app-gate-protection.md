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

- [ ] `rg '_twin/events|rule_created' internal/server/app_review_gate_workflow_test.go` finds nothing; the steps and their registrations in `cmd/contracts` match; `mise run contracts` passes.
- [ ] Docs: [a review gate](../../docs/app-writers.md#a-review-gate): its table, the bullets on who blocks and who merges, the recipe.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
