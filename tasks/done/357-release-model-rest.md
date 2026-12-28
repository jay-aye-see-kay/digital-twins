# 357: Releases: the model, and the releases over REST

Depends on: none

## Goal

A repository has releases: made as a draft or published, edited, published and deleted over REST, with the tag a published release makes as a real ref.

## Context

The first card of the releases domain, numbered by the main session for Jack (2026-12-27). Nothing can be captured today, so every rule is from GitHub's pinned descriptions and pages, labelled believed with its source, and what no page says is refused by name. The Actions side (a workflow that releases on a pushed tag) is another agent's and waits on this.

## In scope

- The events, the domain's rules and the projection: drafts, prereleases, the latest release, `target_commitish`, the tag made on publishing.
- `repos/list-releases`, `get-release`, `get-latest-release`, `get-release-by-tag`, `create-release`, `update-release`, `delete-release`, in both versions, for people, Apps and jobs' tokens.
- `docs/domain-releases.md`, milestone 10 in the scope rules.

## Out of scope

Assets and their upload, archives, webhooks, the events feed, `on: release`, GraphQL, immutable releases: the cards after this one.

## Done when

- [x] A published release has its tag, which a clone and the git API have; a draft has none, and is seen only with push access.
- [x] The latest release follows `make_latest` and the documented rule; what isn't documented is refused by name.
- [x] Who may read and write is tested for people, scopes, an App and a job's token.
- [x] The domain doc says each rule, how sure it is and its source, with the open questions and a capture task.
- [x] `mise run verify` passes.

## Outcome

**Built.** A repository's releases, over REST in both versions: `repos/list-releases`, `get-release`, `get-latest-release`, `get-release-by-tag`, `create-release`, `update-release` and `delete-release`. The rules, how sure each is and what is refused: [releases](../../docs/domain-releases.md). In code: `events_release.go` in `prdomain` (`release_created`, `release_edited`, `release_published`, `release_deleted`), `apply_release.go` in `prproj`, `service_release.go` in REST, `story/release.go`. A contract: "Release from a workflow's job".

**Nothing is captured**, and nothing could be: every rule is believed, from the pinned descriptions, GitHub's pages read on 2026-12-27 and gh's source, each named in the doc. The capture is [a backlog card](../backlog/capture-releases.md) for RL1 to RL15.

**Decisions**

- **Publishing makes the tag in the release's own event**, as a merge makes its commit: `release_created` and `release_published` are among the events that move refs (`prdomain.MovesRefs`), so the tag is announced as a `push` and a `create` and starts the workflows of a pushed tag with no code of its own, and a tag ruleset is asked through `ref_created`'s check.
- **Publishing a draft is its own cause**, `release_published`. A `PATCH` that edits and publishes is the two events, all or none.
- **`created_at` is the commit's date**, as `repos/get-latest-release` says, and not when the release was made.
- **The latest release is kept, not worked out at each read**: a write names it, and it stays until it can't be; then the documented rule picks. `prdomain.LatestRelease` is the one implementation, for the domain and the projection.
- **`upload_url` is on the twin's API origin**, at GitHub's path, and not on a host of its own.
- **`public_repo` does for a public repository's releases**, though the header is believed to name `repo` alone (`writesScopedByHand`).
- **Milestone 10, Releases**, in the scope rules and `tasks/milestones.md`, as the main session said for Jack.

**Refused by name** (501), each with its reason in [the doc](../../docs/domain-releases.md#refused): generated notes, a discussion, unpublishing, deleting a release's tag, another `tag_name` for a published release, two releases of one tag with a draft among them, `make_latest` `"legacy"`, `"true"` for a prerelease and `"false"` where it would be the latest anyway, a `tag_name` or `target_commitish` whose 422 isn't known, a tag ruleset's refusal, a reader's write on a public repository, and an App's or a job's token at a commit that changes a workflow file.

**Assertions changed.** `TestWriteEffects` (`fidelity`) used `repos/create-release` as its example of a write the twin doesn't implement, and now uses `gists/create`. `git/delete-ref` has one more refusal. The hidden-things test has a release and a draft in each repository; GraphQL shows none yet, so `zqrelease` is among the words it has nothing of. The prproj story ends with releases, so no ID in it moved.

**The agreement suite**: four reads are listed as unmatched until GraphQL's `Release` is served, one writes test is new (it compares the tag a release makes through both APIs) and four bump cases. Nothing it selects or samples of what was there changed. No mutants were run.

**For later cards**: assets and their upload (the `assets` list is empty, truthfully, until then), the `release` webhook and the feed's `ReleaseEvent` (`release_edited` and `release_deleted` are `silent` in the event type table until then), `on: release` (the Actions agent's), GraphQL, immutable releases.

**Least sure of**: `created_at` of a draft, the order of the list (RL2), and that a published release keeps its commit when its tag moves.

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed. Network: `docs.github.com` and gh's source on `raw.githubusercontent.com` alone.
