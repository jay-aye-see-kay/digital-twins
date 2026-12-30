# 396: One thin path of GitHub's, whole

Depends on: 395

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A push starts a workflow, a runner's check passes, auto-merge merges and a webhook goes out, all on SQL. It proves the design on the hardest twin, and shows the areas how it is done.

## Context

npm's twin has no follow-ups, git, or permission from many sources, so this is the unproven part.

## In scope

- Who may do what, as every area will ask it: a person, a bot, an installation's token and a job's, on a repository or an organisation, from the rows (`repo_permissions` has most).
- The checks and follow-ups of: a push, a workflow run and its jobs by a runner rule, a check run, enabling auto-merge, and a merge as far as this path needs.
- Git's objects in a check: from `prproj`'s kept stores, not a second copy.
- The pattern, in `docs/projection.md` or its successor: where a feature's content, check, change, follow-up and reads live. One package for a domain, if that comes out simplest.
- Measured against main: a load of the example world, 3,000 issues and 3,000 comments over REST (main: 4.7 and 2.5 ms each on an 8-core machine).

- The example worlds without the twin's own lines that this path now makes by itself (runs, jobs, merges), in the same order, so that no ID moves.
- What asking every follow-up and deadline costs a write, measured, as the areas will add more. A follow-up gets no event ([394](../done/394-engine-and-npm.md#outcome)): if a push's runs come out clumsy as rows that are owed, say so here, before the areas copy it.

## Out of scope

- The rest of any area.

## Done when

- [ ] The path is a test over HTTP, with refusals along the way.
- [ ] The numbers are in the Outcome. **If it can't be about as fast as main, or the pattern is no simpler than two copies, stop and tell Jack.** Otherwise the areas start.
