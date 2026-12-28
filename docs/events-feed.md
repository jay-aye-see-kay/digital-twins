# The events feed

> What `activity/events` serves: a repository's, an organisation's, a user's and everyone's events, for consumers that poll. How an event gets there, who sees it, what is left out and what nobody has recorded yet.

All of it is **believed**: no capture has a feed. The sources are the pinned REST descriptions (`specs/github`), which are alike in both versions, and where this page says **from memory**, GitHub's docs pages on events, which the repo doesn't pin.

## An item

The feed is another view of the causes [webhooks](webhooks.md) are made from (`internal/feed`). It listens to the webhook catalogue's rules with no webhook and no audience (`webhook.Stream`), so the two agree on what happened, and what a webhook [withholds](webhooks.md#open-questions) is not in the feed either.

- **Made in the tick and frozen.** An item is rendered as its cause is applied, and kept in memory. An edited comment, a renamed repository or a new title doesn't change it. A rebuild from the log makes the same items. A log loaded when its events are already more than 30 days old makes none of them, as no feed could have one.
- **Kept while a feed can show it.** An item goes once it is 30 days old, or once 300 newer ones can be seen of the same repository, actor and visibility. No feed can have it from then on, so memory follows the world's size and not its writes: about 18 KB an item (a comment's).
- **Its ID comes from the event's sequence** (`ids.Child`), so newest first by ID is newest first by cause, in the same second too.
- **`payload` is the feed's own**, from the description's `push-event`, `issues-event` and so on, not a webhook's. The issue and the comment inside are REST's, read as the repository's owner, in the version asked for.
- **`actor`** has no `display_login` for a bot (E8). The harness (`twin`) is nobody on GitHub, so what it causes is left out.
- **`public`** is whether the repository was public then.
- **API URLs** are put in as it is read, at the request's own origin.

A twin made in Go without `twin.Config.Feed` (`rest.NewFeedItems()`) has no feed, and its operations are a 501.

| Type | When | Payload |
| --- | --- | --- |
| `PushEvent` | commits reach a branch that exists, a merge's included | `repository_id`, `push_id` (the item's ID, twin), `ref`, `head`, `before`. The description has no commits |
| `CreateEvent`, `DeleteEvent` | a branch or a tag is made or deleted | `ref`, `ref_type`, `full_ref`, `pusher_type`; a `CreateEvent` also `master_branch` and `description` |
| `PullRequestEvent` | `opened`, `closed` without a merge, `reopened` | `action`, `number`, `pull_request` (the description's `pull-request-minimal`: ID, number, URL, head and base) |
| `IssuesEvent` | `opened`, `closed`, `reopened` | `action`, `issue` |
| `IssueCommentEvent` | `created`, on an issue or a pull request | `action`, `issue`, `comment` |
| `CommitCommentEvent` | a [commit comment](domain-git.md#commit-comments) is made | `action`: `created`, and `comment` |
| `WatchEvent` | a repository is starred | `action`: `started` |
| `ReleaseEvent` | a release is `published`, at once or from a draft, a prerelease too | `action`, `release` as REST has it. `short_description_html` and `is_short_description_html_truncated` are left out |
| `PublicEvent` | a private repository is made public | empty |

## Reading it

| Operation | Has |
| --- | --- |
| `GET /repos/{owner}/{repo}/events` | the repository's events, for whoever can read it: anyone else gets a 404. An App on a private one is E7 |
| `GET /orgs/{org}/events` | the public events of the organisation's repositories, whoever asks |
| `GET /users/{username}/events` | what the user did: the public events, and for the user themself the private ones |
| `GET /users/{username}/events/public` | only the public ones, for the user too |
| `GET /events` | every public event |

- **Access is as it is now.** An item is shown only if its repository is one the viewer can read at the moment of asking, so a repository made private leaves the public feeds at once. A public feed needs it public now and at the time.
- **Limits**: the last 30 days, and at most 300 events, counted after that filter (from memory). A page past the 300th is a 501 (E9).
- **Pages**: `per_page` is 30, at most 100, but 15 by default for `GET /events` (the description). `Link` is as elsewhere.
- **Polling**: `X-Poll-Interval: 60`, on a 304 too (from memory, E10), and an [ETag](rate-limits.md), so a poll with nothing new is a 304.
- **Latency**: the description says "event latency can be anywhere from 30s to 6h". The twin has none unless the [consistency setting](consistency.md) `events_delay` asks for it. Items appear late with their own `created_at`.

## What isn't in it

By name, as nothing here says it when a consumer asks: a type below is simply missing from the list.

- **Types not built** (E1): `PullRequestReviewEvent`, `PullRequestReviewCommentEvent`, `ForkEvent`, `MemberEvent`, and `GollumEvent` and `DiscussionEvent`, whose causes the twin doesn't have.
- **Actions not built** (E1): `edited`, `assigned`, `unassigned`, `labeled`, `unlabeled`, and a comment's `edited` and `deleted`.
- **A pull request merged** (E4): only the push to its base is there.
- **What the documents leave open about refs**: a repository made, with its first branches (E2); a tag that moves (E3); a branch renamed, tags and branches past the webhooks' caps on `updateRefs`, an annotated tag that moves, and a merge queue's branches (as [webhooks](webhooks.md#open-questions): W54, W55, W58, W110 to W112).
- **An issue closed by a merge**, which the twin leaves open (W88), and a subscription to a repository (W119).

These operations are a 501 (E13): `GET /networks/{owner}/{repo}/events`, `GET /users/{username}/events/orgs/{org}`, `GET /users/{username}/received_events` and `…/received_events/public`.

## Open questions

| # | Question | Until then |
| --- | --- | --- |
| E1 | Which actions does each type have today, and what does a `ForkEvent`, `MemberEvent` or review look like? The description gives their schemas, without values for `action` | the types and actions above are left out |
| E2 | Is a branch's making a `CreateEvent` alone, or a `PushEvent` too, with a zero `before`? What is a new repository's `CreateEvent` (`ref_type` `repository`), whose example has `ref` `master`, and do its first branches have their own? | a `CreateEvent` or `DeleteEvent` alone; none for a repository made |
| E3 | Does a tag that moves make a `PushEvent`? | none |
| E4 | Is a merge `closed`, or `merged` as we remember from a recent change? | left out |
| E5 | What is `head.repo` in the event of a pull request whose fork is gone? | left out |
| E6 | Are a repository's events from before it was made public shown to everyone afterwards? | for a viewer with only read, a 501; those with triage or above see them |
| E7 | Which events of a private repository does an installation token see, and does each need its own permission? | 501 |
| E8 | What is a bot's `display_login`: without `[bot]`? | the field is left out |
| E9 | What answers a page past the 300 events: a 422, as we remember? With which words? | 501 |
| E10 | Are the 30 days, the 300 events and `X-Poll-Interval: 60` still so, on every one of these operations, and is the header on a 304? | as above |
| E11 | What do the user operations answer for an organisation or a bot? | 501 |
| E12 | Are a [flagged](domain.md) user's events hidden from everyone, themself included? | left out of every list; the user's own feed is a 501 |
| E13 | What has a user "received": events of repositories watched and people followed, since when? What is on an organisation's dashboard? Which repositories are a network? | 501 |
| E14 | Does an item follow a rename of the repository or the actor, or a deleted comment? | frozen; a deleted repository's items are gone |

To record them: read each operation in the lab as its owner, a member and nobody, a few minutes after each cause, beside `GET`s of the same objects, twice with the ETag.
