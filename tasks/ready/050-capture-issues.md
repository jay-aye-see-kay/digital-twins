# 050: Capture the issues milestone

Depends on: 047, 048 (the writer App viewer: 046)

Needs test org: yes, all of it.

## Goal

Captures cover every in-scope operation of milestone 2 (issues, as card 047 scopes it), reads and writes, over REST and GraphQL, as each viewer kind, so plain issues can be implemented with no access to the org.

## Context

The twin serves an issue only as a pull request's issue facet; a plain issue is a 404 (card [089](../done/089-issues-domain-shape.md)). Captures so far hold one plain issue (`new-repos`), the `issues` read scenario (REST issues for pull requests), and a few label, milestone, assignee, lock and reaction writes on pull requests. Issues and pull requests share a number counter per repository, and pull requests are issues over REST, so the captures should show both side by side where they meet.

## Viewers (2026-12-08)

No new accounts can be made for now ([new-personas](../backlog/new-personas.md), on hold indefinitely), so `delta` and `outsider` won't exist for this card. Record the read-only member, non-member and outside collaborator with the [persona substitutions](../../docs/test-org.md#persona-substitutions), marking recordings from flagged `charlie` as such, and spend invitation-type changes sparingly (50 per org per 24 hours). What only a clean persona can show goes in [capture-new-personas](../backlog/capture-new-personas.md), not here; the card is done without it.

## In scope

- Capture scripts for the scope card 047 writes down: the issue lifecycle (open, edit, close with each state reason, reopen, lock and unlock, transfer if in scope, delete if in scope), comments, labels, milestones, assignees, reactions, events and the timeline, sub-issues and issue types if in scope, list filters, sorts and paging, and `updated_at` bumps for each cause (as [pr-bumps](../../scripts/capture/pr-bumps.sh) did for pull requests).
- As each viewer kind, including the writer App as an issue author and the non-member commenting on a public repo.
- Run, clean up, add to `Scenarios()`, `mise run gen`, and keep `mise run fidelity` green the way card 049 does.
- A summary in [raw-captures.md](../../docs/raw-captures.md).

## Out of scope

- Implementing anything in the twin.

## Done when

- [ ] Every in-scope operation of milestone 2 has captured exchanges for the viewer kinds card 047 asks for, or a note saying why not.
- [ ] `mise run check` passes with the new recordings in.

## Progress

2026-12-04 (part 1, on the accounts that exist: `admin`, `bravo`, `charlie`, `anon`; alpha not used, it is an owner until the invitation limit clears; no App viewers, no `delta` or `outsider`):

- Two scenarios, each in a throwaway repository: `issues-rest` (627 exchanges, both REST API versions) and `issues-graphql` (157 exchanges, all 38 mutations and the reads), with `Milestone` 2 in `Scenarios()`, lab chapters (a repository's creation, collaborator and deletion) and one declared cause, `declarations_050_milestone2.go`. `mise run fidelity` is green: 0 unexplained.
- 61 of the 65 in-scope REST operations are recorded in both versions. `users/create-issue-type-for-authenticated-user`, `update` and `delete` moved to `out` (a user has no issue types: 403), the scope is now 65 in, 3 out, 15 later.
- What remains and the next batch, with the findings (flagged charlie's content is invisible to others): [raw captures, card 050 progress](../../docs/raw-captures.md#card-050-progress).
