# 013: updatedAt bump rules

Depends on: 018, 019

## Goal

Implement GitHub's rules for when a pull request's (and its children's) `updatedAt` changes, as a projection system.

## Context

Incremental syncs window on the PR's `updatedAt`, so these rules matter most. What's believed (see domain.md): every change to a PR or its children bumps the PR's `updatedAt`, except reactions on comments. These are beliefs until recorded against real GitHub.

## In scope

- A bump-rules system in the tick, driven by a table of event type → what it bumps, so each rule is visible in one place.
- Each rule marked known or believed, with its source, matching domain.md.
- Tests for each rule, observed through both APIs.

## Out of scope

- Recording the rules against real GitHub (backlog: fidelity).

## Done when

- [x] Every event type has an explicit bump rule.
- [x] `mise run check` passes.

## Outcome

Built, described in [docs/projection.md](../../docs/state.md#updatedat-bump-rules); the rules are [docs/domain-pull-requests.md "updatedAt"](../../docs/domain-pull-requests.md#updatedat), which the 2026-11-29 captures had already rewritten.

- **One table per module.** `bumpRules` in `orgproj/bump.go` and `prproj/bump.go` has an entry for every event type the module owns, including the ones that bump nothing. Each entry is a `projection.BumpRule` (what it bumps in words, status known, captured, observed or believed, the doc row it comes from, and `Delayed`) plus the rows it names. Each module's `updated_at` system only applies the table. `prproj.BumpRules()` and `orgproj.BumpRules()` expose the table to tests.
- **Brought into line with the captures.** Thread resolve and unresolve, and review comment edits, no longer bump the pull request (they did before). Reviews, dismissals and review comment deletes are marked `Delayed` but still bump at once.
- **Children's bumps moved into the table.** Comment edits, label and milestone changes, and installation changes no longer set `updated_at` in their apply functions, so nothing outside the tables bumps it. A review now has its own `reviews.updated_at`: it starts at submission and a dismissal moves it (captured), and GraphQL `PullRequestReview.updatedAt` serves it.
- **Believed, new:** a merge counts as a push to its base, so it bumps the open pull requests whose head is that base branch.
- **Tests.**
  - `TestEveryEventTypeHasABumpRule` in both modules.
  - `TestChildUpdatedAtFollowsTheDoc`: a second oracle, written from the doc, for labels, milestones, comments and reviews. The existing pull request oracle was updated to the captured rules.
  - `TestBumpRulesThroughTheAPIs` in the agreement tests: one event of every type through `/_twin/events` on the base world. It checks over REST and GraphQL that what should move reads the event's time and that nothing else watched moves. It fails if a table has a type no case covers.
  - Mutating one rule fails both the API test and the oracle.

**Not observable through the APIs:** an installation's `updated_at` (no implemented operation serves it), and a label's and a review's on REST (GitHub's objects have none). These are checked in the projection only.

**Not modelled:** a review body edit moves the review's and the pull request's `updatedAt` (captured), but there is no event for it. Deleting a repository label (captured as a delayed bump) has no event either.

**For later cards:** 014: stale approvals dismissed by a push take the push's time as their `updatedAt` (captured). That belongs to the stale-approval system, since `commits_pushed`'s bump names only pull requests. The delayed-bumps backlog idea should read the `Delayed` flag.
