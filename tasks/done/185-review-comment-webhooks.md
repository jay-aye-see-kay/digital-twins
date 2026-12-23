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

- [x] A workflow test: a person reviews with two inline comments, the App replies and comments, the person resolves; both APIs, exact deliveries in order. The App gets its own, with its bot as `sender` (W12).
- [x] Each `review`, `comment` and `issue` equals REST's at that moment for the installation, `author_association` included.
- [x] An App with Pull requests and not Issues can't subscribe to `issue_comment`, by name.
- [x] The sending test is registered in `cmd/contracts/main.go` (once 183 is in).
- [x] Their rows in `docs/webhooks.md`; [app-writers](../../docs/app-writers.md) links to them.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, 186, 187 or 188.

## Outcome

An App is told of reviews (`submitted`, `edited`, `dismissed`), review comments (`created`, `edited`, `deleted`), threads (`resolved`, `unresolved`) and conversation comments on issues and pull requests (`created`, `edited`, `deleted`), its own included, with its bot as `sender`. Everything is believed: no delivery is recorded. How it works is in [webhooks](../../docs/webhooks.md#events).

**Built**

- `internal/webhook/said.go`: what the four families share. A notice about something said has its ID and, for an edit, the old text (`AboutSaid`); `said`, `resaid` and `unsaid` are the rules for one that is made, edited and deleted. The families are tables of these.
- `internal/github/rest/payload_said.go`: the four payloads, from REST's own `review`, `reviewComment`, `issueComment`, `issueObj` and `pullObj` (its list form).
- `prproj/read_said.go`: the reads the rules need, for no viewer. An approval that a moved head dismisses is found by comparing the standing verdicts before and after, for every type that moves a branch.
- The validator: an object that two branches of an `allOf` describe between them (an issue's author) has the members of both.
- Tests: the App answering a review inside its handler, over REST and GraphQL (a contract); a conversation step by step, each object compared with the installation's `GET` (a contract); a thread longer than a page; who is told; what is withheld.

**Withheld, by name**: `pinned` and `unpinned` (not served); an approval dismissed by a push or a merge into the head (W5); a first body given to a review (W21, widened); an edit that leaves the text as it was (W31).

**New open questions**, all in the [capture idea](../backlog/capture-app-webhooks.md): W29 (a review's `state`, empty `body` and `updated_at`), W30 (which moment an issue's `comments` is of), W31 (an edit that changes nothing), W32 (`updated_at` beside a thread), W33 (whether a reply or a comment made alone sends `submitted`).

**Decisions**

- **A review isn't quite REST's.** Its `state` is in lower case, its `body` null when there is none, and it has `updated_at`. The first two are in every published sample, and a consumer that compares `state` depends on it. So "equals REST's" in this card holds but for those three (W29).
- **A deleted comment is announced from the moment before**: the issue still counts it. The published sample has it so (W30).
- **A reply sends `submitted` and `created`**, as it is a review over both APIs, and users report it. An App that answers reviews gets a `submitted` with a null `body` for each reply (W33).
- REST's fields that the webhook schemas lack are kept, as in 184: Copilot's on reviews and review comments, an issue's `closed_by`, `issue_field_values`, `status` and `pinned_comment`, and the rest in `corrected.txt` (W26). Left out: a thread's `updated_at`, and what `omitted.txt` lists.

**Tests changed**: `TestWebhooksThatCantBeMade` expected a comment to be `withheld` as not built, and now expects `issue_comment` `created`. The validator's test data has an object shared by two `allOf` branches. `hookPayload`, a test helper, reads more members. No other expectation changed.

**Agreement suite**: nothing it selects, samples or skips changed.

**For cards 186 and 187**

- `said` and `oweIn` (`said.go`) suit any notice about one thing in a repository, though `AboutSaid` is this card's.
- `omitted.txt` and `corrected.txt` name `nullable-integration` and `integration`, the App in a comment, by its five `permissions` there. A check's own App is a schema of its own.
- A list by "not built" in a test breaks when a family is built: the new tests look at their own events only.

**For card 192**

- Skip deliveries whose `sender` is the App's own bot (or any `Bot`), or it answers itself forever. `deliver` stops after `max`, 1000 unless told.
- A review comment's payload has no thread ID. Over GraphQL, find the thread by its first comment's `databaseId`, or reply over REST by the comment's ID. A thread's payload has the node ID.
- A person's reply arrives as `pull_request_review` `submitted` (`commented`, null `body`) and then `pull_request_review_comment` `created` with `in_reply_to_id`: act on one of the two.
