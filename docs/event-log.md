# Writes

> What a write is, how to add a type of one, and how an API's handler makes one. The name of this file is from when writes were kept in a log.

How a write is checked, what it changes and what follows from it is in [projection](projection.md), and why in [one state](one-state.md).

## Shape

- **Envelope** (`internal/eventlog`): `Seq`, `At`, `Actor`, and a typed `Payload`. The payload has only the cause ("comment posted"). Derived fields never appear in it.
- **One way in**: `engine.Held.Do` for a handler, `engine.Shell.Do` for who doesn't hold the twin, and for lines of JSON `Shell.Append` and a seed, which end there too. So a seeded write is held to what an API's is. A refused write leaves nothing, and uses no number.
- **The number** starts at 1 and rises by one, for what the twin makes by itself too. [IDs](#identifiers) are made of it.
- **Times** are whole seconds in UTC and never decrease as the number rises. Ties are allowed. A draft with a time of its own moves the clock there first, and one before the clock's now is refused (`ErrTimestamp`).
- **The actor** is required: a user's login, an App's bot (`slug[bot]`), or `twin` (`eventlog.HarnessActor`) for causes that are GitHub's own, like a plan being set. No user can take the login `twin`.

## Decisions

- **References are logins and `owner/name`, not IDs**, as people write them. They are matched case-insensitively and keep the case they were created with, as on GitHub.
- **Decoding is strict.** Unknown fields, a missing or `null` payload, trailing data and a sub-second or non-UTC time all fail with the line's number. A typo can't silently become a default.
- **Settings default to GitHub's.** A new organisation has base permission `read`, members can create repositories, and members can't change visibility (believed). `OrgCreated` carries no settings; `OrgSettingChanged` changes them.
- **One cause, one type** (`membership_publicised` and `membership_concealed`, `repo_archived` and `repo_unarchived`), except where domain.md names one cause (`repo_visibility_changed`).
- **Invented rules are labelled `believed:` in code**, with the source they come from: user-repository collaborators are write-only, the last owner can't leave or step down, `DefaultSettings`, the bot's coarse permission, forks inheriting visibility, `MembersCanChangeRepoVisibility`, and a removed member keeping their direct grants (open in [domain.md](domain.md)). A recording replaces each.
- **The harness's settings are writes** by `twin`: fault rules ([faults](faults.md)), GitHub's invitation limits ([rate limits](rate-limits.md#invitations)) and its delays ([consistency](consistency.md)). How often a fault rule has fired is no write, but a row that requests use up.
- **Tokens are writes.** `token_issued` (holder: a user, or an App's bot) declares a bearer token ([server](server.md#tokens)). Users issue their own; the harness issues a bot's. It bumps nothing. A bot's token may name its installation, narrow it to repositories and permissions the installation holds, and expire (`expires_at`): `POST /app/installations/{id}/access_tokens` issues one as the App, an hour from the clock. `token_revoked` ends a token: the harness, or the bot revoking its own (`DELETE /installation/token`). `app_registered` carries the App's `client_id`, homepage `url`, `public_key` (PEM) and the `permissions` it asks for, so the twin can verify the App's JWT.
- **Seeding is direct.** Invitations are accepted and collaborators granted in one write each. A repository invitation can also be told as GitHub has it: `collaborator_invited`, then `collaborator_invitation_accepted` or `collaborator_invitation_declined` by the invitee, or `collaborator_invitation_changed` or `collaborator_invitation_removed` by an admin; `collaborator_added` for a non-member stays as the shortcut.

## An event the twin makes

Some of GitHub's events have no caller: [auto-merge](domain-pull-requests.md#auto-merge) merges a pull request because an approval, a check or a changed rule removed the last thing holding it. The merge is a write like any other, so webhooks, git and the rest need to know nothing about it. [Workflow runs](actions.md#what-a-workflow-file-starts) are requested the same way, by whoever caused the push, and [their jobs](actions.md#derived-state) queued and skipped, by `github-actions[bot]`.

It is a [follow-up](projection.md#what-a-write-brings-on): the state is asked after each write what it now calls for.

- **When and in whose transaction**: the cause's. It has the cause's time, in every clock mode, and the numbers after the cause's. `Do` returns what was asked for, not what that brought on.
- **Actor.** Whoever the module says: for auto-merge, who enabled it. Their rights are checked by the write's own check, now, not those of whoever wrote last.
- **A seed doesn't tell it.** The twin makes it as it does the lines, so a line's `seq` can be more than one above the last one's.
- **What it is isn't said**, except where GitHub shows it. A `pr_merged` says `"auto": true`, because it is checked differently ([what holds it](domain-pull-requests.md#auto-merge)); no API can set it.

## A deadline

The merge queue gives up on a group whose checks [never reported](merge-queue.md#time). The twin makes that write too, but at a time when nothing else happened: a [deadline](projection.md#what-a-write-brings-on) is a follow-up with a time of its own. No answer is kept, so a write before the deadline cancels or moves it by changing what the state says next.

- **When.** As the clock gets there: a move of the clock, a write, a request. There is no timer: while the clock runs the [background sender](server.md#concurrency) wakes for the next one.
- **Its time is the deadline's**, not the clock's, and the clock doesn't step for it. One jump over several makes each at its own second, with what it brings on.
- **A write at the deadline's own second** is late, and comes after it, as the clock has reached that second. One that has a time of its own (a line, a story) is in time, and comes before.
- **`next_due`** in `GET /__control/status` is the time of the next, so a harness can move the clock to it.
- **Too many** of them: a deadline is told until when the clock goes, and may first offer a write that says what it won't make of those before that. [Schedules](actions.md#schedules) do.

It is no visibility rule, as `mergeable`'s delay or a stale check run is: what it brings on can bring on more.

## One that is refused

A follow-up, a deadline or what a runner rule has a job do can be refused by its own check. That is a fault of the twin's, and never of whoever wrote last. By default, so in a test, it fails the request that it happens in, and all of that is rolled back. The twins' commands go on without it (`engine.Config.LeaveOut`), and say so: an error in the twin's own output, and `refused_follow_ups` in `GET /__control/status` (a count, 0 in a sound twin). It is offered again after the next write, as the state may take it by then.

## Clock and randomness

`internal/clock.Clock` is the one clock, and the only code allowed to read the machine's time. It reads whole seconds in UTC and never moves backwards. `NewStep(start, step)` is a simulated one, which moves on by its step for each write and to where it is told (`Set`, `AdvanceBy`); `NewManual(start)` is one whose step is 0, so that every write is in one second until it is moved. `Run` has it go on at the speed of real time from wherever it is, and `NewWall()` runs from the start, at the machine's time. `NewWallFrom(src)` takes the source of real time, for tests. Only the engine moves a twin's.

A payload that implements `eventlog.Unstepped` (the fault rules, [faults](faults.md)) doesn't step the clock: it is a harness instruction, not a GitHub write. One that is `eventlog.SelfRecorded` (an attempt at a [webhook delivery](webhooks.md)) is only the twin's to make: `/__control/events` refuses it. `Set` to an earlier time fails with `ErrBackwards`, and a clock that runs holds still while the machine's is corrected backwards. Sub-second times, steps and durations are refused (`ErrPrecision`) rather than truncated, so a typo can't silently move the clock. So is a time outside the years 0 to 9999 in UTC (`ErrRange`), since JSON has no way to write it.

`internal/rng.Source` is the seeded random source (PCG, whose stream Go keeps stable). `Fork(name)` derives an independent stream from the seed and a name, so adding randomness in one part of the twin doesn't shift another. Pass it as a parameter; nothing else may import `math/rand` or `crypto/rand`. What requests draw in turn comes from a stream whose position is a row (`engine.Held.Draw`). What a write has is drawn for its number: a token's string is of the fork named by the number that will issue it (`twin.Draws.Token`), and drawn again while the twin has it. IDs and Buildkite's UUIDs are made of the write alone.

Neither is safe for concurrent use; the server serialises them with the state.

## Adding an event type

1. In the domain's package, a struct with `json` tags in `snake_case` and an `EventType()` method. Events refer to repositories by `owner/name`, to what has a number by its number, and to what has neither by database ID.
2. List it in its file's payloads (`statusPayloads`, say), which the package's `Payloads` puts together.
3. Its check, its change and its `updatedAt` rule, in its feature ([where things are](projection.md#where-things-are)).
4. Its row in the event type table, in its domain's file of [`internal/eventlog/typetable`](../internal/eventlog/typetable/typetable.go): `type | constants | gate | size | rules | webhook`. Constants is `safe` once the type is known to change none of [REST's constants](rest-organisation.md#how-a-body-is-made); webhook is `family` with a rule in each family it causes, or `silent:` and the reason ([adding an event](webhooks.md#adding-an-event)). The table's own test names a type without a row, and the twin doesn't start with a type that is neither in a family nor silent. Gate, size and rules say whether [some of the systems](projection.md#systems-that-look-narrowly) run after it: `gate` or `no gate`, and so on.

## Identifiers

`internal/ids`: the database ID of the entity an event creates is the event's sequence number, so ordering by ID is creation order. Node IDs are derived from a kind and a database ID, never stored: the kind, `_`, then URL-safe unpadded base64 of the MessagePack array `[0, id]`. Checked against the test org on 2026-11-29: `O_kgDOFZhgGw` for organisation 362307611, `U_kgDOFZiGQg` for user 362317378, `R_kgDOV_KiMQ` for repository 1475519025. The `BOT` and `A` prefixes are still believed.

A bot and its App both take the sequence of the `app_registered` event: they are different types, so their node IDs differ.

An event can create several things of one kind (a review and its comments). The event's own entity (the review) takes the sequence and its children (the comments) `ids.Child(seq, i)`, that is `seq * 1000 + i`, so IDs of a kind still rise with the sequence ([pull request events](pull-request-events.md#identifiers)). The pull request domain's node IDs carry the repository's ID (`ids.NodeInRepo` and the shapes beside it).

## JSONL

One write per line, keys in this order, in a seed and in what is posted to `/__control/events`:

```json
{
  "seq": 1,
  "at": "2026-01-01T00:00:00Z",
  "actor": "alice",
  "type": "user_created",
  "payload": { "login": "alice" }
}
```

A seed's line needs its time, and may have its number (`seq`), which it then has to get: that catches a line that was deleted or repeated. One that is posted has no number, and happens now if it has no time. Several that are posted are all done or none is.

A write by an App's bot with an installation token also has `"installation"` (after `"actor"`): the installation it acted through, its `app_installed`'s number (`Event.Installation`). It bounds the bot's reach: a token acts for its own installation's organisation only, though its bot is one actor for every installation of its App (`orgproj.CheckActing`). The API's way in (`twin.Writer.Append`) takes the request's credential and fills it in, so no handler can leave it out; a seeded bot's write without it may act through any installation of its App.

A write that a GitHub Actions job made with [its token](actions.md#job-tokens) has `"job"` in the same place, and no installation: the job's check run (`Event.Job`), filled in the same way. It is by `github-actions[bot]`, and is refused once the job is over. A runner's reports, and what the twin does of a run by itself, have none.

Optional payload fields (a pointer, or `omitempty`) are left out when unset; a pointer means "this field changes". `omitempty` also drops an empty list or map, so a field where empty and absent differ (a token's `repositories`, `permissions` and `scopes`, an App's `permissions`) is `omitzero`, or a seed's line would mean something else. `TestPayloadsKeepEmptyValues` ([roundtrip_test.go](../internal/domains/roundtrip_test.go)) checks every payload, and lists the fields where the two are the same.

## Writes

A write endpoint is a command handler ([decision](writes-now.md)). It runs inside `Twin.Exclusive` like a read, and does these in order:

1. **Authenticate and find the viewer**, as a read does. Credentials are checked before the route's rules, as on GitHub.
2. **Check permission per viewer** against the projection, with GitHub's answers: a repository the caller can't see is a 404, not a 403; one it sees but may not change is a 403 (or the operation's own 404 where GitHub gives one). A token's scopes and an App's permissions limit it too ([server](server.md#token-scopes)).
3. **Validate** the body and state. A failure is a 422 in GitHub's shape (`message`, `errors` with `resource`, `field`, `code`, `documentation_url`), a malformed body a 400, a conflict (a name taken, a stale `sha`) the status GitHub gives. The rule itself is the write's check, so a seed that does the same thing is refused the same way.
4. **Make one write** through the one way in, with the caller as its actor (and an installation token's installation, from the credential) and the clock's now as its time. It records the cause ("comment posted"), never the effect; derived fields (`updated_at`, counts) come from the projection. A write that changes several things is still one event; a handler never writes SQLite.
5. **Answer from the projection** after it, so the body is what a read would return a moment later. Status codes follow GitHub's (201 for a create with a `Location` header, 200, 204 for a delete, 202 where GitHub accepts and works later). A GraphQL mutation answers with its payload from the same projection.
6. **Secondary rate limits** are not simulated from load. A write counts against the primary budget like a read; a secondary limit comes only from a [scripted fault](faults.md), which fires before the handler and so appends nothing.

A rejected write appends nothing and doesn't move the clock. A seeded event and an API-made one are the same event, so a lab story act and a write endpoint are interchangeable.

### The pieces every write uses

Card 072 (repository create and delete, `createRepository`) built them; later write cards copy its handlers.

| Piece | Where | What it does |
| --- | --- | --- |
| `twin.Writer` | `internal/twin/write.go` | The one way in as a handler reaches it: `Append(credential, payload)` is `engine.Held.Do` of a draft with no time, so it happens at the clock's now (a step clock then steps), and marks the request's read trace incomplete. Only inside `Exclusive`. `server.New` hands it to both APIs (`rest.Writer`, `graphql.Writer`) |
| `orgdomain.RefusalOf` | `internal/eventlog/orgdomain/refusal.go` | The one classification of a check's refusal (`ErrBlocked`, then `ErrNotAllowed`, `ErrExists`, `ErrInvalid`, `ErrReference`; anything else is a twin fault) that both APIs' `command` switch on, so they can't read a refusal differently |
| `auth.MayWrite` | `internal/github/auth/write.go` | The one rule for whether a caller may write at all: a user may try any write; an App's JWT only its own operations; an installation token a write its operation lets Apps make (`auth.BotWrite`) with the permissions it needs (`auth.Permissions`). Each API calls it from its one write gate ([server: Apps](server.md#apps)) |
| `s.writeGate` | `internal/github/rest/write.go` | Every REST write's first step: 401 anonymously, the integration 403 for a caller `auth.MayWrite` refuses. `command` refuses to append for an operation that skipped it (`errUngated`), and `TestEveryWritePassesTheWriteGate` sends every served write as the App's bot (refused, appending nothing), checks each row of the operations table says how it treats an App, and sends each again as an App with every permission |
| `blocks.Refused` | `internal/github/blocks/blocks.go` | Whether a write to an issue or a pull request is by someone its repository's owner, or its author, has blocked ([the rule](domain.md#a-blocked-users-writes-to-issues-and-pull-requests)). Each API asks through its `notBlocked`, once the viewer is known to see the repository |
| `service.command` and `refusals` | the same | Appends the operation's one event and maps the domain's refusal (`orgdomain.RefusalOf`'s kinds; `blocked` falls back to `invalid`) to the operation's GitHub answer. A refusal the operation doesn't map is a 500, never a guess |
| `service.commandAll` and `cause` | the same, and `twin.Writer.AppendAll` | One request GitHub makes as one change that the twin keeps as several events (an issue PATCH that edits, labels and closes): each a `cause`, its payload and its refusals, done as one (all or nothing), all at the clock's now, the clock stepping once; a refusal is answered through the refused cause's refusals |
| `x.validationFailed` and `fieldError` | the same | GitHub's 422: the operation's message ("Repository creation failed.") and `errors[]` entries in GitHub's key order (`resource`, `code`, `field`, `message`), with the operation's `documentation_url` |
| `x.badBody` and `jsonBody` | the same | A body the generated decoder refuses: not JSON is 400 "Problems parsing JSON", a required field missing is 422 "Invalid request." naming it, anything else 501 (GitHub's wording not captured). The body is read as JSON whatever its `Content-Type`, as GitHub does |
| `x.requireAccepted` | the same | A classic token's scope, with the operation's own answer, where the handler puts it among its checks: any one of the scopes the write's row in the operations table accepts (`X-Accepted-OAuth-Scopes`, never a 404's), implications included. The check of every write for which the header is the whole rule, so the two can't drift |
| `x.requireScope`, `x.scoped` | the same | The same for scopes the operation names itself: a read, and a write for what the header doesn't capture (`public_repo` only for a public repository, `delete_repo` beside admin, a header that names nothing). `TestScopeChecksAgreeWithTheTable` lists each such write with its reason, and the writes whose check and header disagree; a write that names a scope its row would give, or forgets the check its row names, fails there |
| `orgdomain.CheckNewRepoName`, `NewRepoVisibility` | `internal/eventlog/orgdomain/types.go` | An input rule both APIs apply before the domain sees the value (a name GitHub would rewrite, `internal`): written once, each API answering in its own words. A new rule shared by REST and GraphQL goes beside them |
| 201 headers | `internal/github/rest/conditional.go` (`finish`) | A create's 201, and a PATCH's 200 (captured on a pull request, `pr-bumps` 021), gets `Cache-Control: private`, the viewer `Vary` and an ETag, no `Last-Modified` (captured). `Location` comes from the generated response where GitHub's description declares it; where it doesn't (add-collaborator's invitation), the handler sets `x.location` and `finish` sends it |
| Standing | `orgproj.Reader.Standing` | Where a user stands on a repository (a direct grant, a pending invitation, active membership of the owner): what a write that does different things by it reads first (add-collaborator) |
| Deprecation headers | `internal/github/rest/version.go` (`deprecatedOps`) | `Deprecation`, `Sunset` and the versions `Link` on a superseded version's answer, for the operations GitHub sends them on (captured: `POST /orgs/{org}/repos` under 2022-11-28) |
| `r.writeGate`, `Resolver.command` and `refusals` | `internal/github/graphql/mutation.go` | The same for a mutation: `writeGate` first (`integrationForbidden` for a caller `auth.MayWrite` refuses), then errors at the mutation's path beside a null payload, with GitHub's types (`unprocessable` is `UNPROCESSABLE`, `noPermission` and `integrationForbidden` are `FORBIDDEN`). A mutation's scopes go in `fieldScopes` (`scopes.go`), checked before the operation runs |
| `twintest.WantAppended`, `WantNothingAppended` | `internal/twin/twintest` | "This write appended exactly these events, at the clock's now", and "this refused write appended nothing and didn't move the clock" |
| `entityAgrees` and the writes tests | `internal/github/agreement/writes_<domain>_test.go` | A write made through the API, then the entities' own REST-against-GraphQL comparison of what it changed. Every write in the operations table must be sent by one (`everyWriteSent`), so a write needs no line in the coverage lists ([API agreement](api-agreement.md#writes)) |
| The operations table | [`internal/github/optable/`](../internal/github/optable/optable.go) | One row per operation, in a file per domain; adding an operation adds its row. For REST: its `X-Accepted-OAuth-Scopes` and `X-Accepted-GitHub-Permissions` (the permission sets of which an installation token must hold one, checked before the operation runs: `installationGate`, [server: Apps](server.md#apps)). For a REST write also how it treats an App's installation token (`auth.BotWrite`; `TestEveryWritePassesTheWriteGate`; a test opens one early with `openToApps`, [App writers](app-writers.md#what-the-code-does-now)). For every write, mutations included, the event types it appends, so the replay sends the recorded write and the lab leaves out the act that told it ([fidelity](fidelity.md#writes)) |
| `mutationWrites` | `internal/github/graphql/mutation.go` | The same for each mutation, with the installation permissions it needs; `r.writeGate` reads it |
| `fieldPermissions`, `typePermissions` | `internal/github/graphql/apps.go` | GraphQL's same gate, by field and by the type a field resolves to (so `node(id:)` can't get round it). A new field or type an App needs a permission for adds its case, as REST's row for the operation reading the same |
| The `AccessKey` rule | every new SQL read | A read through `orgproj.ViewerJoin` binds `orgproj.AccessKey(ctx, v)`, never the login, so an installation token reads only what it reaches; a read that doesn't join is keyed only off an entity already read through such a read (`prproj`'s `issueFrom` and `requireIssue`). Nothing enforces it: review checks it |

A REST write operation, in order (`ReposDelete` in `service_repo_write.go` is the shortest whole example):

1. `s.writeGate`: the caller (401 anonymously, 403 for an App's bot).
2. Find what it names as the viewer sees it (`s.repo`, `s.org`): a 404 for what it can't see. Then what GitHub answers before the rule: a permission the projection shows (`r.Permission`), the token's scope (`x.requireAccepted`), a body the twin doesn't model (`x.notImplemented`), a value GitHub would answer differently from the domain.
3. `s.command(x, v, payload, refusals{...})` (it returns the error to answer with, or nil). The rule itself (who may create in an organisation, a name taken, its settings) is the write's check, so it isn't written twice: the refusal comes back and `refusals` says what GitHub answers.
4. Read the result back as a read would (`s.reader.Repo`, `s.fullRepoObj`) and answer: 201 with `Location`, 200, or 204.

**A PATCH causes at most one event.** GitHub's one PATCH can change what the twin keeps as separate causes (`repos/update`: settings, visibility, archiving). The handler compares what was sent with the resource as it is and drops each field at its current value, so a client restating the whole resource still causes one event; nothing left appends nothing and answers the resource as it is; two causes at once are 501 (`repoUpdate.event` in `service_settings_write.go`).

**Request bodies carry no defaults.** The REST generator strips `default` from every schema a request body reaches when it trims `openapi.json` ([REST codegen](rest-codegen.md#the-trimmed-description)), so a property the body didn't send is unset (`OptBool.Set` is false) and a PATCH changes only what it names: `repos/update`'s sixteen defaulted properties (`archived: false`, `has_issues: true`, `private: false`) would otherwise all be "sent". A create applies GitHub's default itself, by name: the event records what the body sent (`sentBool`; unset is the domain's default), and a flag the twin doesn't model is 501 only when sent as other than GitHub's default (`offDefault` with the `def…` constants in `service_repo_write.go`).

GraphQL input defaults are different, and stay: the GraphQL spec makes an omitted input field take its default, so "sent the default" and "not sent" are the same request on GitHub too, and gqlgen filling them is faithful. The schema is served as GitHub publishes it (introspection included), so they aren't stripped. A mutation treats a defaulted field as always sent (`createRepository`'s `hasWikiEnabled: false` is a request for no wiki). The update mutations of the milestones' scope (`updateRepository`, `updateTeam…`, the organisation's settings) have nullable fields with no defaults, where `nil` is "not sent".

**One file per domain.** A domain's REST writes go in `service_<domain>.go` (or `service_<domain>_write.go` beside its reads), its mutations in `internal/github/graphql/mutation_<domain>.go` (`mutation.go` is the plumbing: `writeGate`, `command`, `refusals`), and its agreement test in `internal/github/agreement/writes_<domain>_test.go`, so cards in flight at once touch different files.

Messages and statuses GitHub gives for refusals are believed until a capture records them, and say so where they are defined.

### Commands

Most writes need no more than the above: the rule is the write's check, so what REST's and GraphQL's handlers have in common is one event. Where a write decides more than that before it appends, the decision is a **command**, one function that every way of making the write calls:

| Command | Called by |
| --- | --- |
| `pullwrite.Merge` ([`merge.go`](../internal/github/pullwrite/merge.go)) | REST's `pulls/merge` and `pulls/merge-async`, GraphQL's `mergePullRequest` |
| `pullwrite.Update` ([`update.go`](../internal/github/pullwrite/update.go)): a pull request's title, body, base and state | REST's `pulls/update`, and `issues/update` on a pull request; GraphQL's `updatePullRequest`, `closePullRequest` and `reopenPullRequest` |
| `pullwrite.Review` ([`review.go`](../internal/github/pullwrite/review.go)): a review submitted at once, started, or submitted once pending | REST's `pulls/create-review` and `pulls/submit-review`, GraphQL's `addPullRequestReview` and `submitPullRequestReview` |

What goes where:

| In the command | In each API's adapter |
| --- | --- |
| What the write needs of the caller's role and the thing's state, and the order those are checked in | Who may write at all (`writeGate`, scopes, an App's permissions) and finding the thing as the viewer sees it, with that API's 404 or `NOT_FOUND` |
| What an input left out means | Reading the input, and refusing input only that API takes (`authorEmail`, a merge queue) |
| Which events the write causes, appended all or none | The append function it is handed (`s.appender`, `r.appender`), behind that API's gates |
| Which refusal a domain error is, by payload | The status, error type and words of each refusal |
|  | Reading the result back and answering |

The command returns a typed outcome, not an error: a result (`Merged`, `MergedAlready`, `MergeConflicts`, …) and what an API needs to word it. An error is a twin fault, or an answer the append function already made. Each adapter is a `switch` on the result, which lint keeps exhaustive, so a new reason to refuse fails lint until every API answers it. A difference between the APIs is then two cases to compare, with a comment saying which is captured: merging a merged pull request again is the first merge's 200 over REST (captured) and refused by name over GraphQL (no capture). `TestMergeAnswers` climbs every refusal in order, with the three answers side by side, as `TestPullUpdateAnswers` does for an update, whose choices of events are in `TestPullUpdateChoices`, and `TestReviewCreateAnswers`, `TestReviewSubmitAnswers` and their `Choices` for a review.

An update's facets (labels, assignees, the milestone) stay each API's: they are read differently, and appended in a different order. `Update` asks for them once its own checks pass and puts them between the edit and the state.

A new review's comments are read by each API, as only GraphQL has a thread without a path or a null comment. `Review` takes its refusal of one with the comment, and gives it when that comment's turn comes. A reply, and a review comment on its own, aren't this command: they publish a review of one comment, and which pending review a reply joins is GraphQL's alone.

Write one when both APIs would otherwise make the same choice between causes, or the same checks in the same order. For a write of one event whose rules are all the domain's, it would only rename `command` and `refusals`. Updating a plain issue isn't one: REST and GraphQL append its events in different orders, and refuse different things ([the differences](../tasks/backlog/update-issue-differences.md)). The [next candidate](../tasks/backlog/shared-write-commands-next.md) is in the backlog.

## Not yet written

Causes from [domain.md](domain.md) left out (all that is in is in [the catalogue](events-github.md)). A repository with forks can't be deleted either (`ErrInvalid`).

- **Renamed and transferred repositories.**
- **Billing managers**, `internal` visibility, and installations on user accounts.
- **GPG keys**, which wait for signed commits.
