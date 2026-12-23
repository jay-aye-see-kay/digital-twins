# 184: `pull_request` webhooks

Depends on: 182

## Goal

An App learns of a pull request opened, pushed to, edited, closed, merged and the rest, with the payload GitHub's schema gives.

## Context

[Events](../../docs/webhooks.md#events) and [payloads](../../docs/webhooks.md#payloads). `rest`'s `pullObj` makes the object. The schemas differ by action: most have the full pull request plus eight of the repository's merge settings, while `synchronize`, `labeled` and `review_requested` have an inline variant without them. The validator says which.

## In scope

- `opened`, `edited` (`changes` with the old title, body, or base ref and SHA), `closed` (merged or not), `reopened`, `ready_for_review`, `converted_to_draft`, `review_requested` and `review_request_removed` (one per person or team), `labeled` and `unlabeled` (one per label, on pull requests only).
- `synchronize` with `before` and `after`, for each open pull request whose head an event moved: a git push, REST and GraphQL commits, update-branch, and a merge into the head. Fork heads too. Take the pull requests from the projection before and after, not a list of event types.
- `withheld` by name: the automatic retarget (W7), `assigned`, `milestoned`, `locked` and their opposites, and what isn't modelled.

## Out of scope

Reviews and comments (185), `push` (187), auto-merge and the merge queue.

## Done when

- [x] A workflow test over the control plane: a pull request's whole life by REST, GraphQL and `git push`, each step owing exactly the expected deliveries in order. If 183 has landed, sent to a consumer.
- [x] Each payload's `pull_request` equals `GET /pulls/{n}` with the installation's token at that moment, but for the listed fields.
- [x] A payload read after later changes still shows its own moment; one with `push_visibility_delay` or `mergeable_delay` on shows what REST would.
- [x] An App without the permission, without the repository, or not subscribed gets nothing.
- [x] The sending test is registered in `cmd/contracts/main.go` once 183 is in; otherwise say so in the Outcome and 192 covers it.
- [x] The `pull_request` row in `docs/webhooks.md`; [domain-pull-requests](../../docs/domain-pull-requests.md) only if a rule there changes.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, and with 186 or 187.

## Outcome

An App is told of a pull request `opened`, `edited`, `closed` (merged or not), `reopened`, `ready_for_review`, `converted_to_draft`, `synchronize`, `review_requested`, `review_request_removed`, `labeled` and `unlabeled`. Everything is believed: no delivery is recorded. How it works is in [webhooks](../../docs/webhooks.md#events).

**Built**

- `prproj/read_pull_state.go`: `PullStates`, a pull request as it is, for no viewer and past any consistency delay. It is what the rules compare.
- `internal/webhook/family_pull_request.go`: the event's own notice, then a comparison of every open pull request before and after, by repository and number. Branch moves are found by `prdomain.BranchMove`, so a new event type that moves a branch is covered without a line here.
- `internal/github/rest/payload_pull_request.go`: `pullObj`, whole, and what the action adds.
- The validator (`webhooktest`): an omission can name a field at any depth (`*.user.email`), a field the schema requires without describing is known, and `corrected.txt` lists where the schema contradicts recorded REST answers.
- Tests: the life of a pull request, sent to a consumer (a contract); a payload's own moment and both delays; forks, readable or not; who is told; what is withheld.

**Withheld, by name**: `assigned`, `unassigned`, `milestoned`, `demilestoned`, `locked`, `unlocked` (not served); the automatic retarget (W7); and what the new open questions name.

**New open questions**: W21 (a first body's `changes.body.from`), W22 (`synchronize` on reopening with another head), W23 (a branch renamed), W24 (an open pull request's head deleted), W25 (a label or milestone in use deleted), W26 (where the schema and REST differ), W27 (a team the App can't see), W28 (a review ending its author's request, which sends nothing). All are in the [capture idea](../backlog/capture-app-webhooks.md).

**Decisions**

- The six actions whose schema has the eight merge settings in the pull request itself get them there, as the schema says, though no published sample has them. The least sure part of the payload: W26.
- Otherwise the payload follows REST where the schema differs: labels' `archived_at` and `archived_by`, teams' `type`, `organization_id` and `notification_setting`, and a null `head.repo`. Left out, as REST leaves them out: the merge settings on `base.repo` and `head.repo`, `stack`, `enterprise`, accounts' `name` and `email`, and the rest in `omitted.txt`.
- The `closed` payload's `rebaseable` can differ from a `GET` made after it: GitHub is recorded to turn it false a second after the close.
- The stock reviewer App has no Members: read, so a team's review request is withheld for it (W27).

**Found, not fixed**: GitHub's docs ("Renaming a branch", read 2026-12-23) say an open pull request whose head branch is renamed is closed. The twin follows the rename and leaves it open. Added to the [capture idea](../backlog/capture-branch-rename.md).

**Tests changed**: no expectation. `newAppReviewer` takes server options, and the validator's test data has more in it.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 178**: a review request that another event causes (CODEOWNERS) needs its own notice. The rules announce `pr_review_requested` only, and nothing fails if a request is made as an effect. If the card makes requests that way, compare them before and after in `owePulls`, as heads are.

**For card 185**

- `AboutPull`, `onPull` and `PullStates` are there to reuse; `onPull` gives the pull request as it was and is, and owes nothing for a plain issue. It also announces moved branches as `pull_request` notices, so take the lookup, not the whole rule.
- A review payload's `pull_request` is REST's list form: `pullObj` with `full` false. The omissions and corrections under `webhook-pull-request-*` already match `webhook-pull-request-review-*`. If a payload renders a field one of them leaves out, the validator says so: narrow the glob.

**For cards 186 and 187**: `omitted.txt`'s `repository.*` and `nullable-simple-user.*` lines apply to theirs. For a push, `ref_created`, `ref_deleted` and `commit_reverted` are no longer in the `pull_request` family, and are still in `push`. Its deliveries come before `pull_request`'s.
