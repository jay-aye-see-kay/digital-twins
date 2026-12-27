# 351: What the review of the Buildkite and npm twins found

Depends on: 344, 345, 348

## Goal

No address that a program follows leads out of a twin, a saved world goes on at the time it was saved, and what neither twin knows it says.

## Context

[The review](../ideas/buildkite-npm-review-2026-12-27.md), its eight findings, each with a reproduction. 1 has to be in v0.0.9.

## Done when

- [x] 1: a job's `unblock_url` is the twin's own endpoint, as the page's sentence has it, the page's example noted. In every twin, each address in an answer or a webhook that a program would call is the twin's; those a person opens are the service's. A test over what is served holds it.
- [x] 2: a saved log says where the clock stood, in all three twins, so that a load goes on from there; one without it loads as before; the same bytes come out again. If it can't be done simply, the reason is in the Outcome and the docs and README say what to pass.
- [x] 3: a walk by cursor over a build's jobs meets each job once, those uploaded meanwhile too, or the design's sentence is right.
- [x] 4, 5, 7, 8: refused by name, or answered as a page says.
- [x] 6: the example world has no build that never ends on the default clock.
- [x] The docs and `docs/releases/v0.0.9.md` say what changed. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**1, by itself in the first commit.** `unblock_url` is `…/pipelines/{slug}/builds/{n}/jobs/{id}/unblock` at the origin of `log_url`, over REST and in webhooks (believed, K71: the page's sentence against its own example). `TestAddressesStayOnTheTwin` holds the rule in all three twins: GitHub's and Buildkite's walk what is served, webhooks' bodies included, from address to address (`controltest.Addresses`), and fail on one that leads out from a member that isn't listed with why. npm's had one, and sends no webhooks. What may lead out: pages, pictures, what a customer wrote, and in `github-twin` git's own addresses (`clone_url`), by the older decision in `docs/git.md`, and `diff_url` and `patch_url`, which are the website's.

**2. A saved log says where its clock stood**, by one line, in every twin: `clock_stood`, `seq` 0, where its time is among the others.

- **Between what happened and what is scheduled**, and so not only when the clock is past the last event: with anything scheduled, a load without the line would run it. It is left out if the last line has that very time, so a seed that is loaded saves to the same bytes.
- **Read by `command.SeedEnd` alone.** `Load` is given a clock, and checks that there is one line, in its place. `-clock-start` beats it, a wall clock ignores it, and `Join` leaves it out of a base.
- **A wall clock's log has it too**, for a load on `-clock step`: so two saves of one at different seconds differ in it.
- **`POST /_twin/events` refuses it by name**, a 400. `jq` finds `actor`, `type` and `payload` in it as in any line. What it breaks is `tail -1 | jq .seq`: the notes say to ask `/_twin/status`.
- **A broken twin's log has none**: time may be what broke it, and the next twin would break as it starts.
- `Log.Save` is as it was; only what a twin serves has the line. A story can say where its twin begins (`Line.Stand`).

**3.** The jobs list is in the order the jobs were made in (believed, K72), so a walk meets each once. By their number and not their row, which SQLite may use again after an upload that replaces.

**4.** Over the API a pipeline with a build that is scheduled, running, failing or cancelling isn't deleted: a 501 that names the build (K73). A blocked one is over, as Buildkite's pages count it, and couldn't be cancelled. A seed or a harness can still say `pipeline_deleted`.

**5.** Every `PUT` and `POST` whose page has no body, not the two alone, holds one to `x.body` (K74): 400, or a 501 by the field's name. A `DELETE`'s isn't looked at.

**6.** The example world goes on past where its twin begins: on 1 July the three builds under way are cancelled and their agents stop. On the real time that has happened. It is the first use of `Stand`. No ID moved. The other way, the twin ending a cancelled job itself, would go against `docs/buildkite.md`: no page gives its status. So a world of somebody's own whose agent never reports still has a build `canceling` for good.

**7.** `env` with an empty name or a `=` in one, and `meta_data` with an empty key, are a 501 by name, in an event too (K75). **8.** So is a list of packages with an empty name (Q45).

**Assertions changed**: a block's `unblock_url`; the pages of a build's jobs with an upload between them (which had the loss written down as right), and the order of the jobs an upload replaced; `"":null` for an empty name; two tests that deleted a pipeline with builds under way; and where a saved log is compared with one of another time, or counted by lines, the clock's line is left out or counted.

**Evidence**: no recording changed. The card doesn't change what the agreement suite selects, samples or skips: `bump_test.go` reads the last event's number from `/_twin/status`.
