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

- [ ] A workflow test in `internal/server`, registered in `cmd/contracts`: a pull request opened over REST, then a git push of a commit that touches a second owner's file: the second owner is asked, over both APIs, and the App hears of it.
- [ ] Each case is served with its source cited, or still refused by name with the question kept open in the doc.
- [ ] Docs: [CODEOWNERS](../../docs/domain-branch-protection.md#codeowners), B19 and B40 rewritten to what is left.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
