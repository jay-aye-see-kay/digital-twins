# 386: A release by a tag, end to end

Depends on: 357, 358, 366

## Goal

The owner's sentence holds, and is shown: a repository is set up so that a pushed tag is released by GitHub Actions, with nothing told by hand and nothing canned.

## Context

"We should be able to set up a repo so it deploys to a release using gha as realistic as possible, no mocking or manual steps." The twin starts the run and [hands the job](../../docs/actions.md#handing-a-job-to-a-runner), [`github-runner`](../../docs/actions-runner.md) runs its steps, and [releases and their assets](../../docs/domain-releases.md) are served.

## In scope

- `examples/release`: a workflow that checks out, builds and releases with `gh release create`.
- The README's section, and a test that runs its commands.
- The same step by step, as a contract example: the real commands, `git` and `gh`, and an App that listens.
- The contract rows of the runner's own tests, which 366 to 369 left out.
- `::add-mask::`, and a blob put once.

## Out of scope

- `on: release` (387). Generated notes, and the release's webhook: the releases' own cards.

## Done when

- [x] A tag pushed with git becomes a release with its assets, by the job's token, and its run succeeds.
- [x] The README's commands do it, and a test runs them as written.

## Outcome

The sentence holds. With `github-twin` on a wall clock and `github-runner` beside it, `git push origin v1.2.0` is all a person does: the twin starts the run of [`examples/release`](../../examples/release/release.yml), the runner checks the tag's commit out with the job's token, builds, and `gh release create` makes the release with its two files, as `github-actions[bot]`, and the run succeeds ([the worked example](../../docs/actions-runner.md#a-worked-example)).

- **`cmd/github-twin:TestTagPushReleases`** is it step by step with the real commands, `git` and `gh`, and an App that hears of the push, the run and its job; **`TestREADMERelease`** runs [the README's commands](../../README.md#with-a-runner-a-release-by-a-tag) as written. `TestREADME` now expects the two twins the section starts.
- **The notes are given**, with `--notes`: the twin refuses `generate_release_notes` by name until the releases' card builds it. The example, the README and the two tests take `--generate-notes` then.
- **The release's webhook** wasn't served when this was verified, so the App isn't asked to have heard it. It is in main since: the next card adds it.
- **Also**: what a step names with `::add-mask::` is hidden in the logs from then on, and a long log is put in the blob store once, not with every report.
- **The contract rows** of this card, of the runner's five tests and of 387 are in 387's commit, as the registry refuses a row whose test isn't there.
- The agreement suite selects what it did.
