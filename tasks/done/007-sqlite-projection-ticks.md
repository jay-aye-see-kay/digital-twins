# 007: SQLite projection ticks

Depends on: 005, 006

## Goal

The SQLite projection of the organisation domain, updated one event per tick, with derived state computed by systems in the same tick. Later domains add their own tables and systems (pull requests in card 017).

## Context

See "Events and projection" and "Ticks, sequence and clock" in [AGENTS.md](../../AGENTS.md). Use `modernc.org/sqlite` (pure Go). The schema follows the entities and core fields in [domain.md](../../docs/domain.md), shaped for serving both GraphQL and REST, not either one alone.

## In scope

- Schema for the entities in domain.md.
- Applying each event type, then running the tick's systems. Start with the organisation domain's derived state: each viewer's effective permission on each repo, counts, and timestamps. Leave clear places for later systems: the `updatedAt` bump rules (013) and `reviewDecision` (014).
- Full rebuild from the log, and a test that applying events one by one and rebuilding give identical databases.
- Reads see only what's visible at the clock's now.

## Out of scope

- The pull request domain (card 017), the full `updatedAt` bump rules (013) and `reviewDecision` (014).
- HTTP.

## Done when

- [ ] Every event type from card 005 applies, or the Outcome lists what's deferred.
- [ ] Incremental apply and rebuild agree.
- [ ] `mise run check` passes.

## Outcome

Built:

- `internal/projection`: the engine. A `Module` owns tables, the event types it applies and its systems. `Projection` is an `eventlog.Observer`: one event is one tick in one transaction (apply, then every module's systems), and a failure rolls back and, through the log, breaks it (`ErrObserver`, `ErrBroken`; tested). `Rebuild` builds a fresh in-memory database and swaps it in only if every event applies. `Dump` is a canonical text dump, `Cursor` an opaque keyset cursor, `QueryAll` a rows helper.
- `internal/projection/orgproj`: the organisation module. Tables for actors (users, orgs, bots), orgs, memberships, repos, collaborations, effective `repo_permissions`, apps and installations. All 25 `orgdomain` event types apply (a test compares the handler table with `orgdomain.Payloads`). Systems: `org_counts` (repository counts by visibility, filled seats), `permissions` (every user's and bot's effective permission on every repository) and `updated_at` (bump rules in one table, `bumpRules`). Reads that show the schema serves both APIs: `Reader.Repo` and `Reader.Permission` (viewer-aware, hidden and missing are the same `ErrNotFound`) and `Reader.OrgRepos` (REST's four sorts, both directions, keyset pages, per-viewer visibility).
- `orgdomain` change: the effective-permission rule is now `orgdomain.Access.Permission`, used by both the validation index and the projection, with `DefaultSettings` and `BotLevel` shared too. `TestPermissionsAgreeWithOrgdomain` checks every actor against every repository after every event of the story. `orgdomain` now also applies `two_factor_required` and `members_can_fork_private_repositories`, which it previously ignored.

Key tests: `TestIncrementalAndRebuildAgree` (dumps identical after every event, with clock steps 0 and 1 s, and `Rebuild` in place), the permission agreement test, keyset pagination with same-second ties, under change and per viewer, and a failed tick leaving no trace.

Reads see only what is visible at now: this follows from the log's schedule. A future-dated event is not admitted, so the projection never applies it until the clock reaches it, and a dropped scheduled event never reaches it. There is no visibility filter in SQL. A server must call `Log.Visible`, `SetClock` or `AdvanceClock` before reading so a wall clock's due events are applied; `TestReadsSeeOnlyWhatIsVisible` and `TestDroppedScheduledEventLeavesNoTrace` cover it.

Decisions are in [docs/projection.md](../../docs/state.md), linked from AGENTS.md: engine separate from the org module (017 adds a module and a `projection.New(orgproj.New(), prproj.New())` line); brute-force systems; places for 013 (`bumpRules`, and 017's own PR bump table) and 014 (a PR-module system listed before its `updated_at` system); PR reads should join `repo_permissions` rather than copy visibility. Believed rules, labelled in code: an auto-initialised repository is non-empty and pushed at creation, a fork copies its source's emptiness and `pushed_at`, repository feature defaults, `filled_seats` counts active members, the bump rules (organisation profile and settings, repository settings, visibility and archiving, a user's own profile; membership, collaborator and creation events bump nothing).

Deferred: reads for members, collaborators, actors and the org profile (010 and 011 add them in the style of `Reader`); `permissionSources`; incremental permissions ([backlog](../backlog/incremental-permissions.md)); the installation's `updated_at` is set on change only. Nothing in a later card is wrong. 008 must serialise log and projection access (one goroutine or lock) and call `Log.Visible` before reads.

### Review follow-up

- **Visibility can't be skipped.** The database is private to `Projection`; reads go through `Projection.Read`, which runs the function given to `Bind` (the server binds `Log.Release`) and fails with `ErrUnbound` or `ErrStale`. `Reader` only reads that way. `Projection.DB()` is gone. Correction to 008: bind the projection to the log, no separate `Visible` call is needed before reads.
- **Pagination primitives.** `RepoQuery` has `Last` and `Before` (backward paging, both cursors may bound a window); every edge has a cursor (`RepoEdge`); cursors carry their sort and another sort's is rejected; the key is read from SQL by the ordering expression; `SortName` (lowercase name) is separate from `SortFullName`. **Left for 010 and 011:** `totalCount`, filters (`privacy`, `visibility`, `affiliations`, `isFork`, `isArchived`, REST `type`), cross-owner listings (where name and full_name differ), how REST `page`/`per_page` and the `Link` header map onto keyset cursors, and reads for members, collaborators and actors.
- **Oracle.** `TestIncrementalAndRebuildAgree` also recomputes `repo_permissions` from orgdomain's answers and the org counts from the base rows with separate code after every event. The story gained a user-owned visibility change and a private fork, and a dedicated test covers both.
- **Apply handlers** fail the tick (`ErrApply`) when an update, delete or lookup they rely on hits no row.
- **Docs.** Who owns `repos.pushed_at` and `is_empty` (the organisation module, with a planned `RecordPush` for the pull request module) is in docs/projection.md. domain.md has new open questions 38 to 40 (auto-init and fork `pushed_at`, `filled_seats`).
- **Nits.** Typed bump table and column constants, scan and parse errors wrap `ErrDatabase` consistently, the long comment is reflowed.
