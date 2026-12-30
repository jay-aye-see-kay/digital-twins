# 419: `/__control`, before anybody relies on it

Depends on: 414's first half

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A stranger with `curl` is never surprised by `/__control`.

## Context

From the review of 415, which used it as one. Its numbers are kept here.

## In scope

- **(3) One rule for a map inside a `PUT`**: by key, and `null` takes one away. `permissions` of an App and of an installation replace today, and so an App lost its `events` for good. A change that would drop an event is refused, unless the same `PUT` says the events. Permissions' names and levels are checked. `plan` keeps what it isn't given.
- **(4) A token** whose scopes differ is changed, and one that was revoked can come back, for all twins. A person's scopes change over a token's life on GitHub too.
- **(5) Refusals** name the member that is wrong, in plain words: no number or type of a write that never was, no 'event', no 'invalid event'.
- **(6) `github-runner`'s own protocol** (`actions/token`, `actions/job`, `actions/artifacts`) goes under a path of its own, `/__control/runner/…`, that is said to be no promise.
- **(7) A blocked webhook can be let go**, as it keeps `webhooks/wait` from ever settling: the smallest thing that does it.
- **(9)** Text after the JSON is refused everywhere; a thing that a path names and isn't there is a 404; `GET /__control/` lists what there is; `limits`, which is about invitations alone, has a name that says so.
- **(10)** What `server.md`, `one-state.md`, `slack.md` and `projection.md` say that isn't so. Read `server.md` whole.
- **(16)** At startup a twin says 'writes', not 'events'.
- `members` of `PUT orgs/{login}` for GitHub, as Buildkite's and npm's have: joining takes two calls of the API, an invitation and its acceptance.

## Out of scope

- (8) Durations: `advance` takes `"2m"` and all else seconds. Jack to say.

## Done when

- [ ] Each of these is a test over HTTP, and `server.md` says it in fewer words than now.
