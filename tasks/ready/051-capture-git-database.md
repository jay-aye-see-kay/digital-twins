# 051: Capture the git database milestone

Depends on: 047, 048 (the writer App viewer: 046)

Needs test org: yes, all of it.

## Goal

Captures cover every in-scope operation of milestone 3 (the git database, as card 047 scopes it): blobs, trees, commits, refs and tags over REST, the matching GraphQL objects, and what git over HTTPS shows after a push, so it can be implemented with no access to the org.

## Context

This milestone has the most captured writes already, made as set-up for pull request scenarios: 61 blob, 16 ref, 6 commit and 4 tree creations, 12 ref deletions, ref updates, and 22 contents API writes. They don't cover the reads, the error cases or the viewers. The twin writes real bare repositories and serves clones with `git http-backend` ([git](../../docs/git.md)); pushes are taken through a `pre-receive` hook since card 114, with GitHub's answers believed until `git-push` records them ([pushes](../../docs/git.md#pushes)).

## Viewers (2026-12-08)

No new accounts can be made for now ([new-personas](../backlog/new-personas.md), on hold indefinitely), so `delta` and `outsider` won't exist for this card. Record the read-only member, non-member and outside collaborator with the [persona substitutions](../../docs/test-org.md#persona-substitutions), marking recordings from flagged `charlie` as such, and spend invitation-type changes sparingly (50 per org per 24 hours). What only a clean persona can show goes in [capture-new-personas](../backlog/capture-new-personas.md), not here; the card is done without it.

## In scope

- Capture scripts for the scope card 047 writes down: each git database operation's reads and writes, the error cases (unknown SHA, bad tree, non-fast-forward ref update, protected branch, viewer without write), annotated and lightweight tags, GraphQL `Commit`, `Tree`, `Blob`, `Tag` and `Ref` reads, and API-made commits' signature and `verification` fields.
- A git push over HTTPS as a persona, then what the API shows (refs, `pushed_at`, commits), so the push hook's effects have evidence. Record the push itself only if the capture library can do it without storing credentials.
- Run, clean up, add to `Scenarios()`, `mise run gen`, and keep `mise run fidelity` green the way card 049 does.
- A summary in [raw-captures.md](../../docs/raw-captures.md).

## Out of scope

- SSH. Whether the twin serves SSH at all is card 047's call; capturing it is a later card.
- Implementing anything in the twin.

## Done when

- [ ] Every in-scope operation of milestone 3 has captured exchanges for the viewer kinds card 047 asks for, or a note saying why not.
- [ ] `mise run check` passes with the new recordings in.

## Progress

2026-12-04 (part 1, [raw-captures.md](../../docs/raw-captures.md#card-051-progress)): `git-rest` captured and replayed (milestone 3: 33 of 35 REST operations recorded in 2022-11-28, 32 in 2026-03-10; 0 unexplained). `scripts/capture/git-graphql.sh` and `git-push.sh` are written but have not run: GitHub's secondary rate limit on content creation blocked them. Next: run them one at a time, an hour after the last write run, add their scenarios and lab chapters, then merge-upstream, templates, forks in 2026-03-10 and the happy-path delete-file.

2026-12-03 17:46Z (part 2 attempt): the first write of `git-push.sh` was still refused by the secondary content-creation limit (active since 15:51Z); stopped, nothing captured. `git-push.sh` and `git-graphql.sh` still have not run.
