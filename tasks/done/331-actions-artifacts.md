# 331: Actions: artifacts

Depends on: 305, 317, 321

## Goal and scope

The five operations, expiry on the clock, an upload through the control plane.

## Context

Card 17 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A run's and a repository's lists are of the artifacts jobs left, newest first, with `name`, `direction` (a run's) and pages; one is read by its ID; each has its digest, size, times and `workflow_run`. The always empty list of card 305 is gone.
- [x] A harness gives one in one call: in a job's report by its files or as a zip, by digest for a large one, and `POST /_twin/actions/artifacts` with the zip as its body. What isn't an artifact (a name twice in an attempt, what isn't a zip, too many days) is refused before anything is recorded.
- [x] A download is a 302 to a link that needs no credential and ends after a minute on the twin's clock, answered while the twin is unlocked; the bytes have the digest the API says, before and after a replay.
- [x] After its retention days on the clock an artifact is listed as expired and its download is a 410. Deleted, or with its run deleted, it is a 404.
- [x] A re-run keeps the artifacts of the attempts before, and may leave one of the same name.
- [x] Who may list, read, download and delete is tested for people, scopes, Apps and nobody.
- [x] `gh run download` and `gh run view` work against the twin, and a test reads test reports from artifacts as an analytics backend does.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `list-artifacts-for-repo`, `list-workflow-run-artifacts`, `get-artifact`, `download-artifact` and `delete-artifact`, in both versions, in place of the always empty list of card 305. The rules, and how sure each is: [artifacts](../../docs/actions.md#artifacts). In code: `events_actions_artifact.go` in `prdomain`, `actions_artifacts.go` in `prproj`, `internal/github/artifact` (the links), `internal/server/artifacts.go` and `control_artifact.go`. Contracts: "Read test reports from a run's artifacts" and "Download artifacts with gh".

**A harness gives one in one call**: `artifacts` in the report that it makes anyway, with `files` as texts, for a test report; `POST /_twin/actions/artifacts` with any zip as its body; or a blob's digest in the report, which for a large zip takes the `PUT` before it. The control plane's request appends the same event, a report with nothing else in it.

**Decisions**

- **One cause, not two**: an artifact is told in `check_run_updated` alone. Its ID is a child of that event, always, so that a list by ID is a list by time.
- **The twin makes the archive of `files`**, uncompressed and dated 1980, so that the same files have one digest in every Go version. A test holds one as a literal. The sizes are in front of the files, as Java's stream reader refuses a stored file without.
- **What a zip is, is checked as it is told** (`blob.Source` has a `File` for it, which reads its list of files and no more), so that no download gives something that can't be opened.
- **An attempt's names are its own.** A re-run keeps what was left and may leave the same names. gh takes the first of each name in GitHub's list, which only makes sense if there can be two and the newest comes first.
- **A download takes a credential**, and `repo` of a classic token for a public repository too: that operation's page lacks both of the sentences that the reads' pages have. The 401, the 403 and the 410's words are remembered (A59).
- **More than 90 `retention_days` is refused**: the limit is a setting, whose four operations are of the settings' cards.
- **The lists answer though a run couldn't be started** from its file (card 324), where the lists of runs are refused: such a run has no job yet, so it has left nothing.
- **The base world's two `build` jobs leave a JUnit report** each (`world.TestReport`). No ID moved.

**Pages.** Read: the REST page of artifacts, the four on using them, the limits, the two on retention; gh's `download.go`, `http.go`, `artifacts.go` and `view.go`. The page of `actions/upload-artifact` is on github.com, not among the pages allowed, so what is only there (which characters a name can't have) is labelled remembered, and its limit of artifacts a job isn't enforced.

**Nothing saved stops loading**, so `v0.0.9.md` has no new entry.

**Assertions changed.** `TestActionsArtifacts` said that every run has none, and now has the lists. No other of an answer: `future_test.go` (`prproj`) lets `expires_at` be later than its event, `roundtrip_test.go` lists two fields whose empty value means absent, and `milestones-scope.md` counts four more operations in milestone 9.

**For later cards**

- **Settings**: `get-` and `set-artifact-and-log-retention-settings-…` would change `MaxRetentionDays`, for a repository and what is made after. The logs' 90 days are the same setting.
- **Runner rules** for Actions: an outcome wants `artifacts` beside its log.
- **Deleting after 90 days** ([backlog](../backlog/checks-retention.md)): an expired artifact goes with its run then.
- **`actions/upload-artifact` itself** can't run against the twin: it speaks to a service that nothing documents.
- `linkServer` in `internal/server/logs.go` answers any link that is followed without a credential; a third kind gives it an `answer`.
- A58 to A60 are new, with a step in [the capture](../backlog/capture-actions.md).

**The agreement suite**: nothing it selects, samples or skips changed. The four reads are listed as unmatched, since GraphQL has no artifacts; one write test and one bump case are new. No mutants were run.

**Least sure of**: what a list has after a re-run, and whether two attempts can have one name (A58); a download without a credential or without `repo` (A59); that the size is the archive's.

**Checked**, with card 324 merged: `mise run verify`, `gen:check` and `contracts` (243 of 243) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on the downloads, the control plane's request and the blob store. Network: `docs.github.com` and gh's source alone.
