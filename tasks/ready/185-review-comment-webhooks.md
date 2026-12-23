# 185: Review, thread and comment webhooks

Depends on: 184 (it shares the pull request object and its smaller variant)

## Goal

An App learns of reviews, inline comments, threads resolved and conversation comments.

## Context

[Events](../../docs/webhooks.md#events). The `pull_request` in these payloads is a smaller object than `pull_request`'s own, without counts and merge state. `rest`'s `review`, `reviewComment` and `issueComment` make the rest.

## In scope

- `pull_request_review`: `submitted`, `edited`, `dismissed`. A pending review sends nothing; submitting sends `submitted`, then `pull_request_review_comment` `created` for each comment.
- `pull_request_review_comment`: `created` (alone, a reply), `edited` with `changes`, `deleted` with the comment as it was.
- `pull_request_review_thread`: `resolved`, `unresolved`, with the thread's comments.
- `issue_comment`: `created`, `edited`, `deleted`, on issues and pull requests, needing **Issues** read. `pinned` and `unpinned` are `withheld`.
- `withheld`: a review dismissed by a push (W5).

## Out of scope

`commit_comment`, reactions (GitHub has no webhook for them), minimising (none documented).

## Done when

- [ ] A workflow test: a person reviews with two inline comments, the App replies and comments, the person resolves; both APIs, exact deliveries in order. The App gets its own, with its bot as `sender` (W12).
- [ ] Each `review`, `comment` and `issue` equals REST's at that moment for the installation, `author_association` included.
- [ ] An App with Pull requests and not Issues can't subscribe to `issue_comment`, by name.
- [ ] The sending test is registered in `cmd/contracts/main.go` (once 183 is in).
- [ ] Their rows in `docs/webhooks.md`; [app-writers](../../docs/app-writers.md) links to them.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, 186, 187 or 188.
