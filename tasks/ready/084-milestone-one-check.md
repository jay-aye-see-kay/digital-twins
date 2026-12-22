# 084: Check milestone 1 at 100%

Depends on: 063, 064, 065, 066, 067, 068, 069, 070, 071, 072, 073, 074, 075, 076, 077, 078, 079, 080, 081, 082, 083, and the recording cards 048 and 049

Needs test org: yes, unless 049 and every card's confirming capture is done. MET needs every in-scope operation recorded in both API versions, so it can't be reached offline.

## Goal

Milestone 1 is shown to be at 100% by card 047's definition, or the gap to it is listed card by card.

## Context

- [How a milestone is scored](../../docs/milestones-scope.md#how-a-milestone-is-scored) and [card 047](../done/047-domain-scopes.md): MET when every in-scope REST operation is in the operations table (`internal/github/optable`), every in-scope GraphQL field and mutation is in `fields.txt`, every in-scope operation has a recorded call in both `2022-11-28` and `2026-03-10`, and milestone 1's scenarios replay with no unexplained, not-implemented or fixable divergence (only `nothingToFix` causes remain, `internal/fidelity/milestones.go`).
- At planning (card 056, 2026-12-08): REST 25 of 139 implemented, recorded 93 in `2022-11-28` and 84 in `2026-03-10`; GraphQL 127 of 501 fields and 0 of 19 mutations; 5,694 fixable values in `org-users`.

## In scope

- Run `mise run fidelity` and read milestone 1's block. For each shortfall, say which card owns it and why it's left, or fix it if it's small.
- Re-record any scenario a card changed the twin's understanding of (with the human, against the test org), and check no recording was edited to make the twin pass.
- Review every declaration milestone 1's scenarios still use: each must be a `nothingToFix` cause with a reason that still holds.
- Check the believed rules the cards wrote down: each is either confirmed by a recording now, or listed in [domain](../../docs/domain.md#open-questions) as still believed.
- Update [milestones](../milestones.md) if the milestone's status or what is left changed, and the milestone's open items in [milestone scopes](../../docs/milestones-scope.md).

## Out of scope

- Fixing large gaps: they go back to their card, or a new card.

## Done when

- [ ] Milestone 1's block reads MET, or every shortfall is listed with its owning card.
- [ ] `tasks/milestones.md` says milestone 1's status, and `mise run verify` passes.

## Progress

2026-12-14 (offline; card 049's `org-lifecycle` recapture is still blocked by the admin flag):

- `mise run fidelity`'s milestone 1 block: REST 139 of 139 implemented, recorded 139 in both versions; GraphQL 489 of 489 fields, 19 of 19 mutations; values 190,310 compared, 189,270 matched, 8 not implemented, 119 fixable, 913 nothing to fix, 0 unexplained. Not MET.
- Fixed here: `UserStatus.emojiHTML` with an emoji is gemoji's Unicode emoji in a div (`internal/emoji`, pinned in `specs/github/pins.env`; org-writes-graphql 036 and 037). `Query.topic(name:)` of a valid name no repository has is a `Topic` (020), with only its `id` not implemented; that let `causeOutsideTopics` go, since `topic(name: "github")` now matches.
- **Shortfalls left, with their owners:**
  - 8 not implemented: `search/users`'s `language:` qualifier (search 068). The twin doesn't detect a repository's language (REST's `language` is null), so an empty list would be a silent default. Owner: [search extras](../backlog/search-extras.md).
  - 119 fixable, `causeAsync` in the org-writes scenarios: reads trailing a write by a second or so. Owner: the `read_lag` item in [more consistency toggles](../backlog/more-consistency-toggles.md), which needs a capture of reads at 0, 1 and 2 s after a write first.
  - `org-lifecycle` is replayed from its 2026-12-09 capture with declarations until card 049 recaptures it, which needs admin.
