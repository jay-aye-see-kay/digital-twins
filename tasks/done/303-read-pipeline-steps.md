# 303: Buildkite: reading a pipeline's steps

Depends on: 298

## Goal and scope

A strict, pure reader of a pipeline's steps from YAML or JSON: `command`, `wait`, `block`, `input` and the attributes slice 1 lists, with a reason by name for anything else. What only an agent reads is on a list, and kept.

## Context

Card K4 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A corpus of pipelines written for the test after the documentation's examples reads or gives a reason.
- [x] No key is dropped without being on the list.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

`steps.Read` in `internal/buildkite/steps` reads a pipeline from YAML or JSON, whole, or gives every reason it can't, each by name. It is described in [reading steps](../../docs/buildkite.md#reading-steps): what becomes of each attribute, whose each refusal is, and YAML's traps. Nothing calls it yet.

**Tests**

- A corpus written after the pages' examples (`testdata/reads`), with what each reads as; each is read again as the JSON of itself.
- A key nobody knows, put in every map of the corpus in turn, is refused where it stands. Every attribute of the list, by each of its names, shows in the result, is kept, or is refused.
- A table of refusals that has to have every reason; the two tables of the design doc against the code; ambiguous values, merges, aliases that explode; and a fuzz test, run once for 90 s with nothing found.
- **Once, by hand**: the 621 examples in the whole documentation that look like a pipeline, at the pinned commit. 449 are read. The others were refused for `if`, `branches`, `notify` and the rest that waits, for `if_changed`, for being GitHub's workflow steps or an API's answer, and three for what no table has: `metadata` on a step, `adjustments` outside a `matrix` and a key with braces. No example has a value that YAML's readers disagree on. The examples aren't copied here.

**Decisions**, all in the design doc

- **A refusal is Buildkite's only where a page says that it refuses the thing, or that it can't be**; any other is the twin's, so a guess never looks like a 422 of Buildkite's. Its words are known for three.
- **Every reason is given at once, Buildkite's first.** They are values and not an `error`, since a caller needs the name, the place and the words apart.
- **Anchors, aliases and merges are read.** The design refused them; the pages show them as ordinary use. The limit on what aliases make is the twin's number.
- **An ambiguous plain value is refused everywhere**, in `env` and `plugins` too.
- **`allowed_teams` waits** with who may do what, and `if_changed` is Buildkite's refusal, not a slice's.
- **`go-faster/yaml`**, in `go.mod` already, for its nodes alone. No new dependency.

**For later cards**

- K5: `refusals[0].Reason.Whose()` says 422 or 501. The defaults of the top level (`agents`, `priority`) are to be applied there, and K27 is open for `agents`. `DependsOn` is nil for a step that doesn't say, and empty for one that depends on nothing. A dependency on a step that doesn't exist isn't the reader's: it fails the build. Whether a pipeline that can't be read is refused when it is made, too, is K3's (clusters, queues and pipelines) to decide.
- K6: a key taken by a step already in the build is for the caller, with `steps.KeyTakenMessage`; so are the quotas of jobs and uploads. Store an upload as its JSON and read it again, not the Go types. `env` is kept as written, a null or a number in it included, and `plugin` under that name, not as `plugins`. A top-level key such as `common` is refused in JSON, which has no anchors: if a real agent sends those along, that has to be allowed.
- K8: a field's default is a list, and a block's `blocked_state` is empty when it wasn't said.
- Card 302 edits the same doc. Its K23 to K25 and B56 to B59 were seen, and this card's numbers start after them.

**Open**: K26 to K28 are new. What is least sure is how the control plane reads a `configuration`, which is why the ambiguous is refused.

`docs/releases/v0.0.9.md` is unchanged: no event, seed or saved log is touched. Nothing the agreement suite selects, samples or skips changed, and no mutants were run.

**Network.** One anonymous clone of `github.com/buildkite/docs`, at the pinned commit. No API, account or token.

`mise run verify` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.
