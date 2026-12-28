# 359: Releases: the `release` webhook and the feed's `ReleaseEvent`

Depends on: 357, 358

## Goal

Whoever listens hears of a repository's releases: the `release` webhook event with each of its actions, and a `ReleaseEvent` in the events feed.

## Context

The third card of [the releases domain](../../docs/domain-releases.md). The Actions agent builds `on: release` on these events. Nothing can be captured.

## In scope

- The `release` family: `created`, `published`, `released`, `prereleased`, `edited` with `changes`, `deleted`, for Apps and for a repository's and an organisation's own webhooks.
- `ReleaseEvent` in the feed.
- A test that the tag a release makes is told as `push` and `create`, as the domain doc says.

## Out of scope

`unpublished` (the twin refuses the write), `on: release` in Actions (the Actions agent's), GraphQL.

## Done when

- [x] Each action is sent when the documentation says, with the release as REST has it, and checked against GitHub's schema.
- [x] The feed has a `ReleaseEvent` for each publishing.
- [x] The domain doc says when each is sent and how sure it is.
- [x] `mise run verify` passes.

## Outcome

**Built.** The `release` webhook event, with `created`, `published`, `released`, `prereleased`, `edited` and `deleted`, for Apps with `contents`, a repository's own webhooks and an organisation's; and `ReleaseEvent` in the events feed, for each publishing. When each is sent, and how sure: [webhooks](../../docs/domain-releases.md#webhooks). In code: `family_release.go` (`internal/webhook`), `payload_release.go` (REST), a line in `feed/kinds.go`. A contract: "Hear of a repository's releases".

**The tag a release makes is told as a pushed tag**, with no code of this card's: the contract sees `push`, `create`, then the release's own, since card 357 put the two events among those that move refs.

**Decisions**

- **A prerelease published from a draft is `published` alone**, as the page on workflow triggers says of `prereleased`.
- **The release's deliveries come after `create` and `delete`** in the twin's fixed order of one cause's deliveries.
- **An edit of `prerelease` or `target_commitish` alone is `edited` with nothing in `changes`** (believed). One that gives a first name or body is `withheld` (RL20), as a label's first description is.
- **`unpublished` has no cause**: the write is refused (card 357).

**Assertions changed.** `release_edited` and `release_deleted` are `family` in the event type table, where card 357 had them `silent` until now. `omitted.txt` lists what a release's payload lacks (`immutable`, `discussion_url`, `reactions`, and of its author what REST doesn't send). `releaseObj` and `assetObj` set their keys in the description's order, which a payload keeps; REST's answers didn't change.

**The agreement suite**: nothing changed. No mutants were run.

**For the Actions agent**: `on: release` can start from `release_created`, `release_published`, `release_edited` and `release_deleted`; `webhook.release()` says which actions each makes, and `prproj.Reader.ReleaseState` reads a release without a viewer.

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed.
