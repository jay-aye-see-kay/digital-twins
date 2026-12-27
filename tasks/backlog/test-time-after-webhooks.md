# Test time after the webhook and merge queue cards

Measured on 2026-12-24 on the 10-core laptop, each package alone with `mise run t -- -count=1` (2 cores a binary), with other agents' work on the machine (load average 3 to 6; it was 30 an hour before, when cards reported two to three times these numbers).

| Package | Wall | CPU (user + sys) | Where it goes |
| --- | --- | --- | --- |
| `internal/projection/prproj` | 116 s | 169 s | `TestIncrementalAndRebuildAgree` alone was 74 s |
| `internal/server` | 211 s | 473 s | 310 tests; half the CPU is `twin.New` loading a seed |
| `internal/github/rest` | 91 s | 145 s | 494 tests, none over 7 s |

Taken: the rebuild oracle of the two projection packages made every table twice per event, and its two clocks ran one after the other (`prproj` to 83 s); the events feed rendered every event of a loaded log, however old (4.5% of `internal/server`'s CPU, all of it the base world's events of months before). The second is by the profile's share: the package's run after it was at a load average of 70 and says nothing.

## The copied world, and after it

Taken on 2026-12-24, from the profile below:

- **A world copied from a built one.** `twin.Image` is a twin's saved log and SQLite's serialisation of its projection, and `twin.Config.From` starts a twin from one: the log is loaded as ever (about 1% of the package's CPU), the projection starts as the image has it, and only the events after the image's are ticked. With a seed of its own the twin must begin with the image's events, checked line by line as the log saves them, so one image of the base world serves every story that begins with it, webhooks and the events feed included: an outbox makes nothing of events before the first webhook, nor a feed of events before its window, and `From` refuses an image whose events aren't such. `twintest.SeededOn` keeps one image a base for the test binary, and the fixtures of `internal/server`, `internal/github/rest` and `internal/github/graphql` build their worlds through it.
- **The schema-check memo.** `webhooktest.Checked` remembers the payloads with nothing wrong, by name, body and whether an installation sent them, with the server's port taken out (`webhooktest.At`). The seed's deliveries are then validated once a binary; a test's own payloads are its own, and are validated as before.
- **A rebuild from the empty image** in `internal/projection`: `Rebuild` made every table again each time, a fifth of `TestIncrementalAndRebuildAgree`, and now copies the image of the empty database its first rebuild made.

Each package alone, `mise run t -- -count=1`, before and after within the same hour, with a mutation run on the machine throughout (load average 50 to 110 on 10 cores), so the wall times are two to three times a quiet machine's and the CPU seconds are the ones to compare:

| Package                      | Wall before | Wall after | CPU before (user + sys) | CPU after  |
| ---------------------------- | ----------- | ---------- | ----------------------- | ---------- |
| `internal/server`            | 434 s       | 160 s      | 428 + 97 s              | 194 + 92 s |
| `internal/github/rest`       | 166 s       | 22 s       | 162 + 6 s               | 26 + 2 s   |
| `internal/github/graphql`    | 123 s       | 22 s       | 130 + 3 s               | 27 + 2 s   |
| `internal/projection/prproj` | 185 s       | 153 s      | 219 + 6 s               | 170 + 4 s  |

What is left in `internal/server`, by a profile taken before the images were keyed by their base alone (204 s sampled; the run after it spent 36 CPU seconds less, in loads):

- **Its system time hasn't moved**: 92 s, a third of what the package now costs, and no part of any profile share above. It is the tests' servers and clients over loopback and the `git` processes behind clones and pushes. Nobody has looked at where it goes.
- **Loading is still the largest share** (`twin.New` 35% then): the first twin of each base, the twins an image can't serve, and the ticks of each story's own events. The twins an image can't serve are those with a blob store or a wall clock; a seed that doesn't begin with the base world is its own base (the small `seed` of `server_test.go`), and the lab's, which one test loads, is built as before. The projection's ticks were 32%, of which `orgproj.runPermissions` 9% ([incremental-permissions](incremental-permissions.md)).
- **Payloads of the seed's deliveries** are still rendered though they are `past` (`Tick.Owe`, 9%, now the story's own events and each test's writes). Rendering them when first read is still a decision, not a cleanup: a rendering error would surface at the read, not at the load, and a payload nobody reads would never be checked against its schema.
- **Checking payloads** is 5% (`Validator.Payload`), all of it payloads only one test renders.
- **`TestReviewerApp`** is as it was: the whole example twice over, and three more runs of the binary. The second run could be `testing.Short`-skipped in `check`.

One difference between a twin from an image and a load is left, and is written on `twin.Image`: the events feed runs the webhook catalogue's rules for every event it is shown, so a seed that a load refuses because a rule fails on one of the image's events loads from the image. An image is made of a world that loads, so no test meets it.

## The system time, looked at

Taken on 2026-12-24: the fixtures of `internal/github/gitserve` and the story twins of `internal/world` build their worlds through `twintest.SeededOn` too. Each alone with `mise run t -- -count=1`, at a load average of 20 to 110, so by CPU: `gitserve` 51 + 52 s (user + sys) to 44 + 50 s, `world` 17.7 + 2.0 s to 12.9 + 1.7 s.

Where `internal/server`'s system time goes, measured the same night (the test binary run directly, `-test.cpu 2`: 105 s of wall, 171 + 82 s; `ps` sampling the test process apart from its children on a second run of 180 + 91 s):

- **About 40 s is `git`**, with 45 s of user time beside it: the test process's own time was 132 + 49 s, the rest its children's. A shim on `PATH` counted 1,718 `git` commands, before the processes each starts of its own (`remote-https`, `receive-pack`, `upload-pack`, hooks): 687 `http-backend`, 305 `cat-file`, 147 `push`, 96 `rev-parse`, 94 `commit`, 88 `add`, 86 `merge-base`, 43 `clone`. Real git is the design. The one count that is the twin's own choice is in `gitserve/push.go`'s `fastForwards`: three processes for a ref a push moves, `merge-base --is-ancestor` and then `cat-file -t` of each end (159 of those), where one `cat-file --batch-check` would say both types. That is a change to how a push is judged, so a card's, not a cleanup's.
- **About 30 s is two cores, not work.** The same binary with `-test.cpu 1 -test.parallel 2` spent 153 + 58 s, 27 s less user and 33 s less system time for the same tests, in twice the wall (210 s, at a higher load). One subtest of `prproj`'s rebuild oracle, which is one goroutine's work, shows it alone: 24.1 + 0.2 s on one core, 26.1 + 2.9 s on two. The second core's thread spins looking for work each time a goroutine is made or woken, and `database/sql` makes one for every query inside a transaction (`Rows.initContextClose`, as a `Tx` always has a context that can be cancelled), which is every query of a tick. What would remove it is the projection running a tick on a connection of its own with `BEGIN` and `COMMIT` as statements, so that no query has a context to watch: an engine change, to be measured on its own. Running each binary on one core and more packages at once is the other lever, and is the trade [how the checks run](../../docs/tools-and-shipping.md#how-the-checks-run) measured; it would want measuring again on a quiet machine.
- **The tests' own servers and clients over loopback** are what is left, 15 to 20 s. A test alone spends a tenth of its time in the system (`TestPullRequestWebhooks`: 2.2 + 0.2 s of its own).

CPU profiles of these binaries on macOS are not to be trusted for this: on two cores one put 84% of `prproj`'s oracle in `runtime.usleep` (the spinning thread), and on one core 27% in `runtime.madvise`, in a run that spent 0.2 s in the system. The shares above are from `time` and `ps`.

`TestWebhookTimesOut` failed once in these runs (HTTP 408 from the wait, at a load average over 10) and passed alone and in the two runs after: it is a wall-clock test, and the machine was busy.

In `prproj`, the one-core profile of the oracle, read with that warning, has nothing of the test's own to take: most of it is `Rebuild`'s ticks (58% of the samples), the rest the incremental ticks and the dumps. Inside a tick, preparing statements is 8% (each rebuild is a new database, so every statement is prepared again), and `runMergeQueues`, `runEffectiveRules` and `loadStore`, which run on every event whatever its type, are 7% each: the systems' own cost, and [incremental-permissions](incremental-permissions.md)'s question asked of three more.

Not done, and why:

- `internal/github/agreement`'s harness builds its twins as before: what its suite runs is the mutation gate's, and a card that changes it says so.
- `internal/fidelity` builds its twins as before, in `replay.go`, which isn't a test's fixture. The registries' twins have a blob store, which an image can't serve (`npm` 43 + 14 s and `container` 25 + 3 s, most of it `npm` and the registry clients). `internal/world`'s `newTwin` and `packagesTwin` are one seed each for a handful of tests.
- An image of a story with a webhook (`app-reviewer`, which most of `internal/server`'s webhook tests start from) would need the outbox's deliveries, which are rendered for one origin and one hook URL, both a test's own ports. The story is 9 events past the base world, so there is little left to take.

In `prproj`, what is left is by design: `TestIncrementalAndRebuildAgree` rebuilds from nothing after every event of its story (quadratic, and the story grows with every card), then `TestLabAgreesWithProjection`, `TestBaseWorldIncrementalAndRebuildAgree` and `TestMergeQueueAgrees`. Rebuilding every tenth event in `check` and every event in `verify` is the other lever, and changes what `check` tests.

## The profile this started from

What a CPU profile of `internal/server` showed (394 s sampled), before the above:

- **Loading the seed is 50%** (`twin.follow`): the projection's ticks 39%, of which `orgproj.runPermissions` 13% ([incremental-permissions](incremental-permissions.md)); the webhook catalogue's rules over every seed event 10%; the schema 6% (25 ms a world). Card 239's idea stands and is now the one large saving: a world copied from a built one (SQLite's serialised image, the log's state, the outbox and the feed), for the tests that start from the base world or `app-reviewer` and then write. Most of `internal/server`'s 310 tests do.
- **Checking each payload against its schema is 5%** (`webhooktest.checked.Render`), half of it for the seed's deliveries, which every test of the `app-reviewer` story renders and checks again. The bodies differ between tests only by the server's origin, so a memo for the test binary, keyed by the event and the body with the origin taken out, would check each once. `Checked` would need to be told the origin.
- **Payloads of the seed's deliveries** are rendered though they are `past` and never sent (`Tick.Owe` under `follow`, 7%). They are served by `GET /_twin/webhooks` and the deliveries API, so rendering them when first read would change no answer, but a rendering error would then surface at the read, not at the load: a decision, not a cleanup.
- **`TestReviewerApp`** is 61 s of wall on its own: the whole example twice over, to show the second run leaves the same log, and three more runs of the binary for `TestReviewerAppNeedsItsChecks`. `replays-silently` is 10 to 12 s of each. It is the determinism claim, so it wasn't cut; the second run could be `testing.Short`-skipped in `check`.

## What is left after card 339

Taken on 2026-12-27, by profile, user seconds of a package's binary alone. [Card 339](../done/339-reuse-test-results.md) has what was taken.

- **`internal/projection/prproj`, about 250 s**: 41% is `TestIncrementalAndRebuildAgree`, which rebuilds after every event by design. 8% is the spinning on one lock that modernc's memory allocator has for the process, which its two parallel subtests contend for.
- **The agreement suite**: its harness still builds each twin from its seed. An image would save, and changes what the mutation gate runs.
- **`internal/buildkite/rest/docpages`, 30 s**: `TestMistakesAreSeen` reads the whole description and all the pages again for each mistake. The mistakes that change neither could share one reading.
- **`internal/fidelity`, 96 s**: 40% is normalising the same captures for several tests (`recordingBytes`), a third is the replay.
- **Scheduling, in the product**: `Log.Append` of an event of a later time tries the whole log again on fresh domains (`dryRun`), and a batch does so twice for each event. It was 59% of `internal/fidelity` until the replay stopped doing it. The rehearsal log that a batch keeps could serve both ([finding 10](../ideas/tech-health-2026-12-27.md)).
