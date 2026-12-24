# 252: `pull_request`'s remaining actions

Depends on: 184.

## Goal

The `pull_request` actions that [webhooks](../../docs/webhooks.md#events) lists under "Later" as cheap: `assigned`, `unassigned`, `milestoned`, `demilestoned`, `locked`, `unlocked`.

## In scope

- Each from its own cause, with the members the schema gives it (`assignee`, `milestone`). One per assignee, as for labels, if the docs say so.
- Whether an issue-side cause on a pull request also sends `issues`: from the docs; card 250 owns the `issues` family, so only say here what `pull_request` does.
- `events.txt`, `omitted.txt`, the table row and the "Later" paragraph. New open questions numbered from W100.

## Out of scope

`enqueued`, `dequeued` (the merge queue), `stacked`, `issue_comment`'s `pinned`.

## Done when

- [x] A workflow test: each action delivered once, validated, with the pull request equal to its `GET`.
- [x] A row in `cmd/contracts/contracts.txt`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 250, 251.

## Outcome

An App is told when a pull request is assigned, unassigned, put in a milestone, taken out of it, locked and unlocked. Everything is believed, not captured: from the pinned schemas and GitHub's docs.

- **Payloads.** The pull request is its `GET`'s, without the eight merge settings, which none of the six schemas has in it (W26). `assigned` and `unassigned` add the one `assignee`, so each person is a delivery. `milestoned` and `demilestoned` add the `milestone` as REST has it just after the cause (W101, new).
- **Withheld:** the `demilestoned` of a pull request that goes straight to another milestone (W100, new). Its `milestoned` is sent. A milestone deleted stays W25.
- **`issues`:** on a pull request these causes send their `pull_request` action, and on a plain issue no `pull_request`. Whether they also send `issues` is left to card 250.
- **Read for it:** `prproj.PullState` has the milestone's number, for the one that was left.
- **Tests.** `TestPullRequestFacetWebhooks` is the contract; `TestPullRequestWebhooksWithheld` has W100. `webhook-pull-request-milestoned` and `-demilestoned` share a named schema, `webhooks_pull_request_5`, so `omitted.txt` has its lines beside the globs'.
- **For card 250:** `omitted.txt` now has `webhooks_user` and `webhooks_user_mannequin`, which the `issues` schemas use too. If both cards add them, keep one line of each.
- The capture is in [the backlog](../backlog/capture-app-webhooks.md), item 10. The agreement suite is unchanged, and there is no new concurrent code.

`mise run verify` passes; fidelity: `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
