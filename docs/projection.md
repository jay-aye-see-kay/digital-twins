# Projection

> How the SQLite projection works: one event per tick, derived state in systems, the organisation schema, how reads see only what is visible, and where later domains plug in.

**Being replaced** by [one state](one-state.md#the-engine): GitHub's twin is still to be ported from what this describes. How the engine is now, its own code says: `internal/engine` (package comment) and `projection.Module`, with the toy twin of `internal/engine/control` as the example.

## Shape

```mermaid
flowchart LR
    log[eventlog.Log] -->|"Observe(event)<br/>after validation"| tick
    subgraph proj [projection.Projection, one transaction]
        tick[tick] --> apply["Module.Apply<br/>the event's direct effect"]
        apply --> sys["every module's Systems, in order<br/>counts, permissions, updated_at"]
    end
    sys --> db[(SQLite, in memory)]
    db --> reads["Reads: Repo, OwnerRepos, Members, ...<br/>GraphQL and REST"]
```

- **`internal/projection`** is the engine and knows nothing about GitHub: a `Module` owns tables, the event types it applies and its systems. `Projection` implements `eventlog.Observer`, so the log applies each event before recording it, and an error from the projection breaks the log (`ErrObserver`, then `ErrBroken`). It is the one fallible observer.
- **`internal/projection/orgproj`** is the organisation domain's module: the schema, one apply function per `orgdomain` event type (a test fails if one is missing), the systems, and the reads.
- **One tick** is one event in one transaction: apply it, then run every module's systems. A failure rolls the transaction back, so the database never holds half a tick. Nothing else writes to the database; the only writers are `Observe` and `Rebuild`.
- **Database**: `modernc.org/sqlite`, in memory, one connection (which is also the single-writer rule), foreign keys on and `STRICT` tables, so a dangling reference fails loudly. Rows must be fully read before the next statement runs. The connection keeps every statement it runs, by its text, and runs it again from there (`conn.go`): a tick runs the same statements over and over, and parsing them was a third of building a twin. A statement whose rows are still open isn't reused; a nested query of the same text gets one of its own.
- **Rebuild** builds a fresh database from `Log.Events()` and swaps it in only if every event applies. The tests check, after every event of a story, that the incremental database and a rebuilt one have identical `Dump`s (every table, rows sorted by all columns).
- **The tables are made once a process.** The first projection of a set of modules makes them, and leaves an image of the empty database (SQLite's serialisation) that every later `New` and `Rebuild` of the same schema text copies (`image.go`). A served twin makes one projection, table by table. Tests that start from an image of a world [use its database again](tools-and-shipping.md#how-the-checks-run).

## Features

A module is put together from its **features**: a `projection.Feature` is a name, the handlers that apply its event types, its tables and the `updatedAt` rule of each of those types. A feature is declared beside its apply code (`statusFeature` in [apply_status.go](../internal/projection/prproj/apply_status.go), say; its tables may be in a `schema_<feature>.go`), and `features()` in the module's `module.go` ([orgproj](../internal/projection/orgproj/module.go), [prproj](../internal/projection/prproj/module.go)) lists them in the order their tables are made: a feature comes after the ones whose tables it references or alters. A feature whose rows a system writes (`mentionFeature`) has only tables.

`projection.Wire` puts them together when the module is made, and refuses, naming it, a type two features handle, a type handled without a bump rule and a rule for a type its feature doesn't handle; `New` panics on that, as it is a mistake in the code. A type no feature handles fails each module's `TestEvery...EventTypeIsHandled`.

- **A new event type in an existing feature** is an entry in the feature's `Handlers` and one in its bump rules, in the feature's own files, and one in the domain's payload list beside the event type ([event log](event-log.md)).
- **A new feature** is a file with its `xFeature()`, and a line in `features()`.
- **Systems stay one ordered list** per module (`Module.Systems`), because their order is a rule across features.

## Reads see only what is visible

The projection holds exactly what the log has admitted. The log keeps future-dated events in its schedule and admits them (sequence, validation, observers) only when the clock reaches them, so nothing the clock hasn't reached is in the database. There is no visibility filter in SQL to forget. A wall clock moves unannounced, so the log must release due events before a read, and the projection makes that impossible to forget: the database is reachable only through `Projection.Read`, which runs the function given to `Projection.Bind` first (the server binds `Log.Release`) and fails with `ErrUnbound` or `ErrStale` rather than serve a read it could not make current. `Reader` reads only through it. `TestReadsNeedTheLog` covers a clock moved behind the log's back. What `Read` returns prepares each statement once and keeps it (`stmts.go`): parsing a statement cost more than running it, and a prepared statement answers as its text would. A scheduled event dropped when due never reaches the projection. `TestReadsSeeOnlyWhatIsVisible` and `TestDroppedScheduledEventLeavesNoTrace` cover it.

A value a tick computes but GitHub shows late ([consistency settings](consistency.md)) is the one exception, and it is still not a filter on events: the tick writes down when the value becomes readable, and `Read` sets the temporary table `read_clock` to the clock's now (the time `Bind`'s function returns), which SQL reads as `projection.ReadNow`. Only reads use it; a system uses the event's time. `Read` writes it only when it moves, and `ReadState` says which state the last read read (the last event applied and the read clock): `prproj.Memo` keys what one GraphQL request has read on it, so a review comment that each of its fields reads again is read once per request and state.

### Pinned reads

An observer of the log runs while an event is being admitted, where `Read` would release the log's due events and re-enter it. It reads inside `Projection.Pinned(at, fn)` instead: until `fn` returns, every `Read`, so every reader over the projection, is made at the given moment and releases nothing. An observer subscribed before the projection reads the old state there, and one after it the new. `at` is the event's time, so what is read is a function of the log. The [webhook outbox](webhooks.md#the-decision) is its one user.

`Projection.Hold(at)`, until `Release`, is the same for a request that has written: its answer is read as the write left the world, though the clock has already brought more on. Buildkite's twin answers its writes so (`twin.Answer`); GitHub's doesn't.

## Read traces

For the agreement tests ([read traces](api-agreement.md#read-traces)) a read can record what it read, so a test can later ask whether it would read the same. `Projection.Trace(t)` sets a `readtrace.Trace` that every statement records itself in until `Trace(nil)`; the twin sets it around one request, holding its lock (`Twin.Traced`), so nothing else runs meanwhile. The hooks are in the connection (`conn.go`, `trace.go`), below `database/sql`:

- A statement the read path runs (`stmts.go` marks the context of each one) has its driver rows wrapped: each row is hashed as `Next` returns it, and on `Close` the statement, its arguments, the hashes and whether the rows were read to the end go into the trace. What is recorded is what the request saw, however it scanned it, and nothing runs twice. A statement prepared once and kept is wrapped too (`observedStmt`).
- Anything else that happens while a trace is set makes it incomplete: a statement outside `Projection.Read` (a `Dump`, say), any write but `Read`'s update of the read clock (a tick), a statement that fails, or events applied by `Read`'s freshening.
- `Projection.Rows` runs one statement as the read path runs it and returns the hash of every row: what a trace is verified against (`Twin.Verify`).

With no trace set, a statement costs one atomic load more. Every read already goes through `Projection.Read` and its statement cache, and the projection's own tests cover each way a trace becomes incomplete (`trace_test.go`). A read that keeps something in memory across statements must keep it no longer than the request: `prproj.Memo` lives in the request's context, so a comment it answers came from rows the same trace holds. A cache across requests is an input the trace can't see, so a traced request is given nothing of [what is kept](#what-is-kept-in-memory).

## What is kept in memory

The rows are the truth, and a module may keep what they said, so as not to read it again: `projection.KeptBy` gives it a value for a key, which belongs to one database (`kept.go`).

- **It goes with its database.** A rebuild's database has what its own ticks kept, one made from an image starts with nothing, and a tick that is rolled back drops everything.
- **A traced request gets none**, and leaves none: it reads every row its answer comes from, as [its trace](#read-traces) must hold them.
- **Only what no later tick changes is kept**, and each use reads what is new. A value that a tick can change would need every writer to know of it.

One thing is kept, a repository's git store (`prproj`'s `store.go`): its commits and objects, which are named by their content and go only with their repository. A load reads the commits since the last event it has and the objects since the last position, and every branch and ref anew, and hands out a clone, which shares what was there and may be changed (`gitmodel`'s `layered.go`). `TestKeptStoresAreAsLoaded` compares each with a store loaded from the rows alone, after each event of random worlds.

A read's store has the repository's test merges too, each made when it is asked for (`gitmodel.Store.FindMore`): a push to a base makes one for every open pull request, and none goes away.

## Callers

The `tokens` table (orgproj) holds each bearer token and the user or bot it acts as, from `token_issued` events. `Reader.ViewerForToken` resolves one (a miss is `ErrNotFound`), through `Projection.Read` like every read, so a token dated in the future isn't a credential yet. The server's `auth` package builds the viewer on it ([server](server.md#callers)).

## Search

Search has no index: `Reader.SearchableRepos` reads every repository the viewer can see (the same visibility rule as every listing) with its star count as the index has it (`star_index`) and its fork count, and `SearchableAccounts` every user and organisation with its follower and public repository counts. `internal/github/search` parses the query and filters, sorts and pages them in Go, which the twin's small worlds afford ([REST organisation: search](rest-organisation.md#search)). The issue search reads the same way: `prproj.Reader.SearchableIssues` returns each issue and pull request the viewer can read with its label names, assignee and mention logins, comment texts and type name, leaving out the rows whose `search_visible_at` the clock hasn't reached ([consistency: search](consistency.md#search)), and `SearchableLabels` a visible repository's labels ([issues: search](domain-issues.md#search)).

## Pull requests

The pull request module (`prproj`, [pull request events](pull-request-events.md)) runs beside the organisation module: tables for pull requests, comments, reviews, threads, reactions, labels, milestones and the commits they are made of; one apply function per event type; and the systems `initial_commits`, `pull_git`, `threads`, `counts` and `updated_at`. Reads go through `prproj.Reader` (`read*.go`), shared by GraphQL and REST: it resolves the viewer, checks the repository through `orgproj.Reader` once per read (a hidden pull request, and anything on it, is `ErrNotFound`, as a missing one), and computes what is derived at read time (`authorAssociation`, a review comment's place in the current diff, which commit email maps to an account). Keyed lists page with `projection.Paginate`, which takes an optional second sort key (`Spec.Key2`, for reviews' `[submittedAt, createdAt, id]`); files, commits, labels, assignees and parents page by position with `projection.PaginatePositions`, as GitHub does ([GraphQL pull requests](graphql-pull-requests.md#connections)).

## Packages

The package module (`pkgproj`) holds the [packages, versions and tags](packages.md#as-built). Its applies read containers' manifests and configs from the blob store, so it is made with one (`pkgproj.New`): a rebuild needs the log's blobs, which a digest fixes, to be there. Its system `package_roles` works out each user's [role on each package](packages.md#who-may-do-what) from the grants and `repo_permissions.granted`, so `pkgproj` is listed after `orgproj`. It runs for every event of the two domains, brute force.

## Consistency

The consistency module (`consistproj`) holds the [consistency settings](consistency.md) in force in one row of `consistency`, from `consistency_set` events. It has no systems; prproj's `updated_at` and `mergeable` systems, orgproj's `star_index` and the applies that create a repository read it with `consistproj.Load` in the tick of the event they delay, and the [webhook outbox](webhooks.md) just after it.

## Faults

The fault module (`faultproj`) holds the [fault rules](faults.md) in force in `fault_rules`, one row per `fault_scripted` event, which a `faults_cleared` deletes; the rule is kept as its JSON. It has no systems. How often each rule has fired depends on requests, not events, so the twin counts it in memory, not here; the webhook outbox counts a rule on deliveries.

## Webhook deliveries

The hook module (`hookproj`) keeps nothing: [webhook deliveries](webhooks.md), with each attempt and what is asked for again, are held by the outbox, which watches the log beside the projection. The module is there because every event type must have one.

## Organisation schema

Both APIs read these rows; REST's `snake_case` and GraphQL's `camelCase` fields come from the same columns. The conventions (IDs, timestamps, lookup keys, NULLs) are in the comment in [schema.go](../internal/projection/orgproj/schema.go), and the tables are with their [features](#features).

| Table | Holds | Notes |
| --- | --- | --- |
| `actors` | Users, organisations, bots | One ID space. `login_key` is the lowercase lookup. A bot takes its App's ID |
| `two_factor` | A user's two-factor method | `off`, `sms` or `secure`; no row is `off` |
| `flagged` | The accounts GitHub flagged as spam (`user_flagged`) | Search hides them and refuses their repository searches |
| `profiles` | A user's profile beyond `actors` | `company`, `blog`, `twitter_username`, `hireable`, `pronouns`, each null until set; no row is all null |
| `emails` | A user's email addresses | Keyed by the lowercase address; `seq` keeps the order told, `is_primary` and `verified`, `visibility` only on the primary. The noreply address is derived, not stored |
| `follows` | Who follows which user or organisation | `seq` keeps the order followed; indexed by target. Counts are derived |
| `ssh_keys` | SSH authentication and signing keys | ID is the adding event's; `use`, `title`, `key` (type and blob, no comment), `read_only`, `created_at`. The fingerprint is derived |
| `social_accounts` | A user's social accounts | `seq` keeps the order added, `url_key` the lowercase lookup; the provider is derived from the URL. `ord` (the event's `seq` times four plus the URL's place) orders and pages accounts one event added together |
| `user_statuses` | A user's status, one at most | ID is the first setting event's, kept while it changes; `org_id` the organisation it is limited to. A clearing event, or one whose expiry is already past, deletes it; an expiry is otherwise hidden by the read clock (`projection.ReadNow`) |
| `issue_types` | An organisation's issue types | GitHub's three defaults are inserted with the organisation (IDs children of `org_created`'s sequence, dated 2 s after it); a created type's ID is the first child of its event's. `name_key` (lower case) is unique per organisation. A delete removes the row; an issue's type is to be cleared by `prproj` from the same event |
| `orgs` | Organisation settings, plan, counts | Counts and `filled_seats` are derived |
| `memberships` | Members and pending invitees | `role`, `state`, `public`. Sort by user ID. A pending one's invitation is its `org_invitations` row; one whose invitation has expired is no membership to any read (`liveMembership`) |
| `org_invitations`, `org_invitation_teams` | An organisation's invitations, to a user or an email address, and the teams each adds its invitee to (`schema_invitation.go`) | The ID is the event's sequence, `created_at` its time, the inviter its actor. Accepting or cancelling deletes the row; expiry is computed at the read clock from the lifetime in force (`invitationLive`), so a failed invitation stays until cancelled or made again |
| `cancelled_org_invitations` | The IDs of cancelled organisation invitations | So a second cancel is the captured 204, not a 404 |
| `invitation_changes`, `invitation_settings` | When each invitation or role change stops counting against the rate limit (24 hours on), and the harness's rate limit and lifetime | Counted at read time against the read clock (`InvitationBudget`) |
| `repo_invitations_sent` | When each invitation sent to a repository stops counting against its limit | As `invitation_changes` (`RepoInvitationsSent`) |
| `repos` | Repositories | Indexed for the listing sorts, each ending in the ID tie-break |
| `collaborations` | Direct grants | An outside collaborator is one whose user has no active membership |
| `repo_invitations` | Pending repository invitations | Accepting moves the row into `collaborations`; `expired` is computed at the read clock |
| `teams`, `team_members`, `team_repos`, `team_review_excluded` | Teams, their default permission, their members and grants, and their review assignment settings (columns on `teams`, off with the input's defaults until set, and the members excluded) | Deleting a team cascades to its descendants and their rows; a member leaving the organisation leaves its teams |
| `repo_permissions` | Effective permission of each user and bot on each repository, at least read, and each live installation token's own (under minus its `installation_tokens.id`) | Derived. The viewer join for every read (`ViewerJoin`, bound with `AccessKey`). A public repository gives everyone a row, so a row means "can read", not "is related": use `RepoFilter.Related` and `Installed` for that. A token's rows are only its installation's organisation's repositories that the installation covers and the token was narrowed to, at the role its permissions as they hold now give. `granted` leaves out what a public repository gives anyone: what a linked package inherits |
| `viewer_ids`, `viewer_installations` (views) | Who a read binds (`AccessKey`): a login, or `token <t>` for a read with an installation token; and the installations, organisations and permissions each acts through | A bot's login reaches every installation of its App; a token only its own, with its permissions capped at the installation's (`orgdomain.Capped`) |
| `apps`, `installations`, `installation_repos`, `installation_permissions` | Apps and their installations | `installations.suspended_at` and `suspended_by` are null while it isn't [suspended](server.md#apps) |
| `app_details`, `app_permissions` | An App's client ID, homepage, JWT public key and the permissions it asks for (`schema_app.go`) | No `public_key`: the App can't authenticate |
| `app_webhooks`, `app_webhook_events` | An App's webhook, with an ID of its own, and the events it subscribes to (`app_webhook.go`) | No row: no webhook. The automatic events aren't stored: `orgdomain.AppEvents` adds them at read time, to `App.Events` and `Installation.Events` ([webhooks](webhooks.md#configuration)) |
| `own_webhooks`, `own_webhook_events` | A repository's or an organisation's own webhooks and the events each subscribes to, in the order given (`own_webhook.go`) | An edit moves the webhook's `updated_at`, and nothing else's ([webhooks](webhooks.md#a-repositorys-own-webhooks)) |
| `installation_tokens`, `installation_token_permissions`, `installation_token_repos` | A bot's token's installation, expiry and narrowing | A token not narrowed has the installation's permissions as they are now. A token whose installation is gone finds none and is no credential |
| `revoked_tokens` | `token_revoked` | A revoked token is never a credential again |
| `blocks` | The blocks in force, by an organisation or a user | `seq` orders the lists. Applying `user_blocked` also deletes the grants, invitations, stars, watches and follow the block takes, and `prproj`'s `collaborator_unassigned` system the assignments ([domain](domain.md#blocks)) |
| `stars`, `subscriptions` | A user's star on a repository, and their watch or ignore (`apply_star.go`) | The ID is the event's sequence (a subscription's moves with each change); counts are counted at read time, never stored (`read_star.go`: `StarCounts`, `Stargazers`, `StarredRepos`, `HasStarred`, `ViewerSubscription`, `Watchers`, `WatchedRepos`). Both cascade with the repository |
| `star_index` | The search index's star count of each repository: a row each time the live count changes, with `indexed_at`, the change's time plus `search_delay` (the `star_index` system) | Only search's `stars:` and `sort=stars` read it (`IndexedStars`); every other read counts `stars` |

- **IDs.** The database ID is the sequence of the creating event. Node IDs are never stored: `Repo.NodeID` and `Actor.NodeID` derive them from the kind and ID (`internal/ids`). A node ID lookup parses to a kind and ID and queries by ID.
- **Viewer-dependent reads.** A repository is visible to a viewer if it is public or the viewer has a `repo_permissions` row. A read made as the caller with an installation token binds the token's key instead of its bot's login (`orgproj.AccessKey`, from the credential `auth.WithCredential` puts in the context), so every list and lookup holds only what the token reaches: its installation's organisation, narrowed as it was. An anonymous or unknown viewer has no rows and sees only public repositories. Hidden and missing give the same `ErrNotFound`, which REST turns into 404 and GraphQL into `NOT_FOUND`.
- **Keyset pagination**, one engine for every listing: `projection.Paginate` takes a `Spec` (the SELECT, a sort key expression or none, the ID expression, a direction, a window) and returns a `Paged[T]`: the items, a cursor for each, `Total` (the whole listing, whatever the window) and `PageInfo`. A listing orders by (sort key, ID) inside the window its cursors bound. `PageArgs` is GraphQL's shape: a `Size` (zero is valid), `Backward` for `last`/`before`, and `After`/`Before`, both of which may bound a window; backward pages come back in the listing's order. The caps and "exactly one of first and last" belong to the API layer.
  - **Cursors are GitHub's** (observed 2026-11-29): `projection.Cursor` encodes as `cursor:v2:` and a MessagePack `[key, id]`, or `[id]` for the default order, in URL-safe base64 (`internal/msgpack`). It doesn't name its ordering, as GitHub's doesn't, so a listing refuses a cursor of the wrong shape (a keyed one for the ID order, or the reverse, or a non-timestamp key for a time order) with `ErrCursor`, and reads one of the right shape from another ordering as a position, as GitHub does. The key comes from SQL by the same expression that orders the listing, so a cursor can't drift from the order.
  - **`PageInfo` follows GitHub** (observed on three connections): forward, `HasNext` is whether the window holds more than the page, and `HasPrevious` is whether `After` was given without `Before`; backward, mirrored.
  - **Reads**: `Repo`, `RepoByID`, `OwnerRepos` (an account's own, with `RepoFilter`), `UserRepos` (a user's related repositories with `UserRepoRelation`; see [GraphQL organisation domain](graphql-organisation.md#a-users-repositories)), `User`, `Owner`, `AccountByID`, `Org` and `OrgByID` (with the viewer's membership and, for owners, the settings), `Members`, `PendingMembers`, `Collaborators` and `UserOrgs`. Sorts are `id` (the default, cursor `[id]`), `created`, `updated`, `pushed`, `name` and `full_name`; the last two differ across owners, which `UserRepos` crosses.
  - **Offset mode for REST**: `PageArgs.Offset` skips rows of the window before a forward page, so `page`/`per_page` is `Size: per_page, Offset: (page-1)*per_page` over the same ordering, with `Paged.Total` for the `Link` header's `last`; it can't be combined with cursors or `Backward` (`ErrPageArgs`). It is an offset, so it shows REST's own duplicates and gaps under change.
  - **REST's reads** (`read_rest.go`; [REST organisation domain](rest-organisation.md)): `Membership`, `OwnMembership`, `UserMemberships`, `CheckMember`, `IsPublicMember`, `PublicMembers`, `MembersWithRole`, `Invitations`, `OutsideCollaborators`, `CollaboratorPermission`, `ViewerRepos` (REST's `affiliation`), `InstallationRepos`, `VisibleRepos`, `ViewerKind`, `PublicRepoCount`, `ForkCount`, and `Blocked` and `IsBlocked`, plus `RepoFilter.Related` and `Installed`, `CollaboratorQuery.MinPermission`, and `Org.Member` (what a member sees of an organisation) with the plan and counts. Who may see what is decided here; REST turns an `ErrForbidden` or `ErrNotFound` into its own statuses (a 404 below push on a private repository, a 403 on a public one), which differ from GraphQL's `FORBIDDEN` for the same read. The `Link` header and the query parameters are REST's, in `internal/github/rest`.
- **Not stored, so not served**: anything domain.md doesn't list as core. NULL means "not set"; each API decides how to render it. Plan columns are NULL until `org_plan_set`.

## The permission rule is shared

`orgdomain.Access.Permission` is the one implementation of the effective-permission rule. `orgdomain`'s validation index and the projection's `permissions` system both build an `Access` and ask it, so there are not two copies of the rule. They build the inputs separately (one from maps, one from tables), so `TestPermissionsAgreeWithOrgdomain` checks every actor against every repository after every event of the story, including the anonymous and unknown viewer, an App's bot and a removed member's surviving grant. `orgdomain.DefaultSettings` and `orgdomain.BotLevel` are shared the same way, and a test checks a new org's row against the defaults.

## Systems

Systems run after the event is applied, in module order and then the order a module lists them, all in the same tick. Each reads what the ones before it wrote. The organisation module's:

1. `org_counts`: public and private repository counts and filled seats (believed: active members only), brute force over all orgs.
2. `permissions`: computes every row of `repo_permissions` from the tables, for every event, so no event type can forget to update it, and writes the rows that changed. O(users x repositories) per tick, fine at test scale ([backlog](../tasks/backlog/incremental-permissions.md)). Team grants come from one recursive query over `teams`, `team_members` and `team_repos` (`system_team.go`): each member of a team or of any of its descendants gets the team's grant, inside the active-member condition of `orgdomain.Access.Permission`.
3. `updated_at`: sets `updated_at` to the event's time on the rows the event type's bump rule names ([below](#updatedat-bump-rules)).
4. `star_index`: gives `star_index` a row for every repository whose star count no longer matches the index's last one, readable `search_delay` seconds later, so a star that goes any way (an unstar, a block, lost access) reaches search the same way ([consistency: search](consistency.md#search)).

### Systems that look narrowly

A system may work everything out again after every event, and most do. One that a large repository or a long log made slow does less, in two ways that say two things:

1. **The table says whether it runs.** The system lists every event type with whether it runs after it (`projection.System.Runs`), and `projection.New` refuses a type that isn't there (`ErrUndecided`), so whoever adds one decides.
   - **GitHub's twin**, in the pull request module: `checks_gate`, `repo_size`, and together `effective_rules`, `branch_layers` and `reviews`, by the columns `gate`, `size` and `rules` of the [event type table](event-log.md#adding-an-event-type).
   - **Buildkite's twin**: `build states`, by the table in [`buildproj/types.go`](../internal/buildkite/buildproj/types.go).
   - The gate, the size and the build states also need a case for each type they run after, which says what it is about. Without it the first such event fails the tick.
2. **Once it runs, the system says what it needn't look at.** An event it doesn't know has it look at everything, which costs time and no answer. [`scope.go`](../internal/projection/prproj/scope.go) has these of the pull request module:
   - **the checks gate**: a report reaches the pull requests whose head is its commit, a review or a new base its own, and a push those it is the head of. Those it is the base of can only have fallen behind, unless their commits must be signed;
   - **a pull request's commits and files**: nothing where the head and the merge base stay;
   - **the counts of comments and reviews**: those of the event's issue;
   - **the latest push**: the refs that were written, which triggers on their tables note (`touched_refs`), and **a repository's size** the blobs it has (`repo_blobs`).

`TestNarrowSystemsMissNothing` holds both. A second projection beside the first runs every system after every event and skips nothing (`Module.everywhere`), and the two are compared after every event of the stories, which have every type, of the merge queues' tests and of random worlds. So it finds a wrong `no` in the table too, but only where a story shows it, so the test asks for the stories: after some event of each type that says yes, its systems must have changed something, and no event of a type that says no may have touched what they read, unless `quiet` says why that changes nothing. Then it turns each yes to a no, and the comparison must fail. A new type's story goes in `scope_stories_test.go`, and what a system newly reads or writes in `watch_test.go`. A system that skips something new goes by `everywhere` too, and its tables into that test's list.

### updatedAt bump rules

Each module has one table from event type to what the event bumps, made of its [features](#features)' rules (`BumpRules` in its `bump.go`, which also has the system and what rules are written with: [orgproj](../internal/projection/orgproj/bump.go), [prproj](../internal/projection/prproj/bump.go)), and its `updated_at` system does nothing but apply it. Every event type the module owns has an entry, including the ones that bump nothing, so a rule is never left out by accident. An entry is a `projection.BumpRule` (what it bumps in words, its status: known, captured, observed or believed, the doc row it comes from, and whether GitHub delays it) plus the rows it names, worked out after the event is applied (a renamed label by its new name, a merge's base branch from the table). The apply functions set `updated_at` only when they create a row, so no other code bumps it, with one exception: an approval a push makes stale takes the push's time (captured), set by the pull request module's `reviews` system, which is what decides which approvals those are.

- **Organisation** (all believed, [domain.md](domain.md)): a user's profile bumps the user; an organisation's profile and settings bump it; a repository's settings, visibility and archiving bump it; a change to an installation bumps the installation. Membership, collaborator, plan, token and creation events bump nothing (whether they bump the organisation is open, question 8).
- **Pull requests** ([the doc's table](domain-pull-requests.md#updatedat), mostly captured): the pull request, the open pull requests a push (or a merge, as a push to its base) is the head of, and the children with an `updatedAt` of their own: labels, milestones, issue and review comments, reviews (`reviews.updated_at`, which a dismissal moves).

The tests: `TestEveryEventTypeHasABumpRule` in each module; `TestUpdatedAtFollowsTheDoc` and `TestChildUpdatedAtFollowsTheDoc` in prproj, which recompute every pull request's and child's `updated_at` after every event of the story with code written from the doc; and `TestBumpRulesThroughTheAPIs` in [the agreement tests](api-agreement.md), which appends one event of every type to the base world through `/_twin/events` and checks over REST and GraphQL that what should move reads the event's time and nothing else watched moves.

### Where later systems go

- **Delayed bumps** read the `Delayed` flag of the pull request module's entries, and the `updated_at_delay` setting ([consistency](consistency.md)).
- **A new domain** (the pull request module, `internal/projection/prproj`, is the model: [pull request events](pull-request-events.md#projection)) is a package with a `projection.Module`: its [features](#features) (tables after the ones they reference, with foreign keys to the organisation tables for repositories and actors, and an apply function and a bump rule per event type) and its systems. Wire it with `projection.New(orgproj.New(), prproj.New())`, as `internal/twin` does. Event types must be unique across modules (`ErrDuplicateType`). Its systems see every event, so an organisation event that changes who can read a repository can invalidate pull request reads: PR reads should join `repo_permissions` for visibility rather than copy it.

## Who owns `repos.pushed_at` and `is_empty`

The organisation module owns them: they are columns of `repos`, which it creates. Today it sets them from `repo_created` (`auto_init` stands in for the first push; `set_up_at` is [`repo_setup_delay`](consistency.md#repository-set-up) after `created_at`, push or none, as captured, and reads take the later of it and `pushed_at` or `updated_at` once the clock reaches it) and `repo_forked` (copied from the source). The pull request module calls `orgproj.RecordPush(ctx, tx, repo, at)`, which sets `is_empty = 0` and `pushed_at = at` beside the schema, from the apply of `commits_pushed` and of a merge (believed: a merge counts as a push). A push doesn't bump `repos.updated_at` (`commits_pushed`'s entry names only pull requests; open). `orgproj.RecordBranchDeleted` moves `pushed_at` for `head_ref_deleted`, as captured, without touching `is_empty`. `pushed_at` can't go back, because the clock only moves forward.

## Deleting a repository

`repo_deleted` deletes the `repos` row and nothing else: every table that references `repos` (and every table that references those) declares `ON DELETE CASCADE` (or `SET NULL` for an optional reference such as a pull request's milestone), so the database removes the rest. A new table that references a repository, a pull request or a label must do the same, or the delete fails on the foreign key.

## The tests in shards

The pull request module's tests are its longest, so they stand in four packages, which `go test` runs as processes side by side:

| Package, under [`internal/projection/prproj`](../internal/projection/prproj) | What is in it |
| --- | --- |
| `prproj` itself | Every test of a feature, and those that need what the module doesn't export (`export_test.go`: `TestNarrowSystemsMissNothing`, `TestKeptStoresAreAsLoaded`). **A new test goes here** |
| `shards/still`, `shards/stepping` | `TestIncrementalAndRebuildAgree`, which rebuilds after every event of the story: all events of the same second in one, a second apart in the other |
| `shards/worlds` | What replays the largest worlds: the lab, the base world and every story told on it |
| `prtest` | What they share, in files that aren't tests: the twin of a log and a projection (`Twin`), the story with every event type (`Story`; a new type is told there), and `CheckDomainAgreement`, which holds the domain and the projection together |

- **Each runs one test at a time on one P**, whatever `-cpu` says (`prtest.Main`, the `TestMain` of each). A tick is SQLite's work, and modernc's SQLite takes one lock of the whole process for every allocation, so a second test beside the first spends more CPU time and ends the package no sooner. To make a package shorter, move tests to another package.
- **`TestEveryTestIsInAShard`** (`prtest`) fails on a test written where `go test` runs none, on a package without `prtest.Main`, and on a step of the rebuild that no package or more than one has.
- **What runs again**: a change to the module or to `prtest`, all four; to a test, its own package; to the lab or the base world, not the two that rebuild the story.

## Decisions

- **Cursors are GitHub's format, and carry no sort**. GitHub's are a MessagePack `[key, id]` not bound to their ordering, and a consumer that decodes or stores them should see the same, so the twin checks the ordering by shape. The cost is that a cursor from another keyed ordering is read as a position instead of refused, which is GitHub's behaviour too (observed).
- **One pagination engine** rather than one per listing: five listings with the same window, cursor and page-info rules would each have needed their own copy.
- **The engine is separate from the organisation module**, so the pull request domain added a module and the engine stayed unchanged. The alternative, one package with every table, was simpler for one domain but would have made every later domain edit shared code.
- **Settings are JSON columns**: `orgs.settings` holds `orgdomain.Settings` and `repos.settings` `orgdomain.RepoSettings`, each written whole at creation with GitHub's defaults and changed by `org_setting_changed` and `repo_settings_changed` (`changeJSON`, which sets only the fields an event names). A read decodes them and applies `RepoSettings.Effective` (the organisation's fork and sign-off settings). A column per setting would have been forty columns that nothing queries by. `repos.network_id` is the fork network (a new repository's event sequence, a fork's source's), for `network_count`. A new repository's default branch is the organisation's `default_repository_branch` when the event names none.
- **`repos.size` is written by the pull request module** (its `repo_size` system), for the same reason as `open_issues`: the content it is derived from is in the pull request module's git tables. It is recomputed for the repository's fork network after an event that can add commits. `projection.Spec.Sum` gives a listing's sum over the whole listing beside its total (`Paged.Sum`, for `totalDiskUsage`).
- **`repos.open_issues` is a column of the organisation's table written by the pull request module** (its `counts` system): GitHub's `open_issues` counts open pull requests, REST serves it, and a cross-module read in the REST layer would have been more wiring than one derived column. It is zero without the module.
- **Brute-force systems over incremental ones**, but where a real repository's size showed one ([systems that look narrowly](#systems-that-look-narrowly)). AGENTS.md allows it at test scale, and it makes "the projection is a pure function of the events" easy to test. Incremental maintenance is a [backlog idea](../tasks/backlog/incremental-permissions.md).
- **Believed rules in the projection** are labelled `believed:` like the log's: an auto-initialised repository is non-empty and pushed at creation, the repository feature defaults, `filled_seats`, and the bump rules.
- **A pull request's head repository is a nullable reference**: `pulls.head_repo_id` is its own repository or a fork, `ON DELETE SET NULL`, so deleting a fork keeps its pull requests (as captured) with their head SHA, and `head_owner_id` keeps the head's owner for REST's `head.label` and `head.user` and GraphQL's `headRepositoryOwner`. A fork copies its source's emptiness, `pushed_at` (captured) and branches, and a fork's head commits are copied into the base's `git_commits` when the pull request opens, reopens and on each push to that branch.
- **Projection errors are fatal** (the log's rule). A bad apply is a bug in the twin, not a rejected cause, so the log is rebuilt rather than carried on.
