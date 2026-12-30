# 204: Images in the story builder

Depends on: 201.

In parallel with: 203.

## Goal

Images in the story builder, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`Package(…).Image`, `.Index`, `.Tag`; a story, `packages`, with an organisation's private, inherited and public images and a user's. The base world doesn't change, so no ID moves. Card 203's verbs (`Grant`, `Public`) are added by whichever of the two lands second.

## Out of scope

What the design gives to another card.

## Done when

- [x] The story is generated, checked for staleness as the others are, and in [base world](../../docs/base-world.md).
- [x] New concurrent code is run once with `-race`, scoped by `-run`. There is none.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

The story builder pushes container images, and the `packages` story has one of each kind. The verbs are in [packages](../../docs/packages.md#in-a-story), the story in [base world](../../docs/base-world.md#packages).

- `w.Package("acme/web")` and `w.Repo("acme/api").Package("web")` (`acme/api/web`, labelled with its source) take `.Image(tag, parts…)`, `.Index(tag, images…)` and `.Tag(tag, image)`. A part is `File`, `Label` or `Platform`.
- The images are made by a new package, `pkgdomain/pkgimage`. `pkgtest` keeps its functions and makes its images with it, so its configs now have a date and diff IDs, and two images with different layers no longer share a config.
- Digests are literals in `TestImageDigestsNeverChange` and `TestPackagesStory`. Every blob of the story is inline. The base world didn't change.

**What the story needs from 203.** Everything in it is private, and pushed by its owner, as only an owner may push so far. Told at the story's end, so no ID moves:

| Package | Add |
| --- | --- |
| `acme/cli` | `Public()`: the public one, pulled with no credential |
| `acme/signer` | Stays private. `Grant("dana", "read")`: a member with nothing else, beside alice, who has none |
| `acme/depot/server` | No event, if 203 turns inheriting on for a package linked as it is first published. alice and bob then write, and dana, mia and tom read, through `acme/depot`; erin, dave and frank can't |
| `frank/shell` | Stays private. `Grant("alice", "read")`, if a user's package with a grant is wanted |
| a new one, such as `acme/handbook` | `internal`: none of the four should be it |

`Public` and `Grant` go on `story.Package`. `TestPackagesStory` reads as each package's owner alone, so 203 can't break it. The access sentence under the table in base world then needs its rewrite.

**Where the design was silent**

- `Package("web")` on a repository is `<repo>/web` with a source label. A name such as `acme/cli` needed a way in of its own, `World.Package`.
- `Tag` is the same manifest pushed again: no event tags one that is there, as the registry has no such request.
- The builder has no blob store, so a file and its tar's headers have to fit in 64 KiB. A larger one fails the story.
- An index from the builder has no annotations, so it has no description or licence of its own.

`mise run verify` passes (on a second run: `TestAnonymousCache`, a known flake, failed the first), and fidelity has 0 unexplained. What the agreement suite selects, samples or skips didn't change.
