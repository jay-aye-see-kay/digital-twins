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

- [ ] A workflow test over the control plane: a pull request's whole life by REST, GraphQL and `git push`, each step owing exactly the expected deliveries in order. If 183 has landed, sent to a consumer.
- [ ] Each payload's `pull_request` equals `GET /pulls/{n}` with the installation's token at that moment, but for the listed fields.
- [ ] A payload read after later changes still shows its own moment; one with `push_visibility_delay` or `mergeable_delay` on shows what REST would.
- [ ] An App without the permission, without the repository, or not subscribed gets nothing.
- [ ] The sending test is registered in `cmd/contracts/main.go` once 183 is in; otherwise say so in the Outcome and 192 covers it.
- [ ] The `pull_request` row in `docs/webhooks.md`; [domain-pull-requests](../../docs/domain-pull-requests.md) only if a rule there changes.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, and with 186 or 187.
