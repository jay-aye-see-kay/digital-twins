# 274: Repository and account extras the pinned specs settle

## Goal

Serve what the pinned specs and docs settle without a capture from the backlog notes `repository-rename.md`, `merge-upstream.md`, `account-time-zones.md`, `stars-when-access-goes.md`, `web-flow-account.md` and `user-contributions.md`.

## Context

Each note lists writes, inputs or effects refused by name today. Some need evidence the twin doesn't have: those stay refused. Cards 270, 272 and 273 did the same for other notes.

## In scope

- For each item in those six notes: serve it over both APIs where both have it, with its webhook and events-feed effects where the catalogue has them, if the pinned description or schema and GitHub's docs settle its behaviour (believed, with its source); otherwise leave it refused and say why in the note.
- The agreement suite's coverage for what is newly served, as earlier cards did.
- Cut each note to what is left, or delete it when nothing is.

## Done when

- [x] Each item is served or still refused by name with its reason in the note; a workflow test as a consumer and a [contract](../../docs/contracts.md) row for what is served.
- [x] The home docs say what is built, how sure we are, and the open questions.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Four of the six notes have something served; a rename and the contribution arguments stay refused, and each note says what isn't known.

**Served**

- **`POST /repos/{o}/{r}/merge-upstream`** (believed, from the pinned description), REST only, as GraphQL has no such mutation: a fast-forward, a 409 for a conflict, a 422 for no fork or no such branch upstream. The new event `fork_synced` is a push to the fork, for webhooks, the feed, check suites and pull requests. `allow_fork_syncing` and `update_allows_fetch_and_merge` have their effect now. How it works: [syncing a fork](../../docs/domain-git.md#syncing-a-fork).
- **The `web-flow` account** as the committer of GitHub's own commits, over REST (captured) and GraphQL's `GitActor.user` (believed), and by login and node ID in GraphQL with the fields known.
- **Local times in the reader's zone**, not Melbourne's for everyone: `created_at` of an organisation's invitation and a signing key, an installation's times, a rule's in a webhook (believed). UTC for an account with none.
- **Stars and watchers go when a repository goes private** (believed, from GitHub's docs from memory, to be read again), with `star` `deleted` withheld for each (W118).
- Tests: `TestConsumerSyncsFork`, `TestConsumerSeesWhoCommitted`, `TestConsumerReadsInvitationInItsZone` and `TestConsumerLosesStarsGoingPrivate` (the contracts), `TestForkSyncReadsBackAcrossAPIs`, `TestGoingPrivateTakesStars`.

**Refused, and why**

- A sync with nothing to do, one that needs a merge commit, of a branch the fork hasn't got, from an upstream the caller can't read, or that a rule refuses: neither GitHub's words nor its status are documented.
- The rest of `web-flow`: REST's `/users/web-flow` and under it, `/user/19864447`, and GraphQL's other fields. No capture has the profile.
- A repository rename: the redirect's status by operation, the old name taken by another repository and git's old URLs aren't settled, and serving half would mislead.
- `contributionTypes` and `since`: the schema gives no window, default or ranking.
- A star or subscription when a member loses access: kept, as no document says.

**Agreement suite: what it selects, samples and skips is unchanged.** No entity, variant, shard or skip moved. `TestForkSyncReadsBackAcrossAPIs` and a "fork synced" bump case are new in the suite's own package, and `TestSocialWritesReadBackAcrossAPIs` has one more step, a repository made private. The existing `committer` columns now compare `web-flow` where both sides were null.

**Baseline and declarations**: neither changed, and no recording did. With the account modelled, the `causeWebFlowAccount` declaration matches only two values, `git-rest` 630 `body[2].committer` and 636 `body[0].committer`, where GitHub names `helli33`: the case of `causeOutsideAccount`, which it had been hiding. Its reason is wrong for them, so a person should move them ([web-flow account](../backlog/web-flow-account.md)).

**Left**: `merge-upstream`, `account-time-zones` (with the `Time-Zone` header), `stars-when-access-goes` and `web-flow-account` are cut to what a capture has to settle; `repository-rename` and `user-contributions` say why they stay.
