# 017: Pull request events

Depends on: 007, 009, 016

## Goal

Pull requests in the engine: their event types, their projection tables, builder support, and PRs in the base world.

## Context

Cards 005, 007 and 009 built the event log, projection and builder for the organisation domain, with a pattern for adding domains. This card adds the pull request domain from card 016 the same way. See "Architecture rules" in [AGENTS.md](../../AGENTS.md).

## In scope

- Event types for the causes in domain.md's pull request sections (PR opened, commits pushed, comment posted, review submitted, review dismissed, reaction added, and so on), with validation against the log so far. For example, no review on a closed PR, if GitHub forbids it, and no comment from an actor who can't see the repo.
- Projection tables and the simplest systems (counts, `updatedAt` from the event's own entity). Leave the full bump rules (013) and `reviewDecision` (014) to their cards.
- The builder extended to PRs, e.g. `w.Repo("acme/api").PR(42).By("alice").At(t0).Review(...)`.
- PRs in the base world: about 20 across its repos, with reviews, comments, threads and reactions spread realistically, by members, collaborators and the bot.

## Out of scope

- Serving PRs over HTTP (018, 019).

## Done when

- [ ] Every cause in domain.md's PR sections has an event type, or the Outcome lists what's deferred.
- [ ] Incremental apply and rebuild still agree, with PRs in the world.
- [ ] The committed base world seed is regenerated and current.
- [ ] `mise run check` passes.

## Outcome

Built, described in [docs/pull-request-events.md](../../docs/domain-pull-requests.md) (linked from AGENTS.md):

- **`internal/eventlog/prdomain`**: 36 event types, one for every cause in the doc's pull request sections (`commits_pushed`, labels, milestones, `review_rule_set`, the `pr_*` life cycle including merge, `head_ref_deleted`, `mergeability_calculated`, issue comments, `review_submitted` (a reply is a one-comment review), dismissal, thread resolution, review comment edit and delete, reactions). Each validates against the log so far with sentinel errors and requires an actor who exists, can see the repository and has the permission the doc names. An inline comment must be in the diff.
- **`internal/gitmodel`**: commits with real git SHAs (checked against the git binary: objects, line counts, patches, merge bases, rev-list), pushes, force pushes, merge bases, diffs, and the three merge methods. The domain's index and the projection both use it.
- **`internal/projection/prproj`**: 20 tables, the systems `initial_commits`, `pull_git`, `threads`, `counts`, `updated_at`, with the bump table as the hook for 013 and a stated place for 014's `reviewDecision`. `orgproj.RecordPush` now exists.
- **Builder**: `w.Repo("acme/api").PR(42).By("alice").Review(...)`, `OpenPR`, `Branch(...).Push(Commit(...))`, handles that return database IDs, all through the log's validation, with example and rejection tests.
- **Base world**: 20 pull requests across five repositories (docs/base-world.md has the cast: `acme/api#1`..`#12`, `ops#1`..`#3`, `billing#1`..`#3`, `dotfiles#1`, `notes#1`), with every review state, a dismissed review, resolved, unresolved and outdated threads, replies, reactions on three subjects, labels, milestones, merge by all three methods, closed, reopened, draft, a force push, old commit dates, an unmapped author email, a base that isn't `main`, same-second bursts, and actors who are members, a read-only member, an outside collaborator, a stranger, a user owner and the App's bot. Seed regenerated and current.
- **Tests**: incremental equals rebuilt after every event (clock still and stepping, and every tenth event of the base world); the domain's index equals the tables after every event; counts and `updated_at` recomputed by separate code (the second written from the doc); rejection tables of about 100 cases; the cast and variety of the base world. The agreement tests (012) pass unchanged.

**Where the card was out of date, I followed the doc**: `commits_pushed` carries file content; a review on a closed or merged PR is allowed (believed, P5); node IDs have the longer shapes in `internal/ids`; a PR has two database IDs (pull ID is the sequence, issue ID is `ids.Child(seq, 1)`, not stored); a thread reply is a one-comment `commented` review; the bot's login is `slug[bot]` in the tables and GraphQL's rendering of it is 018's.

**Decisions** (docs/pull-request-events.md, event-log.md, projection.md, base-world.md): the domain holds git state (so a review line or an opening can be refused), with real SHAs; one push is one event; IDs of an event's second and later children are `seq*1000+i`; `RepoRef` and `PR(n)` have no default actor; `PR.By` returns a copy; no reaction bumps `updatedAt` (doc, observed). Outside the card's scope but needed: `orgdomain` gained `AccountID`, `Repo`, `Origin`, `IsBot`, and tracks the default branch; `repos.open_issues` (written by the PR module) makes REST's `open_issues` count open pull requests instead of the old constant 0 (otherwise the base world would serve a wrong number; `constants.go` lists the PR events as reviewed); repositories' `pushed_at` now moves, so the pushed-sort expectations in the REST and GraphQL tests changed.

**Believed, labelled in code**: write needed to open a PR; read-level actors may approve; a thread's outdated rule; a merge is a push; locked PRs refuse reviews from non-writers; deleting a thread's first comment with replies is refused; a fork starts from its source's initial commit only; head wins in merges.

**Deferred** (backlog: `pull-request-forks`, `merge-conflict-detection`, `review-comment-extras`, `diff-fidelity`): fork heads, conflict detection (mergeability is seeded), file-level review comments, pending reviews, `diffHunk`/`position`, rename detection, per-PR incremental recompute. `pr_merged` does not enforce `review_rule_set` and stale approvals are not dismissed: that is 014.

**For later cards**: 013's context says reactions "on comments" don't bump; the doc and `bump.go` say no reaction does. 014 reads `review_rules`, `reviews` (state plus `dismissed`) and hooks in before `updated_at`; the domain index treats only explicit dismissals, so 014 must reconcile stale ones. 018 and 019 read `pulls`, `pull_files` (with patches), `pull_commits`, `review_threads` (stored original position, current line, `is_outdated`), `reply_to_id` is the thread root, join `repo_permissions` for visibility, and compute `authorAssociation` on read. 019's note that `TestConstantsNameTheirLimit` would fail is handled. 015 can use `AuthoredAt`, `Step(0)` and `Push`.
