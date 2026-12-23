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

- [ ] Each effect is tested with real `git`, outbound access closed.
- [ ] `docs/faults.md` and `docs/git.md` say what is served and what is believed, and their "not yet" lines for git faults are gone.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
