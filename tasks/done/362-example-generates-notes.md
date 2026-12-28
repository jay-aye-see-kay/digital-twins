# 362: The release example generates its notes

Depends on: 361, 386

## Goal

`examples/release` releases with `gh release create --generate-notes`, as a real workflow would, now that the twin writes the notes.

## Context

Card 386 gave the example `--notes`, as `generate_release_notes` was refused by name then. Card 361 built it.

## Done when

- [x] The example's workflow, the README's section and `docs/actions-runner.md` say `--generate-notes`.
- [x] `TestTagPushReleases` and `TestREADMERelease` check the notes that the release has.
- [x] `mise run verify` passes.

## Outcome

**Changed**: `examples/release/release.yml` runs `gh release create "$GITHUB_REF_NAME" dist/* --title … --generate-notes`. gh sends `generate_release_notes: true` with the draft that it makes while it uploads, and publishes it: nothing of that path was refused, and the twin needed no change.

**The tests ask more**: `TestREADMERelease` prints the release's `body` and holds it to the whole text, which names `acme/ops`'s one merged pull request, its author as a new contributor, and the link to the commits. `TestTagPushReleases` checks the title that was given and that the notes end with the link. The README's `jq` shows `body`.

**The agreement suite**: nothing changed. No mutants were run.

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed.
