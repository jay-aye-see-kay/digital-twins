# 361: Releases: generated notes

Depends on: 357

## Goal

`repos/generate-release-notes` and `generate_release_notes` on a create write a release's notes from the repository's merged pull requests, as GitHub's do.

## Context

Card 357 refused both by name, as GitHub's pages show the notes by example only. The main session asked for them (2026-12-27): `gh release create --generate-notes` and the Actions agent's end-to-end example want them. The layout is taken from public repositories' releases, which is observed and no recording.

## In scope

- The text: the pull requests since the previous tag, the new contributors, the link to the comparison, the name.
- `previous_tag_name`, `target_commitish`, `configuration_file_path` and `.github/release.yml` with every option of GitHub's page.
- What the pages and what was seen don't settle is refused by name.

## Out of scope

GraphQL, which has none.

## Done when

- [x] The notes of the base world's repository are as a public repository's are laid out, for a first release, the next, a named range and a configuration.
- [x] A release created with `generate_release_notes` has them.
- [x] The domain doc says each rule and whether it is documented, observed or believed.
- [x] `mise run verify` passes.

## Outcome

**Built.** `repos/generate-release-notes`, and `generate_release_notes` on `repos/create-release`, in both versions. The rules, and which is documented, observed and believed: [generated notes](../../docs/domain-releases.md#generated-notes). In code: `internal/github/releasenotes` (the text and the configuration file), `service_release_notes.go` (what goes in it), `prproj.Reader.MergedPulls`.

**The layout is observed, not captured**: the notes that `actions/checkout` and `actions/setup-node` keep as generated, read through GitHub's public API on 2026-12-27, with `cli/cli`'s releases for the node IDs and `created_at`. GitHub's pages give only what the notes contain, and the description's example isn't one.

**Decisions**

- **The previous tag, when none is named**, is that of the published release with the latest `created_at` whose commit this release's has in its history. GitHub says only "auto" (RL21). **For Jack**: this is the least documented rule here.
- **The pull requests** are those whose merge commit is in the range, in the order they were merged.
- **A create records the notes as its `name` and `body`**, as if the client had asked for them and sent them, which is what gh does with `--notes-start-tag`. The event doesn't say that they were generated.
- **A POST that appends nothing** has `none` for its events in the operations table (`optable.NoEvents`), and is listed in `fidelity.ComputingWrites`: the table had no way to say so.
- **A bot is no new contributor**, and one whose pull request is excluded isn't either (believed).

**Refused by name**: a configuration file with an option GitHub's page doesn't have or a category without its title or labels, a `previous_tag_name` that is no tag, a `configuration_file_path` that names no file, notes without a tag, and finding the previous tag in a repository with more than 100 releases.

**Assertions changed.** `TestCreateRelease` no longer expects a 501 of generated notes. Milestone 10 has 13 operations in and none later.

**The agreement suite**: one more operation listed as unmatched (GraphQL writes no notes). No mutants were run.

**Seen on the way**: `TestRunnerStopsACancelledJob` (`internal/server`, the Actions agent's) failed once in a verify while the machine was out of memory, and passed in the next run without a change.

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed. Network: `docs.github.com`, `api.github.com` (public releases, no credential) and gh's source.
