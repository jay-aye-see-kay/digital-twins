# Event log

> How the twin's event log works: the envelope, the one append function, the domain pattern later domains follow, JSONL, IDs, and the decisions behind them.

**Being replaced** by [one state](one-state.md#the-engine): GitHub's twin is still to be ported from what this describes. How the engine is now, its own code says: `internal/engine` (package comment) and `projection.Module`, with the toy twin of `internal/engine/control` as the example.

## Shape

```mermaid
flowchart LR
    seed[Seed JSONL] -->|Load| admit
    control["/_twin endpoints"] -->|Append| admit
    builder[Story builder] -->|Append| admit
    subgraph log [eventlog.Log]
        admit[admit: sequence, actor, type,<br/>timestamp, then Domain.Check] --> events[(events in sequence order)]
        admit --> apply[Domain.Apply]
    end
    events --> projection[Projection, docs/projection.md]
```

- **Envelope** (`internal/eventlog`): `Seq`, `At`, `Actor`, and a typed `Payload`. The payload holds only the cause. Derived fields never appear in it.
- **One admission path.** `Log.Append` (live) and `Log.Load` (JSONL) both call `admit`, so a seeded event gets exactly the validation an API write will. A rejected event records nothing and doesn't use a sequence number.
- **Sequence** starts at 1 and rises by one. `Load` checks a line's `seq`, if it has one, against the line's position, so a gap or repeat fails.
- **Timestamps** are whole seconds in UTC and never decrease as the sequence rises. Ties are allowed. An event dated in the future of the clock's now is scheduled until the clock reaches it (below), so every recorded event is visible.
- **Actor** is required. It is a user's login, an App's bot (`slug[bot]`), or `twin` (`eventlog.HarnessActor`, in every twin's log) for causes that are GitHub's own, like a plan being set. No user can take the login `twin`.

## Decisions

- **`Clock` has `Now()` and `Advance()`.** `Now` is read-only: the timestamp for the next event, whole seconds in UTC. The log calls `Advance` only after an append stamped from `Now` was recorded, so a rejected event never moves a stepping clock. `internal/clock` implements both (see below). The log reads `Now` once per operation. A draft with its own `At` (a seed, a builder's `At(t0)`) never touches the clock, which may then be nil. If the clock is behind the last event, the append fails with `ErrTimestamp` rather than bending the order.
- **Future-dated events are scheduled, not appended early.** Order and causality are the sequence, and timestamps never decrease as it rises. So an event dated T+1h can't be admitted while the clock reads T: every later live append at "now" would be earlier than it and fail, and stamping those with `max(now, last.At)` would make live writes invisible until T+1h. Instead `Append` of a draft dated after the clock's now (or `Load` of such a line) holds it in a schedule and returns it with `Seq` 0 (`Event.Scheduled`). It is sequenced and validated (`admit`, so observers and the projection see it then) when the clock reaches it. Rules:
  - **Release is the log's job.** `Log.SetClock` and `Log.AdvanceClock` move the clock and release what became due; `Append` releases first, so a live write never overtakes a due event; `Visible` and `VisibleAfter` release and then read, which is what a wall clock needs because it moves unannounced. The server calls those, not `Release`. `Events` and `After` read the recorded events without releasing, for saving and catching an observer up. Release admits in time order, ties in scheduling order, and sequence numbers are assigned on admission, so a scheduled event's ID is known only when it appears.
  - **Fail early, for its own faults.** Scheduling dry-runs the recorded events, what is released before the new one, and it, in release order, on a scratch log with fresh domains (hence `eventlog.Factory`, which builds a domain set; a domain that depends on another is built with its own dependency). An event that is wrong by itself, or depends on something that isn't there by then, fails at `Append` or `Load` (`ErrScheduled`, on the line for `Load`). Only the new event is judged: one before it that a live write has spoilt is passed over, and one after it that it spoils is taken for spoilt, as if a live write had done it. What that costs is [below](#what-is-kept-between-dry-runs).
  - **Drops are data.** Live writes, or others scheduled, between scheduling and the due time can still make an event invalid (its key was taken, its repository archived). It stays scheduled, as another write can make it valid again, and if it is refused when due it is dropped, and appended to the persistent `Log.Dropped()` (event and reason, wrapping `ErrScheduled`), which the server shows at `/_twin`. The other due events still release and the sequence has no gap; a drop can cascade to events that needed it. `Release`, `SetClock` and `AdvanceClock` also return what they dropped, but nobody has to catch it, and `Append` never fails because of someone else's drop.
  - **A clock move is not rolled back** if releasing drops events: the clock is where the harness put it, and the drops are the data. (Setting it backwards is refused, so there is nothing to undo to.)
  - **Observer failure is not a drop.** It means the projection is faulty. The event stays scheduled, and the log is broken: every later `Append`, `Release`, `Visible` or clock move returns `ErrBroken` until the log is rebuilt from its events, which `Save` still gives ([getting a world back](server.md#a-twin-that-is-broken)).
  - **Nor is a panic** (`ErrPanic`), of an observer or of a domain, in a dry run too: the log recovers it and is broken, as nobody knows what it left half done. The event isn't recorded, and the projection's tick is rolled back.
  - Without a clock nothing is in the future, so every event is admitted at once (seed-only tools).
  - **JSONL.** `seq` is optional on input; if present it must equal the line's position, which catches a deleted or repeated line, and the log assigns numbers itself on admission. The file is time ordered (checked, scheduled lines included), so the admitted events are a prefix of it and get the numbers the file gives them. A seed therefore loads under any start clock; the clock only decides how much of it is already recorded. `Save` writes recorded events and then pending ones, each with the number it has or would get next, so a second `Save` gives the same bytes.
  - **A saved log always loads**, on the clock it was saved at or a later one. A scheduled event that would be refused as things stand is saved with `"may_drop":true`, and `Load` then drops it when due rather than refusing the file: at once, into `Dropped()`, if the clock is past it. The log has to say so, because nothing else in it can: what the event needed may itself have been dropped, and dropped events aren't saved, so the line looks like a seed's mistake. Every other line that is refused fails the load, by its number.
    - `Save` finds them by one dry run, only when something is scheduled, on domains of its own, so it changes nothing. `Load` dry-runs the same events, so those marked are just those refused. A marked line that is valid after all is taken, and the next `Save` works the marks out again.
    - It is `true` or left out, on a line of a seed only (`POST /_twin/events` refuses it), and not on an event that can't be scheduled (`Unscheduled`). On another recorded line it can't be told from one the clock has passed. A seed written by hand may use it, and then asks for that. The line has a `seq` like any other, its place in the file.
    - Events already dropped aren't in the log, so the list of them starts again with a load.
    - What the twin makes itself needs no mark: a follow-up or a deadline is made when its cause is there, and if a spoilt event was the cause, never. One that is refused has [a line of its own](#one-that-is-refused). An event only the twin records (`SelfRecorded`) is recorded as it happens. A batch is judged event by event, so one may spoil another of it that is scheduled.
    - A payload that can't be written as JSON is refused by `Append` (`ErrInvalid`), as is a time outside the years 0 to 9999 (`ErrTimestamp`): neither could be saved.
  - **Where the clock stood** is no event, and no cause, but a line of what the twin saves (`Log.SaveWithClock`), of the type `clock_stood`, which no domain has: [what it is for](server.md#a-saved-log). It stands by its time among the others, and what is dated after it is scheduled. Who makes the clock reads it first (`eventlog.Stood`, in `command.SeedEnd`), and `Load`, which is given a clock, only checks that there is one such line, in its place. `Save` leaves it out, so a story has none, unless it says where its twin begins (`Line.Stand`), as [Buildkite's example world](buildkite.md#the-example-world) does.
  - The clock's step and mode aren't in the log. The harness sets them. The schedule is not a timer: nothing is released until something moves the clock or reads.
- **Observers keep the projection in step.** `Log.Subscribe` registers an `Observer`; `Observe(ev)` runs for each event after validation and before it is recorded, and an error rejects the event and breaks the log (`ErrObserver`, then `ErrBroken`: see above). The projection subscribes, so the log and projection can't diverge, and applies in a transaction so a failure leaves it unchanged. After `Load`, subscribe, then feed the observer `Events()`.
- **Single writer, no mutex.** A `Log` is not safe for concurrent use. The server serialises `Append`, the clock and every read of the log and projection with one mutex (`internal/twin`, [server](server.md#concurrency)). A mutex inside the log would hide that rule rather than keep it.
- **`Load` is a constructor.** `eventlog.Load(r, clock, factory)` returns a log or an error, never a half-loaded log.
- **References are logins and `owner/name`, not IDs.** Fixtures are written by people, and v1 has no renames. They are matched case-insensitively and keep the case they were created with, as on GitHub.
- **Domains own their validation state.** The log knows nothing about GitHub. A `Domain` supplies its payload types, `Check` (read-only, against the log so far) and `Apply` (records an admitted event in an index). That index only answers "is this cause allowed now"; it is not the projection and no API is served from it. The control plane reads one thing of it, what [runner rules](runners.md#decisions) have done. Two copies of the state is the price of the log not depending on SQLite.
- **A domain can depend on another.** The pull request domain ([pull request events](pull-request-events.md)) takes the `*orgdomain.Domain` and asks `Permission`, `CanRead`, `ActorExists`, `AccountID`, `Repo` ("no comment from an actor who can't see the repo"). `domains.All` builds both from one instance, so a dry run of the schedule gets a fresh pair.
- **Payload decoding is strict.** Unknown fields, a missing or `null` payload, trailing data and a sub-second or non-UTC timestamp all fail with the line number. A fixture typo can't silently become a default.
- **Settings default to GitHub's.** A new organisation has base permission `read`, members can create repositories, and members can't change visibility (believed). `OrgCreated` carries no settings; `OrgSettingChanged` changes them.
- **One cause, one event type** (`membership_publicised` and `membership_concealed`, `repo_archived` and `repo_unarchived`), except where domain.md names one cause (`repo_visibility_changed`).
- **Invented rules are labelled `believed:` in code**, with the source they come from: user-repository collaborators are write-only, the last owner can't leave or step down, `DefaultSettings`, the bot's coarse permission, forks inheriting visibility, `MembersCanChangeRepoVisibility`, and a removed member keeping their direct grants (open in [domain.md](domain.md)). A recording replaces each.
- **Bots get a coarse permission.** An App's bot on a repository in its installation has write if any installation permission is write or admin, else read. That is enough to ask "can this actor see the repository" and nothing finer; the PR domain refines it when it needs per-resource permissions.
- **Fault rules are events.** The fault domain (`faultdomain`) has `fault_scripted` and `faults_cleared`, caused only by the harness, so a seed carries a run's fault script ([faults](faults.md)). How often a rule fires depends on requests, so it is not in the log; a [webhook rule's](webhooks.md#faults-and-disorder) follows from it.
- **GitHub's invitation limits are events.** `invitation_limits_set`, caused only by the harness (`/_twin/limits`) and unstepped, sets the organisation invitation rate limit and lifetime, so a seed carries the limits a run used ([rate limits](rate-limits.md#invitations)).
- **Consistency settings are events.** The consistency domain (`consistdomain`) has `consistency_set`, caused only by the harness, so a seed carries the delays a run used ([consistency](consistency.md)).
- **Tokens are events.** `token_issued` (holder: a user, or an App's bot) declares a bearer token, so who a request acts as is in the log like everything else ([server](server.md#tokens)). Users issue their own; the harness issues a bot's. It bumps nothing. A bot's token may name its installation, narrow it to repositories and permissions the installation holds, and expire (`expires_at`): `POST /app/installations/{id}/access_tokens` appends one as the App, an hour from the clock. `token_revoked` ends a token: the harness, or the bot revoking its own (`DELETE /installation/token`). `app_registered` carries the App's `client_id`, homepage `url`, `public_key` (PEM) and the `permissions` it asks for, so the twin can verify the App's JWT.
- **Seeding is direct.** Invitations are accepted and collaborators granted in one event each. A repository invitation can also be told as GitHub has it: `collaborator_invited`, then `collaborator_invitation_accepted` or `collaborator_invitation_declined` by the invitee, or `collaborator_invitation_changed` or `collaborator_invitation_removed` by an admin; `collaborator_added` for a non-member stays as the shortcut.

## An event the twin makes

Some of GitHub's events have no caller: [auto-merge](domain-pull-requests.md#auto-merge) merges a pull request because an approval, a check or a changed rule removed the last thing holding it. The merge is recorded as an ordinary event, a cause like any other. Everything that reads the log (the projection, webhooks, git, a saved file) then needs to know nothing about it.

[Workflow runs](actions.md#what-a-workflow-file-starts) are requested the same way, by whoever caused the push, and [their jobs](actions.md#derived-state) queued and skipped, by `github-actions[bot]`. Of what one event brings on, its runs come first, then deletions of merged heads, jobs, merges, and what a merge queue does.

**The mechanism.** A domain that implements `eventlog.Follower` is asked, after each event is admitted, `Follow(last) (Draft, bool)`: does the state now bring on another event? If so the log admits it at once through the same path (`Log.settle`), and asks again until the answer is no.

- **When.** In the same append, before anything else can happen: after a live append, each event of a batch, each scheduled event released and each line loaded. No timer and no background job.
- **Time.** The cause's own `at`. The clock isn't read or stepped for it, so it is the same second in every clock mode, and a seeded cause in the past has its follow-up in the past.
- **Actor.** Whoever the domain says: for auto-merge, who enabled it. Their rights are checked by the event's own `Check`, now, not those of whoever caused the last event.
- **Number.** The next one. `Append` returns the event asked for; the follow-up is in the log after it.
- **Refusal.** A domain offers only what its `Check` accepts. One refused anyway is a fault of the twin's: [it is dropped, and said to be](#one-that-is-refused).

**Why it is made once.** `Follow` is a pure function of the events admitted so far, so the log can always tell what must come next:

- _A recorded log applied again_ (the projection's rebuild, a rehearsal, a scheduling dry run) admits recorded events without asking.
- _A saved log loaded_: `Load` asks after each line and compares the answer with the next line. The same event is the one recorded, and isn't made again. So a saved log loads to the same log, byte for byte.
- _A log appended event by event_, as a harness may: a draft identical to a follow-up just made is answered with that event.

**A seed may leave it out.** A file with the enabling and the approval but no merge gets the merge on load, right after the event that freed it. The events after it are then numbered one higher than their lines, and so are the IDs made from them: a seed that names a later comment or review by ID should be saved from the twin, or include the merge. `seq` in the file still counts the file's lines. A follow-up of a scheduled event is made when that event is released.

**Not in the log**: that an event was made this way, except where GitHub shows it. A `pr_merged` says `"auto": true`, because it is checked differently ([what holds it](domain-pull-requests.md#auto-merge)); no API can set it.

What a follow-up can't express is something that happens because time passed and nothing else did: that is a deadline.

## A deadline

The merge queue gives up on a group whose checks [never reported](merge-queue.md#time). That is an event the twin makes too, but at a time when nothing else happened. A deadline is a follow-up with a time of its own.

**The mechanism.** A domain that implements `eventlog.Waker` is asked `Wake() (at, Draft, bool)`: what is the next event that time alone brings on, and when, if nothing is recorded first? The log makes it when its time has come, through the same path (`Log.wake`), then its follow-ups at the same time, and asks again. It keeps no answer, so an event before the deadline cancels or moves it by changing what the domain says next. The merge queue does ([its two](merge-queue.md#time)).

- **When.** Wherever scheduled events are released: a move of the clock, a live append, a read. The deadline has come once the clock reads its second. There is no timer: on a wall clock the [background sender](server.md#concurrency) wakes for the next one, as it does for a scheduled event.
- **Its time is the deadline's**, not the clock's, and a step clock doesn't step for it. One jump over several makes each at its own second, and those they bring on. One whose time is before the event that called for it is made at that event's time, since timestamps never decrease.
- **Order.** In time order with the schedule. At one second, scheduled events first: a check seeded for the deadline's own second is in time. A live write at that second is late, and comes after. Of two domains' deadlines at one second, the first domain's in the factory's order.
- **An append with a time of its own**, now or past, brings only the deadlines before that time, so at the deadline's own second it is in time too. That holds without a clock, where the drafts say what time it is; one that is then refused leaves the deadlines before it made. A write of several events from an API is a live one, and is preceded by what is due (`twin.Writer.AppendAll`).
- **Refusal** is [as a follow-up's](#one-that-is-refused).
- **`next_due`** in `GET /_twin/status` (`Log.NextDue`) is the sooner of the next scheduled event and the next deadline, so a harness can move the clock to it. `pending` counts scheduled events only.
- **Too many** of them (`eventlog.Omitter`): a domain may say, before the first is made, what it won't make of those before a time. That is an event as well, at the last event's time, so a load reads it and makes the same. [Schedules](actions.md#schedules) do.

**Why it is made once.** `Wake` is a pure function of the events admitted, as `Follow` is, and is given no clock. Before an event is admitted for the first time, the deadlines before its time are made, whichever way it came: so between two events of a log there is never one missing, and `Load`, which does the same before each line, has nothing to add to a saved log. It loads to the same log, byte for byte. The dry run of the schedule does it before each scheduled event, and a batch's rehearsal as the batch will. A log appended event by event is answered with a deadline just made, as with a follow-up.

**A seed may leave it out**, as a follow-up: it is made before the first line of a later time. One after the last line waits for the clock, even if the clock is past it already: the first read makes it, and it is then news, to webhooks too.

**Not a visibility rule**, as `mergeable`'s delay or a stale check run is: what it brings on can bring on more, so it has to be in the log.

## One that is refused

A follow-up, a deadline or what a runner rule has a job do can turn out to be refused by its own `Check`. That is a fault of the twin's, and never of whoever wrote last, whose write stands and is answered as ever. The twin goes on without the event, and says so:

- **It is in the log**, though it didn't happen (`Log.Refused`). A saved log has a line where it was refused, with why, and with no number of its own: `{"seq":0,"at":"…","refused":"event 8 (job_expired): …","actor":"twin","type":"job_expired","payload":{…}}`.
- **It is told**: an error in the twin's own output, `refused_own` in `GET /_twin/status` (a count, 0 in a sound twin), and `refused_own` in `GET /_twin/dropped`, each with the event and `after`, the number of the last event before it.
- **What is behind it happens.** `Follow` and `Wake` are given `skip`, which says what was refused and still would be, and pass over it.
- **If the state comes to take it**, and the domain still calls for it, it is made then, and stays in the list. If it is refused again after that, it is listed again.
- **It brings nothing on for ever.** While something stands refused, the twin doesn't make the very same event twice in one second: the second is refused too. (A run is told to stop, its job's end is refused, and so it still has to be told.) Each later event may bring it on once more.

**Why it is in the log**, and not dropped and worked out again by a load, as `Follow` and `Wake` are functions of the log. A refused deadline leaves no event, so a load can't know when it was asked for: a write in the same second comes after a deadline that the clock reached, and before one that a load makes. A line needs no such care, and a later version of the twin that would have taken the event reads the same world from the file: it makes the event once the file is read, so that no line of it gets another number.

**In a test it breaks the log**, so that no test passes over one: `ErrBroken`, wrapping `ErrOwnRefused`, and a file with such a line doesn't load. That is the default of `eventlog.New`, of every twin's `Config` and so of the fidelity replay and other tools. A test that means to have one says so with `Config.Refusals{GoOn: true}`, whose `Also` refuses more of them. `command.Refusals` has the twins' commands go on.

**What still breaks it for good**, in a command too, as going on would serve a wrong world or none:

- **The projection, or another observer, refusing what the domains took**: the answers would no longer be the log's.
- **A domain that offers what `skip` told it to pass over** (`ErrOffersRefused`): nothing behind it could ever happen, and nothing would say so.
- **An event that is no event**, of a type that no domain has or without an actor: no line of a file could say it.

How somebody gets their world back is [the server's to say](server.md#a-twin-that-is-broken).

## What is kept between dry runs

A dry run applies events that haven't happened, and a domain can't undo one. So the log keeps two logs beside its own, each with domains of its own, made when first asked for by replaying what is recorded:

| Log | For | Is at |
| --- | --- | --- |
| The rehearsal (`batch.go`) | `AppendBatch` | The last recorded event. A batch that is refused after some of its drafts passed spoils it |
| The forecast (`forecast.go`) | Scheduling and `Save` | After what comes of the schedule, as far as it was asked. It answers for what it has released, goes on for what is scheduled later, and stays right as the clock gets there |

Either is replayed from the start only when it can't be brought to where it has to be. For the forecast that is after a write or an event scheduled before what it has released. An event that comes before all that is scheduled, and before any deadline, needs neither: the log's own domains say.

## Events from outside

`Log.DecodeDraft(line)` parses one JSONL line into a `Draft` with the same strictness as `Load`, for sources that aren't a seed file: the control plane's `POST /_twin/events`. `at` is optional (left out, the clock stamps the event), and `seq`, `may_drop` and `refused` must be absent, as must a line that says where a clock stood, because the log assigns sequence numbers and judges the event now. `Event` marshals as its JSONL line, so an event can be served as it is saved.

`Log.AppendBatch(drafts)` appends several drafts all or nothing: it rehearses them on a rehearsal log (domains of its own, built by the same factory and kept caught up with the recorded events between batches, a copy of the schedule, a copy of the clock via `Cloner`) and only then appends for real, with a wall clock held at one second from the first to the last (`Holder`), so that the two can't differ and a batch is one instant. A batch costs its own drafts and the events since the last batch, not a replay of the whole log; a rehearsal that is refused after a draft of it was recorded, or that disagrees with the real run, is thrown away and rebuilt by the next batch. If a draft fails for real after the rehearsal passed (an observer failing, which breaks the log), the events appended before it stay appended and are returned with the error: `twin.Writer.AppendAll` steps the clock for them and `rest.commandAll` answers it as a fault, not a refusal. The control plane uses it. `Load` skips blank lines (the "seq" position check counts events, so it is unaffected; errors still name the file's line).

## Clock and randomness

`internal/clock.Clock` is the one clock, and the only code allowed to read the wall clock. It reads whole seconds in UTC and never moves backwards.

| Mode     | Constructor            | Moves when                                       |
| -------- | ---------------------- | ------------------------------------------------ |
| `Manual` | `NewManual(start)`     | the harness calls `Set` or `AdvanceBy`           |
| `Step`   | `NewStep(start, step)` | an event is recorded (`Advance`), or as `Manual` |
| `Wall`   | `NewWall()`            | real time passes; it can't be set or advanced    |

A step of 0 keeps every write in one second for tie tests; `DefaultStep` is 1 s. A payload that implements `eventlog.Unstepped` (the fault rules, [faults](faults.md)) is stamped from the clock but doesn't step it: it is a harness instruction, not a GitHub write. One that implements `eventlog.Unscheduled` (an attempt at a [webhook delivery](webhooks.md#replay)) can't be dated after the clock's now: `Append` and `Load` refuse it. One that is `eventlog.SelfRecorded` (the same attempt) is only the twin's to append, though a seed may have it. `Set` to an earlier time fails with `ErrBackwards`, and a wall clock that is corrected backwards holds still. Sub-second times, steps and durations are refused (`ErrPrecision`) rather than truncated, so a typo can't silently move the clock. So is a time outside the years 0 to 9999 in UTC (`ErrRange`), as a start too, since JSON has no way to write it: a step clock that writes take to the last second of 9999 stays there, and a deadline after it never comes. `NewWallFrom(src)` takes the source of real time, for tests. Move it through `Log.SetClock` or `Log.AdvanceClock`, which release the scheduled events that became due; moving the clock directly leaves them for the next `Append` or `Visible`.

`internal/rng.Source` is the seeded random source (PCG, whose stream Go keeps stable). `Fork(name)` derives an independent stream from the seed and a name, so adding randomness in one part of the twin doesn't shift another. Pass it as a parameter; nothing else may import `math/rand` or `crypto/rand`.

**What is drawn into the log is drawn for its event, not from a stream.** A stream begins again as a saved log is loaded, and would give what the log has already. So a token's string is of the fork named by the sequence number that will issue it (`twin.Draws.Token`), and drawn again while the log has it, as one whose lines were moved by hand may. IDs and Buildkite's UUIDs are made of the event alone. `controltest.SavedLogs` has each twin and the one loaded from its log mint after every load: the same, and never twice. What isn't in the log may repeat: an upload's session, `GET /zen`.

Neither is safe for concurrent use; the server serialises them with the log.

## Adding an event type

1. In the domain's package, a struct with `json` tags in `snake_case` and an `EventType()` method. Events refer to repositories by `owner/name`, to what has a number by its number, and to what has neither by database ID.
2. `check(d, ev)` returns an error wrapping `ErrInvalid`, `ErrReference`, `ErrExists` or `ErrNotAllowed`, and changes nothing. `apply(d, ev)` records the effect in the index.
3. List it in its file's payloads (`statusPayloads`, say), which the domain's `Payloads` puts together. The story test in `orgdomain` fails if a listed type has no event in it.
4. Add its row to the event type table, in its domain's file of [`internal/eventlog/typetable`](../internal/eventlog/typetable/typetable.go): `type | constants | gate | size | rules | webhook`. Constants is `safe` once the type is known to change none of [REST's constants](rest-organisation.md#how-a-body-is-made); webhook is `family` with a rule in each family it causes, or `silent:` and the reason ([adding an event](webhooks.md#adding-an-event)). The table's own test names a type without a row, and the twin doesn't start with a type that is neither in a family nor silent. Gate, size and rules say whether [some of the projection's systems](projection.md#systems-that-look-narrowly) run after it: `gate` or `no gate`, and so on.

A new domain is a new package that implements `eventlog.Domain` and is built by the `eventlog.Factory` passed to `eventlog.New` and `Load`. Event types must be unique across domains. One whose events name things kept beside the log is also an `eventlog.Completer`: when a load is refused for one, the error lists all the log lacks ([packages](packages.md#the-blob-store)).

## Identifiers

`internal/ids`: the database ID of the entity an event creates is the event's sequence number, so ordering by ID is creation order. Node IDs are derived from a kind and a database ID, never stored: the kind, `_`, then URL-safe unpadded base64 of the MessagePack array `[0, id]`. Checked against the test org on 2026-11-29: `O_kgDOFZhgGw` for organisation 362307611, `U_kgDOFZiGQg` for user 362317378, `R_kgDOV_KiMQ` for repository 1475519025. The `BOT` and `A` prefixes are still believed.

A bot and its App both take the sequence of the `app_registered` event: they are different types, so their node IDs differ.

An event can create several things of one kind (a review and its comments). The event's own entity (the review) takes the sequence and its children (the comments) `ids.Child(seq, i)`, that is `seq * 1000 + i`, so IDs of a kind still rise with the sequence ([pull request events](pull-request-events.md#identifiers)). The pull request domain's node IDs carry the repository's ID (`ids.NodeInRepo` and the shapes beside it).

## JSONL

One event per line, keys in this order:

```json
{
  "seq": 1,
  "at": "2026-01-01T00:00:00Z",
  "actor": "alice",
  "type": "user_created",
  "payload": { "login": "alice" }
}
```

An event an App's bot made with an installation token also has `"installation"` (after `"actor"`): the installation it acted through, its `app_installed` sequence (`Event.Installation`). The domains bound the bot's reach by it: a token acts for its own installation's organisation only, though its bot is one actor for every installation of its App (`orgdomain.CheckActing`, `botPermission`). The API's append function (`twin.Writer.Append`) takes the request's credential and fills it in, so no handler can leave it out; a seeded bot event without it may act through any installation of its App, as before.

An event that a GitHub Actions job made with [its token](actions.md#job-tokens) has `"job"` in the same place, and no installation: the job's check run (`Event.Job`), filled in the same way. It is by `github-actions[bot]`, and is refused once the job is over. A runner's reports, and what the twin does of a run by itself, have none.

`Save` is deterministic: the same log gives the same bytes. Optional payload fields (a pointer, or `omitempty`) are left out when unset; a pointer means "this field changes". `omitempty` also drops an empty list or map, so a field where empty and absent differ (a token's `repositories`, `permissions` and `scopes`, an App's `permissions`) is `omitzero`, or replay would change its meaning. `TestPayloadsKeepEmptyValues` ([roundtrip_test.go](../internal/domains/roundtrip_test.go)) checks every payload, and lists the fields where the two are the same.

## Writes

A write endpoint is a command handler ([decision](writes-now.md)). It runs inside `Twin.Exclusive` like a read, and does these in order:

1. **Authenticate and find the viewer**, as a read does. Credentials are checked before the route's rules, as on GitHub.
2. **Check permission per viewer** against the projection, with GitHub's answers: a repository the caller can't see is a 404, not a 403; one it sees but may not change is a 403 (or the operation's own 404 where GitHub gives one). A token's scopes and an App's permissions limit it too ([server](server.md#token-scopes)).
3. **Validate** the body and state. A failure is a 422 in GitHub's shape (`message`, `errors` with `resource`, `field`, `code`, `documentation_url`), a malformed body a 400, a conflict (a name taken, a stale `sha`) the status GitHub gives. Check in the domain's `Check`, so a seed that does the same thing is refused the same way.
4. **Append one event** through the one append function, with the caller as its actor (and an installation token's installation, from the credential) and the clock's now as its time. It records the cause ("comment posted"), never the effect; derived fields (`updated_at`, counts) come from the projection. A write that changes several things is still one event; a handler never writes SQLite.
5. **Answer from the projection** after the tick, so the body is what a read would return a moment later. Status codes follow GitHub's (201 for a create with a `Location` header, 200, 204 for a delete, 202 where GitHub accepts and works later). A GraphQL mutation answers with its payload from the same projection.
6. **Secondary rate limits** are not simulated from load. A write counts against the primary budget like a read; a secondary limit comes only from a [scripted fault](faults.md), which fires before the handler and so appends nothing.

A rejected write appends nothing and doesn't move the clock. A seeded event and an API-made one are the same event, so a lab story act and a write endpoint are interchangeable, and a write replayed from the log gives the same state.

### The pieces every write uses

Card 072 (repository create and delete, `createRepository`) built them; later write cards copy its handlers.

| Piece | Where | What it does |
| --- | --- | --- |
| `twin.Writer` | `internal/twin/write.go` | The one append function as a handler reaches it: `Append(actor, payload)` drafts an event with no `at`, so the clock stamps it (a step clock then steps), runs it through `Log.Append` (the domains' `check`, then the projection), and marks the request's read trace incomplete. Only inside `Exclusive`. `server.New` hands it to both APIs (`rest.Writer`, `graphql.Writer`) |
| `orgdomain.RefusalOf` | `internal/eventlog/orgdomain/refusal.go` | The one classification of a domain's refusal (`ErrBlocked`, then `ErrNotAllowed`, `ErrExists`, `ErrInvalid`, `ErrReference`; anything else is a twin fault) that both APIs' `command` switch on, so they can't read a refusal differently |
| `auth.MayWrite` | `internal/github/auth/write.go` | The one rule for whether a caller may write at all: a user may try any write; an App's JWT only its own operations; an installation token a write its operation lets Apps make (`auth.BotWrite`) with the permissions it needs (`auth.Permissions`). Each API calls it from its one write gate ([server: Apps](server.md#apps)) |
| `s.writeGate` | `internal/github/rest/write.go` | Every REST write's first step: 401 anonymously, the integration 403 for a caller `auth.MayWrite` refuses. `command` refuses to append for an operation that skipped it (`errUngated`), and `TestEveryWritePassesTheWriteGate` sends every served write as the App's bot (refused, appending nothing), checks each row of the operations table says how it treats an App, and sends each again as an App with every permission |
| `blocks.Refused` | `internal/github/blocks/blocks.go` | Whether a write to an issue or a pull request is by someone its repository's owner, or its author, has blocked ([the rule](domain.md#a-blocked-users-writes-to-issues-and-pull-requests)). Each API asks through its `notBlocked`, once the viewer is known to see the repository |
| `service.command` and `refusals` | the same | Appends the operation's one event and maps the domain's refusal (`orgdomain.RefusalOf`'s kinds; `blocked` falls back to `invalid`) to the operation's GitHub answer. A refusal the operation doesn't map is a 500, never a guess |
| `service.commandAll` and `cause` | the same, and `twin.Writer.AppendAll` | One request GitHub makes as one change that the twin keeps as several events (an issue PATCH that edits, labels and closes): each a `cause`, its payload and its refusals, appended as one batch (`Log.AppendBatch`: rehearsed, all or nothing), all at the clock's now, the clock stepping once; a refusal is answered through the refused cause's refusals |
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
3. `s.command(x, v, payload, refusals{...})` (it returns the error to answer with, or nil). The rule itself (who may create in an organisation, a name taken, its settings) is the domain's `check`, so it isn't written twice: the refusal comes back and `refusals` says what GitHub answers.
4. Read the result back as a read would (`s.reader.Repo`, `s.fullRepoObj`) and answer: 201 with `Location`, 200, or 204.

**A PATCH causes at most one event.** GitHub's one PATCH can change what the twin keeps as separate causes (`repos/update`: settings, visibility, archiving). The handler compares what was sent with the resource as it is and drops each field at its current value, so a client restating the whole resource still causes one event; nothing left appends nothing and answers the resource as it is; two causes at once are 501 (`repoUpdate.event` in `service_settings_write.go`).

**Request bodies carry no defaults.** The REST generator strips `default` from every schema a request body reaches when it trims `openapi.json` ([REST codegen](rest-codegen.md#the-trimmed-description)), so a property the body didn't send is unset (`OptBool.Set` is false) and a PATCH changes only what it names: `repos/update`'s sixteen defaulted properties (`archived: false`, `has_issues: true`, `private: false`) would otherwise all be "sent". A create applies GitHub's default itself, by name: the event records what the body sent (`sentBool`; unset is the domain's default), and a flag the twin doesn't model is 501 only when sent as other than GitHub's default (`offDefault` with the `def…` constants in `service_repo_write.go`).

GraphQL input defaults are different, and stay: the GraphQL spec makes an omitted input field take its default, so "sent the default" and "not sent" are the same request on GitHub too, and gqlgen filling them is faithful. The schema is served as GitHub publishes it (introspection included), so they aren't stripped. A mutation treats a defaulted field as always sent (`createRepository`'s `hasWikiEnabled: false` is a request for no wiki). The update mutations of the milestones' scope (`updateRepository`, `updateTeam…`, the organisation's settings) have nullable fields with no defaults, where `nil` is "not sent".

**One file per domain.** A domain's REST writes go in `service_<domain>.go` (or `service_<domain>_write.go` beside its reads), its mutations in `internal/github/graphql/mutation_<domain>.go` (`mutation.go` is the plumbing: `writeGate`, `command`, `refusals`), and its agreement test in `internal/github/agreement/writes_<domain>_test.go`, so cards in flight at once touch different files.

Messages and statuses GitHub gives for refusals are believed until a capture records them, and say so where they are defined.

### Commands

Most writes need no more than the above: the rule is the domain's `check`, so what REST's and GraphQL's handlers have in common is one event. Where a write decides more than that before it appends, the decision is a **command**, one function that every way of making the write calls:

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

## Not yet in the log

Causes from [domain.md](domain.md) left out (all that is in is in [the catalogue](events-github.md)). A repository with forks can't be deleted either (`ErrInvalid`).

- **Renamed and transferred repositories.**
- **Billing managers**, `internal` visibility, and installations on user accounts.
- **GPG keys**, which wait for signed commits.
