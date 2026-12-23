# 178: CODEOWNERS and the reviews it asks for

Depends on: 166

In parallel with: 171, or any REST or GraphQL protection card.

## Goal

The twin reads a repository's CODEOWNERS as GitHub does, asks the owners to review a pull request that changes their files, and lists the file's errors.

## Context

[CODEOWNERS](../../docs/domain-branch-protection.md#codeowners) has the locations, the matching table, who counts as an owner, when requests are made and what is refused (B17 to B19). Review requests today come from `review_requested` alone, and `ReviewRequest.asCodeOwner` is a constant false (`convert_pr.go`). Changed files are the pull request's ([changed files](../../docs/domain-pull-requests.md#changed-files)).

## In scope

- A new package, `internal/codeowners`: parse (lines, comments, errors with line and column), match (last line wins, gitignore's rules less three), owners of a path. No knowledge of repositories. A table test of the doc's patterns, and the docs page's own example file.
- Who an owner is, in `prdomain`: a user with write, a visible team with write on the repository, an email that is one of a user's. Shared by requests and 179's gate.
- **Requests** as an effect of `pr_opened` (not a draft) and of the event that marks a draft ready, in the domain and the projection: users and teams, less the author; `asCodeOwner` true; the timeline's `review_requested` items by the author; REST's `requested_reviewers` and `requested_teams`; `updatedAt` unmoved beyond the opening's own bump. IDs from the opening's sequence (`ids.Child`). Someone the author also asks isn't asked twice.
- **Refused by name**: a push or a base change that would bring in an owner not already asked (B19), an owner that is an App's bot (B18), a team with review assignment on. Check first that no story or lab repository has such a file.
- `repos/codeowners-errors` with its row (`contents=read`), `ref` honoured, 404 without a file; `Invalid pattern`, `Invalid owner` and `Unknown owner` with the spec's `message` layout.
- A private repository of a Free organisation: the file has no effect (GitHub's plans list code owners beside protection).

## Out of scope

"Require review from code owners" (179). The file view's ownership tooltip.

## Done when

- [x] The domain and the projection agree on who is asked, after every event.
- [x] Workflow test `TestConsumerRoutesReviewsToOwners` in `internal/server` (a CODEOWNERS file pushed to `main`, a pull request opened over REST that changes two owners' files: both, one a team, are asked, over both APIs; a draft asks nobody until ready; a bad line shows in `codeowners/errors`), registered in `cmd/contracts`.
- [x] Docs: [CODEOWNERS](../../docs/domain-branch-protection.md#codeowners), the build state; the rows on `asCodeOwner` in `docs/graphql-pull-requests.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built**

- [`internal/codeowners`](../../internal/codeowners/codeowners.go): the parser, the matcher and the error layout, with a table test of the doc's patterns, the docs page's own example file and the REST description's example errors.
- [`prdomain.CodeOwners`](../../internal/eventlog/prdomain/codeowners.go): who owns a path and who of them counts, once, for the domain's index and the projection's tables. Each gives it an `OwnerDirectory`.
- Requests as an effect of `pr_opened` and `pr_ready_for_review`: `prdomain` keeps them, and prproj's `code_owners` system writes them. `ReviewRequest.asCodeOwner`, the timeline and issue events, `requested_reviewers` and `requested_teams` show them.
- `repos/codeowners-errors`, with its row (`contents=read`) and fields. `internal/scope` had the operation already.
- **Webhooks**: one `review_requested` per owner, after `opened` or `ready_for_review`, sent by the cause's actor. GitHub's docs settle when owners are asked and what the action means, not the order or what `opened` lists: believed, W70.
- **Tests**: `TestConsumerRoutesReviewsToOwners` and `TestCodeOwnerWebhooks`, both registered as contracts; `TestCodeOwnersNotImplemented` (the refusals over both APIs); `TestCodeOwnersAgree` (the oracle, after every event), `TestCodeOwnerRequests`, `TestReviewRequestsPage`; the domain's in `codeowners_test.go`.

No story, lab repository or capture has a CODEOWNERS file, or `asCodeOwner` in an answer, so everything here is believed and no ID, SHA or sequence number moved.

**Refused by name** (`ErrOwnersUnmodelled`): a push, merge, base change or reopening that brings in an owner never asked (B19); a draft made ready whose owner was asked before and withdrawn, or has reviewed it (B40), or one that is closed; an App's bot as an owner (B18); a team with review assignment on; a file that is a symlink or a submodule; a repository whose plan isn't known, a private one of a user's included. `codeowners/errors` of a file that has no effect (B44).

**Decisions**, all believed

- An owner someone else also asks keeps the last request's kind: asked by hand, `asCodeOwner` is false.
- An email counts if it is a user's noreply address or one they verified (B41).
- The base branch moving asks nobody and is not refused, a new CODEOWNERS file included (B43). Refusing it would stop most merges to a repository with such a file.
- A request made by hand after owners were asked takes `ids.Child(seq, 0)`, so that IDs keep the order of asking. Where no owner was asked, IDs are as before.
- New questions B40 to B45 and W70, in the capture lists too.

**Tests, lists and fixtures that changed**

- The oracle in `prproj` compares two more things: the teams asked, which it didn't, and who was asked as a code owner. One constant moved out of `checkPull` for its length.
- The webhook lists have three more lines for a pull request's `requested_teams`, which no payload test had with a team in it: `parent` is extra to the schema, and `enterprise_id` and `ldap_dn` are left out, as in every recorded answer.
- No expectation was removed or loosened, and no seed, story, recording, declaration or event type changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** `repos/codeowners-errors` has its reason in `gitRESTUnmatched`: nothing in GraphQL that the twin serves shows it. What the suite selects, samples or skips didn't change otherwise. Its worlds have no CODEOWNERS file, so it compares `asCodeOwner` only as false; the workflow test compares both APIs with it true.

**Found, not fixed**

- **A team asked to review blocks reviews through the API.** `reviewwrite.TeamAsked` answers 501 to any review, review comment or reply while a team is asked, and a CODEOWNERS file now asks teams by itself. A reviewer App meets it on any pull request a team owns files of: [review-while-team-asked](../backlog/review-while-team-asked.md).
- `teams-domain` in the backlog is out of date: teams are requested reviewers since milestone 4.

**For [179](../ready/179-strict-review-rules.md)**

- `LoadCodeOwners(info, tip, dir)` reads the file at the base's tip, then `(*CodeOwners).Of(path)` gives the owners of that path who count. A nil `*CodeOwners` owns nothing. In the domain call `d.codeOwners(rs, store, branch)`; in prproj, `codeOwnersOf(ctx, q, repo, branch)`.
- `Of` leaves the author in, and says nothing of review assignment: those are `ToAsk`'s. A `CodeOwner` with `Team` set is a team: whether an approver is a member is still to be asked.
- `Of` can fail with `ErrOwnersUnmodelled`, for a bot. Both APIs already answer it as not implemented where a write is refused with it; a system that meets it in a tick needs a rule, since the base's file can change without a check.
- `ErrOwnersUnmodelled` has no check on a push to the base: today only an opening, a ready and a head's move read the file.
