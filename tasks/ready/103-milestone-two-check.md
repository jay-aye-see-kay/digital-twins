# 103: Check milestone 2 at 100%

Depends on: 089, 090, 091, 092, 093, 094, 095, 096, 097, 098, 099, 100, 101, 102, and the recording cards 046 and 050

Needs test org: yes, unless card 050 and every card's confirming capture is done. MET needs every in-scope operation recorded in both API versions (`issues/list-dependencies-blocking` in `2026-03-10` is missing at planning), so it can't be reached offline.

## Goal

Milestone 2 is shown to be at 100% by card 047's definition, or the gap to it is listed card by card.

## Context

- [How a milestone is scored](../../docs/milestones-scope.md#how-a-milestone-is-scored): MET when every in-scope REST operation is in the operations table (`internal/github/optable`), every in-scope GraphQL field and mutation is in `fields.txt`, every in-scope operation has a recorded call in both versions, and the milestone's scenarios (`issues-rest`, `issues-graphql`) replay with no unexplained, not-implemented or fixable divergence (only `nothingToFix` causes remain, `internal/fidelity/milestones.go`).
- At planning (card 088, 2026-12-09): REST 9 of 65 implemented, recorded 65 in `2022-11-28` and 64 in `2026-03-10`; GraphQL 67 of 563 fields and 0 of 38 mutations; values 86,931 compared, 16,805 matched, 0 not implemented, 70,122 fixable (all under `causeM2`), 4 nothing to fix, 0 unexplained. Writes 23,167 compared, 9,197 matched (39.7%).
- `causeM2` (`declarations_050_milestone2.go`) is the blanket each card's own declarations come before. Charlie's shadowed content is `causeFlagged`, nothing to fix.

## In scope

- Run `mise run fidelity` and read milestone 2's block. For each shortfall, say which card owns it and why it's left, or fix it if it's small.
- Remove `causeM2`. Every divergence it still covers is either fixed or declared under its own cause, and each declaration in milestone 2's scenarios is a `nothingToFix` cause with a reason that still holds.
- Re-record any scenario a card changed the twin's understanding of (with the human, against the test org), and check no recording was edited to make the twin pass.
- Check the believed rules the cards wrote down: each is confirmed by a recording now, or listed in `docs/domain-issues.md`'s open questions as still believed.
- Update [milestones](../milestones.md) if the milestone's status or what is left changed, and the milestone's open items in [milestone scopes](../../docs/milestones-scope.md).

## Out of scope

- Fixing large gaps: they go back to their card, or a new card.

## Done when

- [ ] Milestone 2's block reads MET, or every shortfall is listed with its owning card.
- [ ] `causeM2` is gone, `tasks/milestones.md` says milestone 2's status, and `mise run verify` passes.

## Progress

2026-12-14 (offline; card 050's remaining sittings and card 046's personas are still blocked):

- **`causeM2` is gone.** What it still covered (270 values in `issues-rest`) is declared in `declarations_103_milestone2.go` under the causes the earlier cards found for the same values: admin's comments left out of issue #3's (#9's) count (card 094's `causeHiddenAccounts`), the type-filtered lists leaving admin's issues out (093's `causeListHidden`), bravo's refused assignment of admin on #1 (#7) (091's `causeBravoRefused`), and admin's hidden rocket (096's `causeHiddenReactions`). Replay: 0 unexplained, no stale declaration.
- `mise run fidelity`'s milestone 2 block: REST 65 of 65 implemented, recorded 65 in `2022-11-28` and 64 in `2026-03-10`; GraphQL 551 of 563 fields, 38 of 38 mutations; values 86,207 compared, 72,602 matched, 14 not implemented, 13,016 fixable, 575 nothing to fix, 0 unexplained. Not MET.
- **Shortfalls, with their owners:**
  - Recording: `issues/list-dependencies-blocking` in `2026-03-10` (card 050's sittings).
  - 12 GraphQL fields gated until a capture shows them: `TransferredEvent.*` (5) and `IssueTimelineItemsConnection.updatedAt` (card 100's choice), `PinnedIssueComment.id`, `databaseId`, `fullDatabaseId` and `UserContentEdit.id`, `diff` (094), `User.issueTypes` (090). Owner: card 102's field-by-field reads (`issues-fields.sh`, backlog m2-dry-run-twin-gaps), run in card 050's sittings.
  - 14 not implemented: `issues/list-for-repo` (13, the parameters it refuses) and `Repository.issues(filterBy: {viewerSubscribed})` (1, the capture contradicts the modelled subscriptions). Owner: backlog issue-write-unknowns, which needs captures.
  - 13,016 fixable, nearly all of three causes "for no reason the captures show": events lists (`causeEventsOff`, 5,126), issue lists leaving admin's issues out (`causeListHidden`, 3,610), and bravo refused on admin's issue (`causeBravoRefused`, 1,504).
- **For Jack, a decision this card can't make alone.** Since 2026-12-13 GitHub is known to have flagged `ghtwin-admin` (search.sh: "User flagged as spammy."), and everything under those three causes is what a flagged account's content looks like to others, as charlie's does (`causeFlagged`, nothing to fix): admin's issues left out of lists, its issue a node bravo can't resolve (so bravo's close and assignment were refused), its comments and reactions left out of counts. If admin was already flagged on 2026-12-03, these are `causeFlagged` too, and milestone 2's fixable count falls to a few hundred. Either reclassify them (nothing to fix, as charlie's), or model the hiding of a flagged account's content in the twin (it has `UserFlagged` since card 049's search work), which would turn them into matches and charlie's declarations with them. The events lists' extra assignment and close "from bravo's refused writes" doesn't fit either reading, and stays a question for the test org.
- **More evidence on when admin was flagged** (card 115, 2026-12-14): `git-rest` refused admin's commit search as flagged at 15:40:20 on 2026-12-03 (step 326), where `issues-rest` had answered its issue search at 15:26:50 (666) and its label search at 15:26:50 (669). So search refused admin from some time in those 14 minutes, after `issues-rest`'s captures. If the hiding of its content began with the search refusal, the issues captures predate it, which argues against reclassifying their causes as `causeFlagged`; if GitHub hides content before it refuses search, it doesn't. The lab now tells the flag at 15:40:19.
