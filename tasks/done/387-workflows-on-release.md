# 387: Workflows on a release

Depends on: 357, 386

## Goal

A workflow `on: release` runs for what is done to a release, as the page says, and a release that a job makes with its own token starts none.

## Context

[The other events](../../docs/actions.md#other-events) left `release` out, as the twin had no releases. It has them now ([releases](../../docs/domain-releases.md)).

## In scope

- The activity types of `release`, from the release's events, at the release's commit as its tag.
- A job's token: allowed to release with `contents: write`, refused without, and starting no run.

## Out of scope

- `unpublished`, which the releases refuse. The release's webhook.

## Done when

- [x] A person's release starts a run for each activity, a draft none, and a job's none.
- [x] What isn't documented is refused by name.

## Outcome

A workflow `on: release` runs for what is done to a release ([the rule](../../docs/actions.md#releases), `actions_triggers_release.go`): by the activity types of the page, at the release's commit, with its tag as `github.ref`, a draft starting none.

- **A job's own release starts none**, as documented, and a person's does: `TestReleasesAndWorkflows`, where a job releases over REST with `contents: write`, uploads a file, and is refused with `read`.
- **Believed**: that each activity of one event is a run of its own; that the workflow file is the release's commit's; the run's title, the tag (A78, A79, new).
- **Refused by name**: a release edited into a pre-release, `event-unclear`, as no page says whether that is `prereleased`.
- **`github.event.release`** has `id`, `tag_name`, `draft` and `prerelease`; the rest isn't known, so an expression that reads it is refused. The releases' reader has more (`ReleaseState`, in main since): a later card can give the payload its name, body and author.
- **Not agreed with the release webhook's own table** (`internal/webhook/family_release.go`), which came into main after this was written: the next card holds the two to each other.
- The agreement suite selects what it did: no served operation or field changed.
