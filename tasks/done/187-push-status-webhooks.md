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

- [x] A workflow test: a real `git push` of commits, a force push, a new branch, a tag and a deletion; a contents write; a merge; a status from an App and one from a user. Exact deliveries in order, `push` before `pull_request`'s and `check_suite`'s of the same cause where they are built.
- [x] `commits` and file lists agree with REST's compare and with a clone.
- [x] The sending test is registered in `cmd/contracts/main.go` (once 183 is in).
- [x] Their rows in `docs/webhooks.md`; [git](../../docs/git.md#pushes) links to it.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, 184, 185, 188, 189 or 190.

## Outcome

An App is told of every branch and tag that moves, and of every commit status. Everything about GitHub here is believed. How it works is in [webhooks](../../docs/webhooks.md#payloads).

**Built**

- `push` (`webhook/family_push.go`, `rest/payload_push.go`): the repository's refs are read before the event and after (`prproj.Reader.PushState`), and each that differs owes one. `prdomain.MovesRefs` says which event types are looked at; `TestMovesRefs` replays the story and the lab world and fails if another type moves a ref.
- `status` (`webhook/family_status.go`, `rest/payload_status.go`).
- `together{branches, tags, api}` on `commits_pushed`, `ref_created`, `ref_updated` and `ref_deleted`: how many refs one git push or one `updateRefs` wrote. It is absent for a ref written alone, so no existing log or fixture changes.

**Caps**: over three tags in a git push, nothing for its tags, deletions included; over 5000 branches, nothing at all. Three and four tags are tested with a real push; 5000 and 5001 only by an event that says so.

**Withheld by name**, each a new [open question](../../docs/webhooks.md#open-questions): a new ref with commits another ref had, as a branch stacked on another (W51); an annotated tag (W52); a ref that is neither a branch nor a tag (W53); a renamed branch (W54); a fork, a repository made with a first commit, and a template's other branches (W55); over 2048 commits, over 3000 files in a commit, and `updateRefs` over a cap (W58, of which only `updateRefs` is tested); a ref forced onto an unrelated history (W60).

**Left out** (`omitted.txt` has each reason): `base_ref` (W50); `compare` for several commits with nothing to compare to (W51); `distinct` where it can't be known (W56); the pusher's `email`, `date` and `username`, and the owner's `email` (W57); a commit author's `date`, and `username` for an unknown email; in a push's repository `public`, `role_name`, `permissions` and the merge settings. **Added** to the schema (`corrected.txt`): `user_view_type` on the accounts of a status's commit, which REST sends.

**From the published samples, not GitHub's docs** (W57, W59): the push's own `repository`, a commit's github.com `url`, the forms of `compare`, a status's time format and the order of its `branches`.

**Tests**

- `TestPushWebhooks` (the contract): the Done-when list, the App's own push and a refused one, each push compared with REST's compare and commits and with a clone, then sent to an App and replayed.
- `TestPushWebhooksAtTheEdges`, `TestStatusWebhookBranches`, `TestPushWebhookAudience`, `TestMovesRefs`, `TestWriteTogether`.

**Tests changed**

- `TestWebhooksThatCantBeMade`, "a repository made": no longer expects `push: not built`. Made without a first commit, it moves no ref.
- `TestConsumerReviewsOnAWallClock` (`cmd/github-twin`): the App also hears `push`, first. Its recorder trims the name of an event with no action.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 192**

- The reviewer App is subscribed to `push` already, so each push to a pull request reaches it three times: `push`, `pull_request` `synchronize`, `check_suite` `requested`. It should act on one. It isn't subscribed to `status`, which needs Commit statuses: read.
- An App's own push owes it a `push` too, with the sender `<slug>[bot]`: a loop, if it pushes on `push`.
- A branch made from another open branch is `withheld` (W51), so a story of stacked pull requests should make the branch by pushing new commits onto the default branch's history, or not wait for that `push`.
