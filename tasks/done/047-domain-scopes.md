# 047: Domain scopes and what 100% means

Depends on: none

## Goal

Each milestone in [milestones.md](../milestones.md) has a written, countable scope: the REST operations (by operationId, both API versions), GraphQL types, fields and mutations, and git transports it covers, what is out because the Free test org can't record it, and how its fidelity is scored. So capture cards 049 to 051 know exactly what to record, and "100%" is a number, not a feeling.

## Context

Jack decided on 2026-12-03 to take one domain at a time to 100%, reads and writes, in this order: organisations and users, issues, the git database, pull requests. Actions, packages and the rest come later and aren't scoped here.

GitHub's REST categories are big (in the 2022-11-28 description: orgs 129 operations, users 55, repos 74, issues 66, git 13, pulls 39, reactions 15, teams 32), and many subcategories can't be recorded on a Free org (attestations, network configurations, rulesets on private repos, enterprise features). The existing domain docs ([domain.md](../../docs/domain.md), [domain-pull-requests.md](../../docs/domain-pull-requests.md)) model a subset of each.

Captures can only be made on Jack's personal machine, so each capture card must cover its whole scope in one pass. This card is offline and can be done anywhere; it should be done before card 049 is run.

## In scope

- One doc, `docs/milestones-scope.md` (or a section per milestone in the domain docs, linked from it): per milestone, the subcategories and operations in scope, each marked in, out (with the reason: plan, enterprise, not a consumer surface) or later.
- The viewers each operation is checked as (anonymous, owner, member with write, read-only member, outside collaborator, non-member, flagged, reader App, writer App), and the error cases worth recording (404, 403, 422 shapes, validation).
- How a milestone is scored: which recordings count, and what "100%" allows (declared divergences that are GitHub's own nondeterminism, "nothing to fix" causes). Whether `mise run fidelity` needs a per-milestone total, and if so a small change to print it.
- Fill in the scope and definition columns of [milestones.md](../milestones.md).

## Out of scope

- Capturing anything (cards 049 to 051).
- Implementing anything.

## Done when

- [ ] Every operation in the in-scope REST subcategories of the four milestones is listed as in, out or later, with a reason for out.
- [ ] Each milestone's "100%" is defined so an agent can tell whether it's met from `mise run fidelity`.

## Outcome

Written: [milestones-scope](../../docs/milestones-scope.md), with the lists generated from rules over the pinned specs, not typed per operation.

- **Rules and lists.** `internal/scope/rest.rules` and `graphql.rules` classify all 1,281 REST operations (the two API versions list the same ones, so one list serves both) and every field of GitHub's GraphQL object types; `go run ./cmd/scope` (part of `mise run gen`, task `gen:scope`) writes `docs/scope/rest.txt` (the capture checklist: status, viewer profile, operationId, method, path, reason) and `docs/scope/graphql.txt`. Tests fail on a stale list, a rule that matches nothing, an unclassified or reasonless operation, an implemented operation that isn't in scope, and a wrong count in the doc.
- **Counts** (REST in/out/later; GraphQL fields in/out/later; mutations in/out/later): milestone 1 139/72/150, 501/47/268, 19/47/0; milestone 2 68/0/15, 563/6/17, 38/0/0; milestone 3 35/0/42, 192/2/9, 6/0/0; milestone 4 34/0/9, 522/7/52, 30/0/2. 717 operations are in no milestone yet.
- **100% defined** as a block reading MET in `mise run fidelity`: every in-scope operation in `operations.txt` and every in-scope field and mutation in `fields.txt`; every in-scope operation recorded in both API versions; and the scenarios of the milestone (their new `Scenario.Milestone`) with no unexplained, not-implemented or fixable divergence. Only the `nothingToFix` causes (GitHub's nondeterminism, the flagged account) may remain, so the percentage stays below 100.0 and MET is the verdict. The small change to `mise run fidelity` (`internal/fidelity/milestones.go`, tested) prints the block.
- **Decisions.** SSH is later, not in milestone 3, with the reason in the doc (same protocol bytes, tokens and App installation tokens are HTTPS only, recording needs a persona's SSH key). Push over HTTPS is in milestone 3. Teams (non-legacy) are in milestone 1, which reverses `domain.md`'s "teams are out of v1". An operation that can't be recorded moves to `out` in the rules, with the reason, by the capture card that finds out. Plan probes (organization roles) are recorded once as the owner.

Later cards that must change:

- **048:** the capture library needs an `API_VERSION` parameter, since each in-scope operation must be recorded in both versions; it also needs a JWT for the `app` profile (`/app`, `/app/installations`, `get-*-installation`), beside the installation tokens it already plans.
- **049 to 051:** their "if in scope" items are settled: repository transfer is out, REST has no issue transfer or delete (GraphQL `transferIssue` and `deleteIssue` are in milestone 2, `transferIssue` needs a second repository), and invitations and membership are REST only. Each must set `Milestone` on its scenarios in `Scenarios()`, and use `docs/scope/rest.txt` as its checklist. Card 051's "SSH is card 047's call" is answered: later.
- **053:** milestone scoring counts every in-scope write; once writes replay, each capture card's "declared under one cause" shortcut would hide fixable work, so those causes must not be in `nothingToFix` (they aren't).
- **056:** carve milestone 1 from `docs/scope/rest.txt` and `graphql.txt`; teams are now in it.

Not done, as a backlog idea: [graphql-query-coverage](117-graphql-query-coverage.md).
