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

- [ ] A workflow test: each action delivered once, validated, with the pull request equal to its `GET`.
- [ ] A row in `cmd/contracts/contracts.txt`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 250, 251.
