# 352: What the reactions audit found

Depends on: 096

## Goal

Every reaction the twin serves does what GitHub does or says "not implemented": a locked conversation takes none, and an empty group's reactors read as an empty list.

## Context

The owner asked for reactions to be driven over HTTP as a client would, and compared with GitHub's pinned specs and docs. Reactions are in [issues](../../docs/domain-issues.md#assignees-and-reactions) and [pull requests](../../docs/domain-pull-requests.md#reactions), from card 096. No capture can be made: every new rule is believed, with its source.

## In scope

- A reaction made or taken back in a locked conversation, over both APIs: GitHub's docs say reactions are disabled there for all users, and no capture has its answer, so "not implemented", by name. `viewerCanReact` is false there for everyone.
- `ReactionGroup.reactors { nodes }` for a group nobody reacted with: `[]`, as `edges` is.
- The audit's table in the domain doc: what was checked and how sure each rule is.
- A capture task for what stays believed.

## Out of scope

- An App's installation token reacting (card 353). Commit comments (354) and reactions on them (355), a release's reactions (356).

## Done when

- [x] A reader's and a writer's reaction on a locked issue, pull request and their comments is refused by name over REST and GraphQL, and nothing is appended.
- [x] `viewerCanReact` and the writes agree for every viewer.
- [x] `mise run verify` passes.

## Outcome

Done 2026-12-28, offline: no capture was possible, so everything new is documented or believed, with its source in [the domain doc](../../docs/domain-issues.md#what-was-checked-of-reactions).

**The audit.** The built twin on the base world, driven with curl as a client does: every REST reaction operation it serves, on a plain issue, a pull request, their comments and a review comment, in both orders of create and delete, as a writer, a member who reads, an outsider, the owner, an anonymous caller and an App's token; `addReaction` and `removeReaction` on all five reactables; the lists with `content`, `per_page` and `Link`; `reactions`, `reactionGroups`, `reactors`, `viewerHasReacted` and `viewerCanReact`; the rollup on every REST body that GitHub's description gives one; `updated_at` before and after; the events feed and the event type table for a delivery. Compared with the pinned REST description (the fifteen `reactions/*` operations it has, its 276 webhooks) and the GraphQL schema.

**Found wrong, and fixed.**

- **A locked conversation took reactions from anyone**, while `Issue.viewerCanReact` said false to a reader and true to a writer, and a pull request's said "not implemented". GitHub's docs say reactions are disabled there for all users. Now: `viewerCanReact` is false for everyone in a locked conversation (`prdomain.Standing.React`, documented), and a reaction made or taken back there is not implemented, by name, over REST (`lockedReaction`, a 501) and GraphQL (`mayReact`), with nothing appended. The causes still take one, so a seed can tell of it.
- **`ReactionGroup.reactors { nodes }` was `null`** for a group nobody reacted with, where `edges` was `[]`. Both are `[]`.

**Found right** (the table in the doc): the fifteen operations of GitHub's description are the six for issues and issue comments, the three for review comments (all served), and the three each for commit comments and releases (cards 355 and 356). The description has **no team discussion reaction** any more: GitHub removed them with team discussions, so there is nothing to scope out. 201 against 200, the 422, the 401, the 403 for another's reaction, the content filter, the rollup's keys, no bump, the groups' order, both APIs agreeing, and no webhook or feed entry were as the captures and the description say.

**Left as it is, and why.** An App's installation token reacting is "not implemented" (card 353 opens it for pull requests). An admin taking back another's reaction is refused as anyone's (not captured). A blocked user's reaction is refused by name (card 293).

**Tests.** `TestReactionInLockedConversation` in `rest` and in `graphql` (every reactable, three viewers, nothing appended, the empty reactors); `TestIssueViewerCan` and `TestPullViewerCanLocked` follow the rule. The agreement suite selects, samples and skips what it did.

**Backlog.** [capture-reaction-edges](../backlog/capture-reaction-edges.md): the lock, an archived repository, an admin's delete, the filters, the groups' `createdAt`, an App's reaction.
