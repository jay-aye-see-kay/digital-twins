# 187: `push` and `status` webhooks

Depends on: 182

## Goal

An App learns of every branch and tag that moves, and of commit statuses.

## Context

[Events](../../docs/webhooks.md#events). Many event types move a ref: git pushes, contents writes, GraphQL commits, REST refs, merges, deletions, renames, forks and templates. Take a push from the refs before and after the event, not from a list of types. `push` has its own commit shape and a repository variant with more fields.

## In scope

- `push`: `ref`, `before`, `after` (zeros when made or deleted), `created`, `deleted`, `forced`, `base_ref`, `compare`, `commits` (at most 2048, oldest first, with `added`, `modified`, `removed` and `distinct`), `head_commit`, `pusher`. Tags too.
- The caps ([GitHub's page on `push`](https://docs.github.com/en/webhooks/webhook-events-and-payloads#push)): no `push` for tags when one git push has more than three, and none past 5000 branches. A git push is one event per ref today (`gitserve/push.go`, `AppendAll`), so record how many refs came together on the event, or refuse such a push's deliveries by name (`withheld`).
- `status`: with `branches` (at most 10) and the commit.
- Fields the twin has no source for (a pusher's email, `base_ref`'s rule) are left out, in the list with their reason. If the doc or schema doesn't settle what a branch rename, fork or template sends, that is `withheld` and a new open question.

## Out of scope

`create`, `delete`, `repository`.

## Done when

- [ ] A workflow test: a real `git push` of commits, a force push, a new branch, a tag and a deletion; a contents write; a merge; a status from an App and one from a user. Exact deliveries in order, `push` before `pull_request`'s and `check_suite`'s of the same cause where they are built.
- [ ] `commits` and file lists agree with REST's compare and with a clone.
- [ ] The sending test is registered in `cmd/contracts/main.go` (once 183 is in).
- [ ] Their rows in `docs/webhooks.md`; [git](../../docs/git.md#pushes) links to it.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, 184, 185, 188, 189 or 190.
