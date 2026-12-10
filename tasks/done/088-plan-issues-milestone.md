# 088: Card the issues milestone

Depends on: 047, 053, and card 050's part 1 recordings (`issues-rest`, `issues-graphql`, which are in)

## Goal

Milestone 2 (issues at 100%) is split into numbered `ready/` cards from 089 on, each a good size for one subagent, ordered so independent ones can run two at a time.

## Context

Jack asked on 2026-12-09 for milestone 2 to be planned and implemented as far as this machine can, before the remaining captures are taken on the personal machine. As with card 056, this card's agent writes the milestone's cards into `ready/`. Card 047 (`docs/milestones-scope.md#milestone-2-issues`) says what's in scope: 65 REST operations, 563 GraphQL fields, 38 mutations; `docs/scope/` lists them. Card 050's recordings (61 of 65 REST operations in both versions, all 38 mutations) say what GitHub did; the rest of card 050 needs the test org.

Milestone 1 is the model for how the work was split and built (cards 063 to 087): one write core, `writeGate` in both APIs, `orgdomain.RefusalOf`, `botWrites`/`mutationWrites`, accepted scopes and permissions, viewer-scoped SQL reads binding `AccessKey`, agreement read-back tests per write domain, `WriteEffects`, and "believed" labels for anything no capture shows. The twin already serves a pull request's issue facet (labels, milestones, assignees, comments, reactions, lock on pull requests); plain issues are a 404 (`issues-domain`, folded into card [089](../ready/089-issues-domain-shape.md)). Issues and pull requests share a number counter per repository.

## In scope

- Read the milestone's scope and its replay divergences (`go run ./cmd/fidelity diff issues-rest`, `issues-graphql`, and the other scenarios milestone 2's operations appear in), and group them by root cause.
- Decide the domain shape first and write it as the first card: where plain issues live (the event log domain, the projection tables, how the pull request issue facet and plain issues share one model and one number counter), so the later cards build on it rather than each inventing a piece.
- One card per coherent piece after that (for example: issue reads; issue create, update, close, reopen, lock; comments; labels and milestones; assignees; events and the timeline; reactions; sub-issues and dependencies; issue types; issue and label search; the GraphQL fields per type), each with `Depends on` lines showing what can run in parallel, and with the shared files (`operations.txt`, `fields.txt`, `accepted_scopes.txt`, `accepted_permissions.txt`, `botWrites`, `mutationWrites`) called out so two cards in parallel touch them in separate blocks.
- Each card ends with its share of the milestone's divergences fixed or declared, and says which operations still need card 050's remaining recordings (a `Needs test org:` line).
- A last card that checks the milestone as card 047 defines it, as card 084 does for milestone 1.
- Fold in the backlog cards that belong to this milestone (`issues-domain`, `issue-sort-comments`, any other), moving or deleting them, and list the cards in [milestones.md](../milestones.md)'s milestone 2 row.

## Out of scope

- Doing the work. Calling GitHub or the test org.

## Done when

- [x] Milestone 2's cards are in `ready/` and [milestones.md](../milestones.md) lists them.

## Outcome

Milestone 2 is carded as 089 to 103, written from `issues-rest`, `issues-graphql`, the earlier scenarios milestone 2's operations appear in, `docs/scope/`, and one `mise run fidelity` run with `go run ./cmd/fidelity diff` of `issues-rest`, `issues-graphql` and `issues`. Nothing in this card called GitHub or the test org.

At planning (2026-12-09), milestone 2's block in `mise run fidelity` read:

- REST: 9 of 65 operations implemented (`issues/get`, `list-for-repo`, `get-comment`, `list-comments`, `list-comments-for-repo`, `list-labels-for-repo`, `get-label`, `reactions/list-for-issue`, `list-for-issue-comment`, all for pull requests only); recorded 65 in `2022-11-28` and 64 in `2026-03-10`. Only `issues/list-dependencies-blocking` lacks a `2026-03-10` call.
- GraphQL: 67 of 563 fields (`IssueComment`, `Label`, `Milestone` and `Reaction` basics, from the pull request work), 0 of 38 mutations.
- Values: 86,931 compared, 16,805 matched, 0 not implemented, 70,122 fixable, 4 nothing to fix (repository `size`), 0 unexplained. Writes: 9,197 of 23,167 matched (39.7%). Not MET.

**Divergences by root cause.** All 70,122 fixable values are the one blanket cause `causeM2` (`declarations_050_milestone2.go`). Under it:

- **No plain issues** (about 2,000 divergences on operations the twin already serves): `issues/get`, the comment, reaction and label reads 404 for a plain issue, and IDs the capture's creates returned can't bind. This is card 089's.
- **Operations not implemented** (about 5,800 divergences), led by `issues/update` (1,731), `issues/create` (665), `create-comment` (348), the sub-issue and dependency writes (about 750), and assignees, reactions and labels. By section, the largest are "events and the timeline" (24,000 values), "list: across repositories" (8,400), "sub-issues and dependencies" (6,100), "comments" (5,200), "list: states, sorts, filters" (5,100) and "edit: each field, and its bump" (4,400).
- **Outside card 050's scenarios**, milestone 2's operations appear in `ties`, `pr-bumps` and `edges` (`issues/create-comment`, 5,661 values, the largest such cause), `pr-bumps` (`issues/update`, assignees, labels, milestones, lock, reactions, `addReaction`), `merge-ok` (`issues/list-events`), `media-types` (`get-comment` with a media type), `new-repos` (`issues/create`, `create-label`, `delete-label`, `Repository.issues`, and `causeNoIssues`' 473 values), `graphql-shape` (`Repository.issues`) and `issues` (`mentioned`, milestone deletion). Each is in its card's Context.
- **Nothing to fix:** charlie's content is shadowed for everyone else (`causeFlagged`, card 091 and after), and ties in `sort=comments` follow no rule.

**The cards.** Every unimplemented REST operation (56) and mutation (38) is in exactly one card, and so is every unimplemented GraphQL field (496), checked against `docs/scope/` and `fields.txt`.

| Card | Scope | Depends on | Test org | Size |
| --- | --- | --- | --- | --- |
| [089](../ready/089-issues-domain-shape.md) | The domain shape: plain issues and the pull request facet as one model, one number counter, the nine existing reads serving plain issues, the write pattern's missing doc rows, the file layout for parallel cards | none | no | 2–2.5k |
| [090](../ready/090-issue-types.md) | Issue types: 6 REST operations, 3 mutations, `IssueType` | none | for `createIssueType`'s permitted case, Apps | 1–1.5k |
| [091](../ready/091-issue-lifecycle-rest.md) | `issues/create`, `update`, `lock`, `unlock`; the issue body; bumps | 089, 090 | for the other personas and Apps | 2k |
| [092](../ready/092-issue-lifecycle-graphql.md) | 10 mutations (create to transfer and delete), `Issue`'s core fields, `Repository.issue`, the agreement entity | 089, 090 | for 3 permitted cases | 2k |
| [093](../ready/093-issue-lists.md) | 3 REST lists and `list-for-repo` in full; 5 GraphQL connections; `sort=comments` | 091, 092 | for the other personas and Apps | 1.5k |
| [094](../ready/094-issue-comments.md) | 5 REST operations, 7 mutations, `IssueComment`, edit history | 091, 092 | for minimize's permitted case | 2k |
| [095](../ready/095-labels-and-milestones.md) | 14 REST operations, 6 mutations, milestone deletion and bumps | 091, 092 | for Apps | 1.5–2k |
| [096](../ready/096-assignees-and-reactions.md) | 9 REST operations, 5 mutations, reaction and assignee fields | 091, 092 | for Apps | 1.5k |
| [097](../ready/097-sub-issues-dependencies-pins.md) | 9 REST operations, 7 mutations, the summaries, pinned issues | 091, 092 | for `list-dependencies-blocking` in `2026-03-10` | 1.5–2k |
| [098](../ready/098-issue-label-search.md) | 2 REST searches, `Query.search` for issues, the search delay | 093, 095 | no | 1k |
| [099](../ready/099-issue-events-rest.md) | The issue events table and 4 REST operations | 090, 092, 094, 095, 096, 097 | for events other actors cause | 2k |
| [100](../ready/100-issue-timeline-graphql.md) | `timelineItems` and its 38 item types | 099 | for field-by-field reads | 2k |
| [101](../ready/101-remaining-issue-fields.md) | The remaining `Issue` fields: `viewerCan*`, subscriptions, participants | 093, 094, 095, 096, 097 | for field-by-field reads | 1–1.5k |
| [102](../done/102-milestone-two-capture-ready.md) | Card 050's remaining captures scripted and dry-run, a runbook | 099, 101 | no | under 1k |
| [103](../ready/103-milestone-two-check.md) | Check MET; remove `causeM2`; update milestones.md | all, plus 046 and 050 | yes | small |

**Running two at a time.** The pairs below touch separate files (each card's Shared files line says which), apart from the union-merged lists and `WriteEffects`, where each adds its own lines, and gqlgen's generated code, which either side regenerates (`mise run -f gen`):

1. 089 with 090: `prdomain` and `prproj` against `orgdomain` and `orgproj`.
2. 091 with 092: REST against GraphQL, on 089's events and reads.
3. 093 with 094: lists against comments.
4. 095 with 096: labels and milestones against assignees and reactions.
5. 097 with 098: issue links against search.
6. 099 with 101: REST events against the remaining GraphQL fields.
7. 100 with 102: the GraphQL timeline against the capture scripts.
8. 103 alone.

Any of 093 to 097 can pair with any other once 091 and 092 are in, so the order within waves 3 to 5 is free.

**Backlog folded in:**

- deleted: `issues-domain` (into 089), `issue-sort-comments` (into 093), `milestone-deletion-bumps` (into 095). References outside `done/` now point at the cards: card 050, `docs/fidelity.md`, and the comments and reasons in `internal/fidelity` that named the backlog cards.
- pointed at a card, the rest kept: the REST issues toggle in `more-consistency-toggles` (093), `reactionGroups` in `graphql-pull-request-extras` (096), and search lag in `search-extras` (098).

**Found along the way:**

- **The milestone's row said 68 REST operations.** The scope is 65 in, 3 out: card 050 moved the user issue type writes out, and `milestones.md` still counted them. It now says 65.
- **Recorded coverage is better than card 050's note says.** The note says 61 of 65 operations are recorded in both versions; fidelity counts 65 and 64 (earlier scenarios fill the gaps). Only `issues/list-dependencies-blocking` in `2026-03-10` is missing (card 097), so MET waits on one capture besides the confirmations.
- **Scope entries that look wrong:**
  - `Issue.relatesTo` is `in` for GraphQL while REST's `relates_to` operations are `later` (a preview).
  - `Issue.trackedIssues`, `trackedInIssues` and `trackedIssuesCount` are `in`, but they belong to task lists, which GitHub retired.
  - `Issue.viewerCanSetFields` is `in` while issue fields are `later`.
  - Card 101 serves these as documented constants. Moving them to `later` in `internal/scope/graphql.rules` would be cleaner; that's for the human to decide.
- **Some timeline item types have no cause yet.** `ReferencedEvent` (a commit message, milestone 3's push) and `ConnectedEvent` and `DisconnectedEvent` (linking a pull request, milestone 4) need causes from other milestones. Card 100 implements their fields, but none will appear until those causes exist. `SubscribedEvent` and `UnsubscribedEvent` need an issue subscription cause, which card 101 adds through `updateSubscription`.
- **`causeM2` is one blanket per scenario.** Cards can't narrow it by step in parallel without conflicts. Instead, each card declares what it leaves under its own causes, in its own file listed before the blanket, and card 103 removes the blanket (card 089 writes this down).
- **The write pattern is written down, with gaps.** It is mostly in [event log](../../docs/event-log.md#the-pieces-every-write-uses), [server: Apps](../../docs/server.md#apps), [projection](../../docs/projection.md) and [API agreement](../../docs/api-agreement.md#writes). The event log's table lacks `botWrites`, `mutationWrites`, the Apps permission tables and the `AccessKey` rule for new SQL reads. Card 089 adds them.
- **`issues/update` doesn't fit card 073's one-event rule.** One `PATCH` can change state, labels, assignees and milestone, each a cause of its own. Card 091 decides between a batch and an event per cause.
