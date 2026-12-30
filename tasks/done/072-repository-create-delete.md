# 072: Repository create and delete, the first writes

Depends on: 063

Needs test org: to record `repos/create-for-authenticated-user` and `createRepository`, and every write in `2026-03-10` (the earlier scenarios recorded creates and deletes in `2022-11-28` only). `org-writes.sh` has them, blocked until the invitation-limit window and a run as `admin`.

## Goal

The twin takes its first writes: creating a repository in an organisation or for the viewer, and deleting one, over REST and GraphQL, through the command handler pattern. The replay sends the recorded writes instead of telling them in the lab, and the pattern is in place for every later write card.

## Context

- [Event log: writes](../../docs/writes.md#writes): authenticate; check permission (404 if the viewer can't see the resource, 403 if it can see but may not change it); validate (422 in GitHub's `errors[]` shape); append one event stamped with the clock's now through the one append function; answer from the projection. No write is implemented yet.
- [Fidelity: writes](../../docs/fidelity.md#writes): a card that implements a write adds a line to `WriteEffects` (`internal/fidelity/writes.go`) mapping the operation to the event types its handler appends; `lab.NewPlan` and `Plan.Without` drop the lab acts that told those events, and the replay sends the recorded request. `TestWriteEffects` checks the lines.
- Recorded in `2022-11-28` only: `repos/create-in-org` in `new-repos`, `git-rest`, `issues`, `issues-rest` and `issues-graphql`; `repos/delete` in `new-repos` and `forks`. The issues scenarios' repository creation moves into the replay too, so check milestone 2's scenarios still replay.
- Events exist: `RepoCreated`, `RepoDeleted` (`internal/eventlog/orgdomain`). [Server](../../docs/server.md) serialises every request under one mutex.
- `docs/raw-captures.md` (what the captures show): GitHub's 422 for a duplicate name, its messages for an invalid name, what a member may create per `members_can_create_repositories`.

## In scope

- `repos/create-in-org` (`POST /orgs/{org}/repos`), `repos/create-for-authenticated-user` (`POST /user/repos`), `repos/delete` (`DELETE /repos/{o}/{r}`): permission rules from the organisation's settings and the viewer's role and token scopes (`repo`, `delete_repo`), validation and its error shapes as recorded, `auto_init` (an initial commit written through `gitmodel`, the README as GitHub makes it, believed), `gitignore_template` and `license_template` as "not implemented" unless recorded, the 201 body and `Location` header from the projection.
- GraphQL `createRepository`, with its errors in GitHub's shape (recorded in `org-writes.sh`'s GraphQL block, not yet run: believed from the schema until then). The mutation gate in `fields.txt` lets it through.
- The write path's shared pieces, written once for later cards: a handler helper (authenticate, permission, validate, append, answer), the 422 `errors[]` builder, the GraphQL mutation error shape, how a write takes the clock's now, and a test helper for "this write appended exactly these events". Document them in [event log](../../docs/writes.md#writes) and [server](../../docs/server.md).
- `WriteEffects` lines for the three operations; the lab drops its repository-creation and deletion acts where the replay now sends the write.
- Deleting a repository removes it from every list, read and clone; a second delete is 404, as recorded.
- Agreement: a write made through REST is read back through GraphQL and the other way, in the base world ([api-agreement](../../docs/api-agreement.md)).

## Out of scope

- Repository settings, archive and visibility writes (card 073). Templates, generating from a template, and transfers (out of milestone 1).

## Done when

- [x] The three REST operations and `createRepository` are implemented; their recorded steps replay as writes and match.
- [x] Milestone 2's scenarios that create repositories still replay with no new divergence.
- [x] The write helpers are documented, and `TestWriteEffects` covers the new lines.
- [x] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` and the specs. The test org wasn't reachable, so nothing new was captured, and everything `org-writes.sh` would record is believed (listed below).

- **The command-handler pattern, written once for cards 073 to 081.** A write is: the viewer, its permission against the projection (404 for what it can't see, 403 for what it may not change), the body checked against the projection, one event through the one append function with the domain's refusals mapped to GitHub's answers, then the answer read back from the projection. The table and step order are in [event log: the pieces every write uses](../../docs/writes.md#the-pieces-every-write-uses).
  - `Twin.Writer()` (`internal/twin/write.go`) is the only way a handler appends. It stamps the event with the clock's now, marks the read trace incomplete, and gives the domain's refusal back unchanged. `server.New` passes it to `rest.New` and `graphql.New`.
  - REST, in `internal/github/rest/write.go`:
    - `service.command(x, viewer, payload, refusals{notAllowed, exists, invalid, reference})` maps each `eventlog.Err*` to an answer. A refusal with no mapping is a 500 naming the operation (`errUnmapped`), never a guess.
    - `userWriter` refuses an App's bot, and `exchange.requireScope` checks a classic token's scopes.
    - `fieldError` and `validationFailed` build GitHub's 422 `errors[]`.
    - `jsonBody` and `badBody` handle a body sent as a form, a body that isn't JSON (400) and a missing required field (422).
  - GraphQL, in `internal/github/graphql/mutation.go`: `Resolver.command` does the same mapping to `FORBIDDEN`, `UNPROCESSABLE` and `NOT_FOUND`, and `noPermission` and `integrationForbidden` give GitHub's wording.
  - Tests: `internal/twin/twintest`, where `WantAppended(t, tw, write, Want{Actor, Payload}...)` checks the actor, the payload and that the event was stamped with now, and `WantNothingAppended` checks that a refusal left both the log and the clock alone.
- **Three REST operations, both versions, and `createRepository`** (`service_repo_write.go`, `mutation.go`). Statuses and wording are in [REST organisation: writes](../../docs/rest-organisation.md#writes) and [GraphQL organisation: mutations](../../docs/graphql-organisation.md#mutations).
  - Permission comes from the domain's existing rules (`RepoCreated` and `RepoDeleted`'s checks), so card 066's settings reach the writes without the handlers changing. The handlers duplicate none of those rules: they only map `ErrNotAllowed` to GitHub's 403.
  - `RepoCreated` records `homepage`, `has_issues`, `has_projects`, `has_wiki`, `has_discussions` and `is_template`.
  - ogen fills request defaults from the description, and gqlgen fills input defaults from the schema, so "sent as the default" and "not sent" can't be told apart. The event records only values that differ from REST's defaults (`asked` and `unlessDefault`).
  - Anything off its default that isn't modelled answers "not implemented" rather than being ignored: templates, `team_id`, the merge and branch settings, `internal`, a name GitHub would rewrite, and deleting a repository that has forks.
  - `auto_init` goes through the domain's existing initial commit.
  - Defaults:
    - a private repository of an organisation on GitHub Free has no wiki, which the projection now derives from the plan (captured, `new-repos` 015). The lab's extra settings event for it is gone, and [plan-derived features](../backlog/plan-derived-features.md) says what is left;
    - the base world's `acme/ops` and `acme/billing` now read `has_wiki: false`.
  - Headers: the 201 sends `Location` and an `ETag` with no `Last-Modified`. On `2022-11-28` it also sends GitHub's `Deprecation`, `Sunset` and `rel="deprecation"` `Link` (captured; `deprecatedOps` and `setDeprecation` in `version.go`).
- **Replay.** `WriteEffects` maps the three operations and `Mutation.createRepository` to `repo_created` and `repo_deleted`, so the replay sends the recorded creates and deletes.
  - The lab's creates in `new-repos`, `issues`, `git` and their scenarios are now single `RepoCreated` acts, at the 201's `Date`.
  - The issues scenarios' deletes run from an EXIT trap and were never recorded, which a comment in `issues.go` notes.
  - New declaration: `new-repos` step 78's empty `X-Accepted-OAuth-Scopes` (`causeAcceptedEmpty`, nothing to fix: GitHub sometimes sends it empty).
- **Agreement.** `TestWritesReadBackAcrossAPIs` creates a repository through REST and reads it through GraphQL, creates one through GraphQL and reads it through REST, then deletes through REST and checks that both APIs hide the repository from every viewer. `restUnmatched` lists the three writes. Selection, sampling and skips are unchanged (one standalone test and coverage-list entries), so no mutants were run.
- **Docs.** [Event log](../../docs/writes.md#writes), [server](../../docs/server.md), [fidelity](../../docs/fidelity.md#writes), [REST organisation](../../docs/rest-organisation.md#writes), [GraphQL organisation](../../docs/graphql-organisation.md#mutations) and the plan-derived-features backlog card.
- **Believed, not captured.** `org-writes.sh` confirms each item once it runs as `admin` against the test org:
  - every refusal and its wording: a member when members can't create, a non-member, a name taken, an empty name or one GitHub would rewrite, below admin on delete, an admin without `delete_repo`, and an App's bot;
  - `POST /user/repos` as a whole;
  - `createRepository`: its errors (`UNPROCESSABLE` for a taken name, `FORBIDDEN` for a member, `NOT_FOUND` for a bad `ownerId`) and its payload;
  - the bad-body answers ("Problems parsing JSON", `Invalid request.`) and reading a form-typed body as JSON;
  - the scope rule beyond `X-Accepted-OAuth-Scopes` (`public_repo` suffices for a public repository; a scope failure answers 404 on create and 403 on delete);
  - `Deprecation` and `Sunset` on `POST /user/repos`, and every write in `2026-03-10`.
- **Fidelity.**
  - Scenarios, before and after: `new-repos` 76.1% to 80.1%, `forks` 77.1% to 77.2%, `issues-graphql` 56.8% to 60.8%, `issues-rest` 15.6% to 15.9%, `git-rest` 39.8% to 40.8%, total 75.0% (from 74.8%), 0 unexplained.
  - Milestone 1: REST 38 of 139 implemented (from 35), GraphQL 147 of 501 fields (from 145), 1 of 19 mutations (from 0). Its values are unchanged, because its scenario (`org-users`) records no create or delete: 141,943 of 156,838 matched, 1,383 fixable, 0 unexplained. Not MET.
  - Milestone 2's writes are at 39.5% (from 37.8%), with no new divergence. Milestone 3's writes are at 65.8% (from 63.2%).
  - Recomputed after rebasing onto card 067 (the numbers above are from before it): milestone 1 is REST 43 of 139 implemented, GraphQL 167 of 501 fields, 1 of 19 mutations; values 144,543 of 156,704 matched, 396 fixable, 593 nothing to fix, 0 unexplained. Not MET. The scenario figures above are unchanged, total 75.5%.
- **Checks.** Every `mise run verify` step passes: gen, `golangci-lint fmt`, `go mod tidy`, golangci-lint (0 issues) and oxfmt. The lint and later steps were run by hand with `--allow-parallel-runners`, because a sibling worktree's golangci-lint held the lock. `go test ./...` passes apart from `TestGhCLI` and `TestGhDifferential`: the machine's `gh` is 2.106.0 rather than the pinned 2.105.0. `mise run fidelity` exits 0.
- **Review fixes.**
  - A member who isn't an owner and creates an organisation's repository is its admin, through a direct grant listed among its direct collaborators. Both the domain and the projection derive it from `RepoCreated`'s actor (`CreatorGrant`). Believed. Before, the creator had only the base permission: a 403 on delete, and a 500 after the append when the base was `none`.
  - GraphQL `createRepository` needs `repo` for a repository that isn't public, as REST does (`argScopes`, believed).
  - An empty name is `UNPROCESSABLE` in GraphQL, as REST's 422 (`orgdomain.CheckNewRepoName`, shared).
  - `has_wiki` stores what was asked. The Free-plan private rule is derived at read time (`wikiShown`), so a visibility or plan change shows it.

For later cards:

- Card 066's setting changes are enforced through the domain's checks, so these handlers need no change. When the two merge, `applyRepoCreated` (it still calls `p.Branch()`) and the `RepoCreated` struct are where they overlap.
- Cards 073 to 081 should copy `ReposDelete` for a write to an existing resource and `createRepo` for a create. Each new refusal should get a sentinel mapping, not a check in the handler, and each new write a line in `WriteEffects`, `accepted_scopes.txt`, and a `twintest.WantAppended` test.
- GraphQL mutations need their scopes in `fieldScopes` and their fields in `fields.txt` (the payload type's fields too).
