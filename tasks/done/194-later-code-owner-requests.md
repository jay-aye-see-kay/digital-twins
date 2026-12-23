# 194: Code owners asked after the opening

Depends on: 178, 179

In parallel with: 195. Not with 196.

## Goal

A pull request in a repository with a CODEOWNERS file keeps working after it opens: a push, a base change or a reopening that brings in files of an owner never asked is served, not refused.

## Context

[CODEOWNERS](../../docs/domain-branch-protection.md#codeowners) refuses these by name (`ErrOwnersUnmodelled`) under questions B19 and B40. That stops the commonest thing a consumer does after opening a pull request: push again. No capture can be made (the lab's admin is flagged), so the rules are believed: find what GitHub's docs and third parties' tests or reports say (as `Unknown owner` was sourced in 178), and cite them in the doc.

## In scope

- **Evidence first.** For each of: a push to the head, a change of base, a reopening, and a draft made ready whose owner was asked before and withdrawn or has already reviewed (B40): does GitHub ask the new owners, with which actor on the timeline's `review_requested`, and is an owner whose request was removed by hand, or who has reviewed, asked again? Sources go in the doc's Sources, labelled D or T. A case no source settles keeps its refusal.
- The requests as an effect of the event that moves the files (`commits_pushed` and whatever else moves a head or a base, the git push path included), in the domain and the projection, with deterministic IDs (`ids.Child`), `asCodeOwner` true, the timeline and issue events, REST's `requested_reviewers` and `requested_teams`, and the `review_requested` webhooks 178 sends at the opening.
- What `updatedAt` does: the cause's own bump, no more, unless a source says otherwise.
- The oracle (`TestCodeOwnersAgree`) covers the new causes after every event.

## Out of scope

An App's bot as an owner (B18), review assignment, a CODEOWNERS file changing on the base (B43): 197.

## Done when

- [x] A workflow test in `internal/server`, registered in `cmd/contracts`: a pull request opened over REST, then a git push of a commit that touches a second owner's file: the second owner is asked, over both APIs, and the App hears of it.
- [x] Each case is served with its source cited, or still refused by name with the question kept open in the doc.
- [x] Docs: [CODEOWNERS](../../docs/domain-branch-protection.md#codeowners), B19 and B40 rewritten to what is left.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built**

- [`broughtOwners`](../../internal/eventlog/prdomain/codeowners.go): whom a push, a base change or a reopening asks, and with `readyOwners` a draft made ready. The checks and `askMovedOwners`, run after each event, share it. The projection's `code_owners` system does the same for every pull request the event moved, and keeps who was asked in a new table, `pull_owners_asked`.
- An App hears a `review_requested` for each, after the cause's own delivery (W70, widened).

**Evidence.** GitHub's docs speak only of an opening and a draft made ready. The rest is from public pages: a community discussion that says it of pushes, and the timelines of pull requests in `python/cpython` and `NixOS/nixpkgs`, which show the time, the actor and "as a code owner" of each request. About 350 pages were fetched as anyone sees them, and scanned by a script for these events: no API call and no credential. [The doc's Sources](../../docs/domain-branch-protection.md#sources) has each. They are believed (T), not recordings.

| Case | Now |
| --- | --- |
| A push, by anyone | Served: new owners are asked, by the pusher |
| A new base | Served, by who changed it |
| A reopening | Served, by who reopened it |
| An owner who has reviewed since they were asked | Served: not asked again, by any of these or a draft made ready |
| An owner whose request was withdrawn | Served for a push, a reopening and (inferred) a new base: not asked again |
| Someone asked by hand and withdrawn, whose files a push brings in | Served: asked, as an owner (one case seen) |
| A withdrawn owner, on a draft made ready | Refused (B40): nothing shows it |
| Someone who reviewed before they owned a changed file | Refused (B19): nothing shows it |
| A retarget from a deleted base that brings in an owner | Refused (B19): nothing shows it |

**Decisions**, all believed

- The whole diff counts, not only what the push touched. So a push, unlike the base moving alone (B43), asks the owners of a CODEOWNERS file changed since.
- An owner who pushes their own files to someone else's pull request is asked: only the author is left out (in B19).
- `updatedAt` moves by the cause's own bump, which no source contradicts.
- `push_visibility_delay` doesn't hold back the requests a push makes.

**Tests that changed, and why**

- `TestOwnersUnmodelled` lost its rows for a push, a contents write, two merges into the head, a new base, a reopening, and a draft ready again after a review: they are served, in the new `TestOwnersAskedLater`. It gained rows for what is still refused. `TestRetargetToOwners` is new.
- `TestConsumerRoutesReviewsToOwners` asserted that a push with a new owner is a 501; it asserts the request.
- `TestCodeOwnersNotImplemented` keeps its three writes, now with a reviewer who comes to own a file.
- `TestCodeOwnersAgree` runs a second story, with every new cause; `TestOwnersAskedByLaterCauses` has its events, actors and IDs.
- `TestCodeOwnersAskedByAPush` is the workflow: a git push by someone else, a new base and a reopening, over both APIs, with the App's deliveries. Registered as a contract.
- No seed, story file, recording, declaration or event type changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** What it selects, samples or skips didn't change.

**For later cards**

- 195: `ownerAsked` keeps a team from being asked twice, whichever way its request ends. `withdrawn` is set only by `pr_review_request_removed`, so a request that a member's review ends isn't taken for a withdrawal, and a draft made ready after it is served. That a team reviewed isn't asked again is inferred from users.
- 197: a push, a new base or a reopening whose changed files have a bot as an owner, or a team with review assignment on that wasn't asked, is refused through the same path. Public timelines like these may settle some of its cases.
- 196 is as planned.
