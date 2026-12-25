# 277: Drop the per-recording RecordingVersion stamp

Depends on: none

Every recording in `recordings/` carries `RecordingVersion` (`internal/fidelity/recording.go`) in its header, and a card that changes the normaliser bumps the constant and regenerates every recording, so two cards that both touch the normaliser conflict on the constant and on every recording, even when their changes are independent.

The stamp guards against replaying recordings written by an older normaliser. `mise run gen` already rewrites every recording from `captures/` and writes only what changed, and `mise run verify` runs gen first, so a stale recording can't survive verify: the version adds a second, manual guard that conflicts. Drop it (or make it a hash of the normaliser's output for a fixed capture, computed, never hand-bumped), and let a test check that regenerating the recordings changes nothing, as `gen:check` does for the other generators.

Measured by card 240: none of the 150 commits before it touched the constant or a recording. It will matter again in a capture sitting, when several cards change the normaliser at once.

## Done when

- [ ] No constant is bumped by hand when the normaliser changes.
- [ ] A check fails when a recording in `recordings/` isn't what the normaliser makes of its capture today.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Dropped, not replaced.** `RecordingVersion` and the header's `version` field are gone. A recording is fresh when it is, byte for byte, what the normaliser makes of its capture now, and `loadRecording` (the one place the replay, the report and both coverage counts read a recording) now checks exactly that and refuses with `ErrStale`. A hash in the header would have been a second, weaker statement of the same comparison, and would still have changed every file whenever the normaliser did.

**What read the version, and for what.** Only "written by today's normaliser", everywhere:

- `ReadRecording` (`internal/fidelity/recording.go`): refused a header whose version wasn't the constant. The only reader. Through it: `loadRecording` (`Run`, so `mise run fidelity`, `fidelity diff`, `fidelity unsupported` and `TestReplay`; `RecordedCalls`, so `fidelity coverage`; `RecordedGraphQL`, so `fidelity graphql-coverage`), and three tests that read a recording directly (`writes_test.go`, `fidelity_test.go`, `registry_test.go`).
- `Normalise` (`normalise.go`): wrote it.
- Card 280's registry code: `Normalise` stamped the synthetic recording with it like any other, and `ReadRecording` checked it when `registry_test.go` read `testdata/synthetic/registries.jsonl`. The `synthetic` header and its refusal never looked at the version. That file is held to the twin's answers by `TestSyntheticRecording`, which makes it again and compares bytes, so it needed no version either.
- `cmd/fidelity`, `cmd/contracts`, `scripts/`, the capture scripts, `mise.toml`, the release workflow and gate: none reads the header or the constant. The release gate already requires `mise run gen` to leave the tree unchanged.
- Docs: `docs/fidelity.md` named the header field, the constant, and tagged ten normaliser rules "(recording version N)"; a few comments in `internal/fidelity` did the same. AGENTS.md doesn't name it.

**Recordings with no capture to regenerate from: none.** `captures/` is in the repository and every file in `recordings/` has its capture there. The one recording with no capture is card 280's synthetic one, in `testdata/`, guarded by its own test as above. So no recording needs a stamp of its own.

**No promise to anyone.** A release is the binary, LICENSE and README (`scripts/release/build.sh`); recordings aren't shipped, and no upgrade note (`docs/releases/`) or `docs/releasing.md` mentions the header.

**A stale recording was already caught, in the tests only.** `TestRecordingsAreFresh` (`CheckRecordings`, since before this card) regenerates every replayed scenario's recording in memory and compares bytes; it runs under `-short`, so in `mise run check` as well as `verify`. What the version added was the same refusal for `go run ./cmd/fidelity report` (`mise run fidelity`) and the coverage commands run on their own. Moving the byte comparison into `loadRecording` keeps that, and makes it stronger: the version caught a stale recording only if someone had remembered to bump it. `TestRecordingsAreFresh` stays, as it names every stale recording at once. New: `TestStaleRecordingIsRefused` (a fresh recording loads; one with a step changed is `ErrStale`; one with the old header's `version` is `ErrRecording`) and `TestRecordingsBelongToScenarios` (no file in `recordings/` that isn't a scenario's).

**The recordings.** The generator (`go run ./cmd/fidelity record`) rewrote the 42 replayed scenarios' recordings, one line each: the header lost `,"version":14`. Checked per file against `HEAD`: every line after the first is byte-identical (`cmp` of `tail -n +2`), the line count is the same, and the old header with `,"version":14}` replaced by `}` is the new header. `git diff --numstat -- recordings` is `1 1` for each of the 42. `testdata/synthetic/registries.jsonl` (not evidence) lost the same field, written by its test with `SYNTHETIC=write`.

**Found: `recordings/org-lifecycle.jsonl` is a leftover.** Its scenario has had a `Skip` since card 049 (to be recaptured, which needs admin), `Record` doesn't write a skipped scenario's recording, and nothing reads one, so the file still says `"version":10` and is what a normaliser four versions back made of its capture. It was unreadable before (wrong version) and is unreadable now (unknown field), and this card didn't touch it: regenerating it would change its steps, and deleting it isn't a header change. Card 049's recapture replaces it; until then it could simply be deleted, the human's call. `docs/fidelity.md` says a skipped scenario's recording is left as last written and never read.

**Docs.** `docs/fidelity.md`: the header's fields, how a stale recording is caught, and the "(recording version N)" tags removed from the normaliser's rules (the rules stay).

The card doesn't change what the agreement suite selects, samples or skips.

`mise run verify` passes. `mise run fidelity`: 96.3% of 562,699 values, 0 unexplained, and the whole report is the same text before and after (`diff` empty); no recording's steps moved.
