# 241: Git clone faults

Depends on: none.

## Goal

`/_twin/faults` rules can fail or cut off a git clone or fetch, so a consumer's handling of a broken clone can be tested.

## Context

Card 022 serves clones through `git http-backend`, but fault rules don't apply to git requests ([git](../../docs/git.md#decisions)). AGENTS.md's fault list includes "git clones failing or cut off". The registries already have faults of the same kind, a named origin in the rule and a `cut_off` effect ([packages](../../docs/packages.md), [faults](../../docs/faults.md)): follow that shape where it fits.

## In scope

- A rule can name git's requests: `info/refs` and `git-upload-pack` (and `git-receive-pack` if it comes for free), by repository.
- Effects: a 5xx in GitHub's shape, a response cut off after N bytes so the client sees an early EOF, and the instant timeout.
- Decide whether a path rule written for the API also counts git requests, and say so in `docs/faults.md`. Default: it doesn't; a rule has to ask for git, as a registry rule does.
- Nth call, next N calls and from a point onward, as other rules.
- A test with the real `git` binary for each effect: the clone fails with the error a user would see, and the next clone, with the rule spent, succeeds whole.

## Out of scope

Pushes refused by a fault beyond what comes free. Real waits. Recording GitHub's 5xx body for git: there is no capture, so the shape is believed and says so, with a capture idea left in `tasks/backlog/`.

## Done when

- [x] Each effect is tested with real `git`, outbound access closed.
- [x] `docs/faults.md` and `docs/git.md` say what is served and what is believed, and their "not yet" lines for git faults are gone.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A fault rule with `git` fails or cuts off git's requests, by repository and request:

    {"git": {"repo": "acme/api", "request": "git-upload-pack"}, "after": 1, "times": 1, "effect": "cut_off", "bytes": 2000}

The effects are `bad_gateway`, `service_unavailable`, `timeout` and `cut_off`; any other is refused by name. What each answers and what git prints is in [faults](../../docs/faults.md#git). The rule is in `faultdomain` (`GitMatch`), and the match and the effects are in `internal/github/gitserve/faults.go` and `buffer.writeTo`.

**Decided here**

- `git` is an object, as `webhook` is, not a path as a registry's rule has. In a path, `.git` is optional and the service is in the query string.
- An API rule never counts a git request, not even `/**`. One whose path is git's own endpoint is refused, as it could never fire.
- `cut_off` always cuts the answer. So `git-receive-pack` came free: a push that is cut off was taken, though git says that it failed.
- In protocol v2 a clone sends `git-upload-pack` twice, so its pack is `after: 1`.
- `info/refs` doesn't tell a fetch's from a push's. No rule needs it yet.

**Believed**: the 5xx shape, a status with no body, and 502 as the timeout's default. The capture idea is [capture-git-server-errors](../backlog/capture-git-server-errors.md).

**Tests**, with real git and a dead proxy for anything but this machine: `TestCloneFaults` (each effect, then a whole clone that `git fsck` passes), `TestFetchAndPushFaults` (from a point onward until cleared, and the push that was taken) and `TestGitAndAPIRulesApart`. They passed once with `-race`. What the agreement suite selects, samples or skips didn't change. `mise run verify` passes, and fidelity has 0 unexplained.
