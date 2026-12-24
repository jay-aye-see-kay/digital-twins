# Test time after the webhook and merge queue cards

Measured on 2026-12-24 on the 10-core laptop, each package alone with `mise run t -- -count=1` (2 cores a binary), with other agents' work on the machine (load average 3 to 6; it was 30 an hour before, when cards reported two to three times these numbers).

| Package                      | Wall  | CPU (user + sys) | Where it goes                                             |
| ---------------------------- | ----- | ---------------- | --------------------------------------------------------- |
| `internal/projection/prproj` | 116 s | 169 s            | `TestIncrementalAndRebuildAgree` alone was 74 s            |
| `internal/server`            | 211 s | 473 s            | 310 tests; half the CPU is `twin.New` loading a seed       |
| `internal/github/rest`       | 91 s  | 145 s            | 494 tests, none over 7 s                                   |

Taken: the rebuild oracle of the two projection packages made every table twice per event, and its two clocks ran one after the other (`prproj` to 83 s); the events feed rendered every event of a loaded log, however old (4.5% of `internal/server`'s CPU, all of it the base world's events of months before). The second is by the profile's share: the package's run after it was at a load average of 70 and says nothing.

What a CPU profile of `internal/server` shows is left (394 s sampled):

- **Loading the seed is 50%** (`twin.follow`): the projection's ticks 39%, of which `orgproj.runPermissions` 13% ([incremental-permissions](incremental-permissions.md)); the webhook catalogue's rules over every seed event 10%; the schema 6% (25 ms a world). Card 239's idea stands and is now the one large saving: a world copied from a built one (SQLite's serialised image, the log's state, the outbox and the feed), for the tests that start from the base world or `app-reviewer` and then write. Most of `internal/server`'s 310 tests do.
- **Checking each payload against its schema is 5%** (`webhooktest.checked.Render`), half of it for the seed's deliveries, which every test of the `app-reviewer` story renders and checks again. The bodies differ between tests only by the server's origin, so a memo for the test binary, keyed by the event and the body with the origin taken out, would check each once. `Checked` would need to be told the origin.
- **Payloads of the seed's deliveries** are rendered though they are `past` and never sent (`Tick.Owe` under `follow`, 7%). They are served by `GET /_twin/webhooks` and the deliveries API, so rendering them when first read would change no answer, but a rendering error would then surface at the read, not at the load: a decision, not a cleanup.
- **`TestReviewerApp`** is 61 s of wall on its own: the whole example twice over, to show the second run leaves the same log, and three more runs of the binary for `TestReviewerAppNeedsItsChecks`. `replays-silently` is 10 to 12 s of each. It is the determinism claim, so it wasn't cut; the second run could be `testing.Short`-skipped in `check`.

In `prproj`, what is left is by design: `TestIncrementalAndRebuildAgree` rebuilds from nothing after every event of its story (quadratic, and the story grows with every card), then `TestLabAgreesWithProjection` (34 s), `TestBaseWorldIncrementalAndRebuildAgree` (19 s) and `TestMergeQueueAgrees` (17 s). Creating the schema is still about a fifth of the first: an empty database with the schema kept as an image and copied for each rebuild would take most of that. Rebuilding every tenth event in `check` and every event in `verify` is the other lever, and changes what `check` tests.

`internal/github/rest` has no slow test to fix: its time is 494 small ones, each mostly a world, so it gains from the cheaper world above and nothing else found.
