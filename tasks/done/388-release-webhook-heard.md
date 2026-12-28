# 388: The release's webhook in the worked example

Depends on: 359, 386, 387

## Goal

The App of the worked example hears of the release that the job made, and the workflows on `release` are held to the webhook's own activities.

## Context

386 was verified before the `release` webhook was served (359), and 387 was written before its table of activities was in main.

## In scope

- `TestTagPushReleases`: the App subscribes to `release`, and hears `created`, `published` and `released`.
- The doc: how the two tables of activities agree, and where they differ.

## Out of scope

- More of `github.event.release`.

## Done when

- [x] The example's App hears the release.

## Outcome

`TestTagPushReleases`' App subscribes to `release` and hears `created`, `published` and `released`: gh saves a draft, uploads the files and publishes it. [Actions](../../docs/actions.md#releases) says how the workflows' activities and [the webhook's](../../docs/domain-releases.md#webhooks) agree: the same, but that the webhook is told of a draft too, and sends `edited` alone where a workflow on `prereleased` is listed as `event-unclear`.

- **Found**: the test asked the runner's log for the job's end, which it may be stopped before it writes. It asks for the last step now.
- The agreement suite selects what it did.
