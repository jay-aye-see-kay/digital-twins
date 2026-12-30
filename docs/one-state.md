# Decision: one state, no event log

> Each twin keeps one copy of its world, in SQLite. A write is one transaction that checks, changes and derives, or is rolled back. The event log, its replay and everything built to protect it go. Decided 2026-12-30; the cards are [394](../tasks/done/394-engine-and-npm.md) to [415](../tasks/ready/415-one-state-review.md), and until 415 is done this file wins over any other that disagrees.

## Why

The world is stored twice. Each domain checks a write against Go maps, then a projection applies it to SQLite, which answers every read. Go maps can't be undone, so a batch needs a rehearsal, a scheduled event a forecast, and a refused event of the twin's own a line in the log. All of it served replay, which nobody uses, and every feature paid for it by being written twice.

A prototype of npm's twin on one state (the local branch `spike/one-state-npm`; only npm builds there) gave the same answers over 15,000 random operations, with 12% less code in its domains. Loading 20,000 events took 0.53 s instead of 0.40 s, and starting from a snapshot of them 4 ms.

## What we keep, and what goes

| Kept | Gone |
| --- | --- |
| The same script gives the same answers and IDs: one writer, a simulated clock, seeded randomness | The event log, saved logs, replay and rebuild |
| IDs from one counter that every write takes the next number of, as the log's sequence did, so no ID moves | Exporting a running twin as a seed |
| What the service does by itself: auto-merge, merge queue timeouts, workflow schedules, job expiry | Events dated in the future, and the schedule, dry runs, drops and `may_drop` they need |
| History the service shows: timelines, activity feeds, webhook deliveries | `/_twin/events`, seed files, and the catalogue of event types as something a user writes |
| Every answer of the APIs | A twin that is broken for good: a fault rolls back and fails one request |

**A list of past writes may come back** as a debugging view. Nothing is built for it now. What keeps it cheap is a rule we want anyway: every write goes through one function that has its actor, its time and its typed content. Don't add a second way in.

## The engine

```mermaid
flowchart LR
    api[API handler] --> do
    control["/__control"] --> do
    story[Go test's story] --> do
    subgraph do [Do: one transaction]
        check[check, with SQL] --> change[change rows] --> derive[systems] --> next{follow-up?}
        next -->|yes| check
        next -->|no| owed[webhooks owed, as rows]
    end
    do -->|refused or failed| back[roll back]
    do --> db[(SQLite: the whole world)]
    db --> reads[reads]
```

- **All that affects an answer is a row**: the data, the clock, blobs, webhooks owed and sent, fault counts, rate budgets, the random source's position. What isn't a row is a cache, and is dropped on a restore: the bare repositories git serves, parsed files.
- **A check is Go over SQL**, in the transaction. Pure rules, given facts, stay pure functions.
- **A follow-up** (auto-merge merging, a run being requested) is made in the same transaction as its cause, by asking the state what it now calls for.
- **A deadline** is a question to the state: what does time alone bring on next, and when? Moving the clock makes each at its own second.
- **A refused follow-up or deadline** is a bug of ours. In a test it fails loudly; in a command it is logged, counted in the status, and left out.

**In the code** (since [394](../tasks/done/394-engine-and-npm.md)): a domain is a `projection.Module`, a struct with its payloads, tables, `Check`, `Apply`, systems, follow-ups and deadlines; `engine.Held.Do` is the way in for a handler, and `engine.Shell.Do` for who doesn't hold the twin; `engine.Config.Around` sees each write before and after. `command.Worlds` makes all of it anew for a snapshot. The toy twin in `internal/engine/control` has one of everything, and npm's twin (`internal/npm`) is the pattern for a domain.

## Time

- **It only moves forward**, but for restoring a snapshot, which brings its own time.
- **Nothing is dated in the future.** To have something happen later, move the clock and then do it.
- **A simulated clock steps by a write** (one second by default), or when told to: `advance`, or `set`.
- **Real time** is an action: "run from here". The clock goes on from whatever it reads, at real speed. So a history is told on a simulated clock and then let run. `buildkite-twin` starts at the machine's time, running.

## Setting a world up

**A script, in any language**, that uses the service's own API, and `/__control` for what that can't do. There is no file format. We timed 3,000 writes against the GitHub twin: one real API call each took 2.5 ms (a comment) and 4.7 ms (an issue), and one batch of events 1.6 and 4.2 ms, so a batch endpoint isn't worth its concept. Do the setup once and restore a snapshot instead.

**The rule: nothing in `/__control` that one reasonable call of the service's API can do.** So it stays small, as one day it is what we promise to keep stable. No promise yet.

| `/__control/…` |  | In |
| --- | --- | --- |
| `GET status` | Time, the next deadline, webhooks waiting, refused follow-ups, version | all |
| `GET`, `POST clock` | `{"advance"}`, `{"set"}`, `{"run": true}` | all |
| `GET`, `PUT snapshot` | The world as bytes, and back | all |
| `GET`, `PUT rate-limits` | `{"enabled": false}`; on again starts full, so off and on is the reset. On by default | GitHub, Buildkite |
| `faults`, `consistency`, `runners`, `webhooks`, `webhooks/deliver`, `webhooks/wait` | As `/_twin` had them, but that a wait is for deliveries to settle, never for a type of event | as now |
| `PUT users/{login}` | Create or change: profile, emails, two-factor, spam flag, tokens with scopes | all, in each service's words |
| `PUT orgs/{login}` | Create or change: owner, members, plan, and the settings that have no API | all |
| `PUT apps/{slug}`, `PUT` and `DELETE apps/{slug}/installations/{account}` | Register, with a private key in the answer; install, with tokens | GitHub |
| `POST repos/{owner}/{repo}/push` | [A push](#a-push-without-git) | GitHub |
| `actions`, `invitation-limits` | As `/_twin` had them | GitHub |
| `runner/…` | What `github-runner` and the twin say to each other. No promise, ever | GitHub |
| `PUT packages/{package_type}/{owner}/{package_name}` | Visibility, access, link and download counts | GitHub |
| Anything else with no API, such as a check run's button and what an agent reports of a job | One endpoint each | as needed |

A `PUT` changes the members it is given and leaves the rest, at any depth. [The rules](server.md#control-plane). Two underscores, as WireMock's `/__admin`; no name of ours in it, so that a rename of the project doesn't move it.

**Webhooks**: register them last, and setup sends nothing.

### A push without git

A consumer's tests shouldn't need git, and the API's own way (a tree, a commit, a ref) takes three calls that hand SHAs on. So one endpoint, and the only one of git's: branches, tags, merges, syncs and deletions are one call of REST each.

```sh
curl localhost:8080/__control/repos/initech/web/push -d '{
  "as": "ada", "branch": "fix", "from": "main",
  "commits": [{"message": "Fix it", "files": {"src/a.ts": "...", "old.ts": null}}]}'
```

It is a push by that user in every way: refused by protection, starting workflows, sending webhooks. It answers the SHAs. A commit may have an author, a committer and dates; a file may be base64 or executable; `force` replaces a branch.

## Snapshots

**The world is one SQLite database, and a snapshot is that database.**

```sh
curl localhost:8080/__control/snapshot > base.db      # dump
curl -T base.db localhost:8080/__control/snapshot     # put this twin back there
github-twin --from-snapshot base.db                             # start others there, as many as you like
```

- **Everything comes back**: requests after a restore are answered as they were after the dump, IDs and new tokens included.
- **For the build that made it only.** Another refuses it, and says why. That will never change: it isn't storage.
- **`--from-snapshot` is read, never written**, so many twins can start from one file at once.
- **In memory by default; `--db-in-memory=false` for worlds larger than memory.** Then the database is a file in the system's temporary directory, or in `--db-dir`. It is scratch: removed on exit, never opened again.
- **Blobs are rows**, in chunks, as SQLite holds at most about 2 GB in one value. No directory of them is anybody's to mount. `-blob-dir` and `-git-dir` go.
- **Flags are GNU style**: two hyphens for a word, in the help, the docs and the examples, and names of two or three words that say what they do. Go's `flag` takes both forms already, so only its help needs changing.

## How we get there

**All in, on the branch `one-state`.** No feature, capture or fix lands anywhere meanwhile. Nothing has to stay green: tests, and whole twins, may be broken until the card that mends them. The branch merges to main at the end.

1. **Replace the engine in place**, with npm's twin on it, from the prototype.
2. **GitHub's twin runs on it at once, unchecked.** Its rows are already written by the projection; only checks, follow-ups and deadlines read the Go maps. So every write is taken, and the tests of refusals and of what follows are red.
3. **One thin path, whole**: a push starts a workflow, its check passes, auto-merge merges, a webhook goes out. It is the riskiest part, and the pattern for the rest.
4. **Area by area**, side by side: bring back an area's checks and follow-ups over SQL, fold each with the code that changes the rows, and delete its Go maps. An area is done when its tests are green.
5. **Then `/__control`**, snapshots, and the end of `/_twin/events`.

## Who does it

**One orchestrator, which is also the tech lead, and up to four subagents at once, on Opus 5.6. Never Sonnet.** At the end two on Fable, to [review and to look for more](../tasks/ready/415-one-state-review.md). (Jack, 2026-12-30.)

- **A subagent has one card, a branch and a worktree of its own**, made from `one-state`. The orchestrator reads its diff, merges it into `one-state` and moves the card to `done/` with its Outcome.
- **The orchestrator keeps the design whole**: it reviews for simplicity first, settles questions between areas, and changes the cards that a finding makes wrong. It asks Jack only what this file can't answer: an expected answer that would change, or 396's stop.
- **Four big cards at once can fill the machine** (8 cores, 31 GB): run an area's tests, not everything.

## Working on a card

- **An API's answers stay as they are.** A test that expects one is right until shown otherwise: if you think an expectation must change, say so in the Outcome and leave the test red.
- **Tests of the log itself go** with what they test: replay, rebuilds, scheduling, saved logs, two copies agreeing.
- **Run your area's tests**, not `verify`. Red elsewhere isn't yours.
- **Delete rather than adapt.** No bridge between old and new beyond what gets your card done, and no abstraction without a use.
- **Run tools with `nix develop <main's worktree> -c …`** from your own: plain `nix develop` copies a dirty worktree into `/nix/store` every time, 210 MB each, and filled the disk.
- **Speed comes later** (Jack, 2026-12-30): up to about twice as slow for a while is fine. Mend a query that scans, as one made the prototype's load 20 times slower, and tune nothing else. Add what is slow, by how much and your best idea to [416's list](../tasks/done/416-speed.md#slow-for-now).
- **Every wait has an end**: a loop until something answers needs a limit, or a dead server holds up the card for hours.
- **The prototype**: `git diff main...spike/one-state-npm`. Copy what is good; it was never reviewed.
- **Out of scope**: the mutation gate, read traces and the agreement suite's shards, but that they work at the end; the systems' tables of what runs after what; other renames; publishing on npm.
