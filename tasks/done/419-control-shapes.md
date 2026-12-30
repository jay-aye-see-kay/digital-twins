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

- [x] Each of these is a test over HTTP, and `server.md` says it in fewer words than now.

## Outcome

**One rule for a `PUT`: it is put onto what there is**, at any depth. What it leaves out stays, what is kept by name is given by name, `null` takes away what can be without, a list is given whole. [The rules](../../docs/server.md#control-plane) are six points for every twin. In code: `control.Body` reads a body, `control.Onto` puts JSON onto a value, `control.Merged` does a map, and `control.Write` is a write with the member that asks for it, which its refusal names.

- **(3)** `permissions` go by name. An App keeps its events, or the `PUT` says them. Names and levels are held to GitHub's own description (`oas.AppPermissions`), at `/__control` alone: a story may still tell any name.
- **(4) A token** is changed, taken away and given again, to another user too, in all twins by `control.Tokens`. The harness's `token_issued` of a string that is there replaces it, if it is the same holder's or was revoked. Nobody else may. Buildkite's keeps its `uuid`, npm's its age.
- **(5) Refusals** lose "event 5 (token_issued)" and "invalid event" in `control.FailWith` alone. The errors themselves still have them, as the APIs' 501s quote them.
- **(6)** `/__control/runner/token`, `job`, `artifacts`. A runner of an older release doesn't find them.
- **(7)** `DELETE /__control/webhooks` has the blocked deliveries `withheld`, with their reason. Not `dropped`: the deliveries API takes that for a fault rule's.
- **(9)** One reader of bodies, so what comes after the JSON is refused everywhere, and no body is `{}` everywhere. 404 for what a path names (`control.ErrNotThere`); `runner/job?job=1` stays a 422. `GET /__control/` lists each path's methods. `limits` is `invitation-limits`.
- **(16)** and **`members`** of GitHub's `PUT orgs/{login}`: an invitation and its acceptance, so the webhooks are sent as they would be.
- **Made alike too**: `emails` of a user go by address, as all else that has a name (it was a list whose entries were added). In Buildkite's webhooks `attempt.status` is `status_code` and `sent_at` is `at`, as GitHub's.

**What the twins can't take away is refused by name**: an address of a GitHub user's, a member or a cluster of a Buildkite organisation's.

**Tests**: `control_shapes_test.go`, and `controltest.Endpoints`, which goes through each twin's own list. Every refusal in the control plane's tests is held to say nothing of the twin's insides (`controltest.Plain`).

**Later cards**:

- A new organisation is now a write of its own before the rest of the `PUT`, as in the other twins, so the clock steps twice.
- `PUT …/agents/{agent}` of a connected agent takes the same again and nothing less: a part of it is refused as connected already.
- Buildkite's webhook has `url` and `tls_verify` where GitHub's has `hook.url` and `hook.insecure_ssl`. Left, as each is its service's word.
- (8) Durations: Jack to say.
