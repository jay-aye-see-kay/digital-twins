# 395: GitHub's twin runs on the engine, unchecked

Depends on: 394

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

`github-twin` builds, loads the example world and answers reads on the new engine. Writes are taken without their domain's checks.

## Context

The applies and systems of `orgproj`, `prproj` and `pkgproj` already write every row. The checks, `Follow` and `Wake` of `orgdomain`, `prdomain` and `pkgdomain` read Go maps, and come back in 396 and 398 to 406.

## In scope

- The modules on `Do`. The domains' old code stays in the tree, as what the areas port and delete, but nothing calls it to decide a write.
- The story builder and example worlds write to the engine, and the tests' twins start from its images.
- The fidelity replay feeds its story as the clock gets there, and never dates ahead (`World.Feed` does so for some scenarios already). The agreement suite asks for its cast another way than `GET /_twin/events`.
- Webhooks and the events feed on the engine's before and after.
- Tests that need the log to exist: deleted, or moved to the engine.

- The twin's own lines in the worlds (a run started, a merge by auto-merge) stay for now, as nothing follows here. The card that brings a follow-up back takes its lines out.
- A new repository's creation takes time, for which a step clock waited (`TakesUntil`): the handler moves the clock after its write, still holding the twin, by the smallest addition to `Held`.

## Out of scope

- Any check, follow-up or deadline of GitHub's.
- Making a test of a refusal green.

## Done when

- [ ] The binary serves the example world, and the tests of reads are green.
- [ ] The Outcome lists the red tests by area of 398 to 406, so each area knows what is its own.
