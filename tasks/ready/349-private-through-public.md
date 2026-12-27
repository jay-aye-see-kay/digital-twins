# 349: Nothing private through what is public

Depends on: 346

## Goal

An App's token reads of a private repository what its permissions give it, by every way there is, and a public repository's page never shows it more.

## Context

A review of cards 345 and 346 found that 346's public reads are decided by the repository in the address alone. An App without `issues`, installed where a private repository is, gets a private issue's title and body from a public issue's `sub_issues` and `dependencies/blocked_by`, and its title from `timeline` and `events`; GraphQL refuses the nodes but counts them (`subIssues.totalCount`, `blockedBy.totalCount`). Somebody who can't see the repository gets empty lists. Older than both: `GET /search/issues` gives such an App a private repository's issues and pull requests whole, and GraphQL's `search` counts them, so that the words of a body can be tried one by one.

Where: `publicly` in `internal/github/rest/apps_auth.go`, `service_sub_issue.go`, `service_issue_events.go`, `internal/projection/prproj/read_issue_links.go` (which filters by reach and not by permission), and `permissionless` for search in `internal/github/optable/issues.txt`.

## Done when

- [ ] Another repository's issue, pull request, commit or check is shown in a public one's answer only if that repository is public or the token holds the permission; hidden as from somebody who can't see it, in lists, counts, parents, timelines and titles, in REST, GraphQL and the webhooks an App gets.
- [ ] Search in both APIs leaves out, and doesn't count, what the token's permissions wouldn't read.
- [ ] A test asks every served read as an App without a permission, in a world where public and private things are linked in every way the twin has, and looks for marked words of the private ones in the whole answer. It fails before the fix.
- [ ] A closed pull request whose head is in its base already isn't reopened: refused by name, as opening it is.
- [ ] The docs and `docs/releases/v0.0.9.md` say what changed. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
