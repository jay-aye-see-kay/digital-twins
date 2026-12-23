# 192: A reviewer App, driven only by deliveries

Depends on: 183 to 190, and the branch protection cards (166–179): protection set over the API, required checks and reviews, conversation resolution, enforcement on admins, pushes refused under protection, and an App merging

## Goal

A small AI reviewer App lives in the repo, talks to the twin as it would to GitHub, and is driven only by webhooks, through everything such an App must survive. It is what a developer copies to start their own.

## Context

The target of cards 164 to 192. [TestAppReviewGate](../../internal/server/app_review_gate_workflow_test.go) is the same work told what to do by the test; here the App decides. [App writers](../../docs/app-writers.md) says what its token may do: a verdict that counts, resolving its own thread and merging need `contents:write`.

## In scope

- `examples/reviewer`: a plain Go program and package using only the public HTTP surface, importing nothing from `internal/`: webhook URL, secret, App ID, private key and API URL are its settings. Its "model" is a rule (a `TODO` in the diff blocks), so it is deterministic.
- What it does: verifies the signature; ignores what it has seen (by GUID) and what is about an old head; makes installation tokens; keeps one check run per head and one marker comment; blocks with a thread and a failed check; unblocks when the thread is settled; reruns on `rerequested` and `requested_action`; merges when asked and allowed. On start it redelivers what it missed. It asks the API for the state now, as a payload is the past.
- The scenario, on `app-reviewer`, with `main` protected over the API (a required check, an approval, resolved conversations, admins included):
  1. A pull request opens: it reviews and blocks. A merge is refused.
  2. The author pushes a fix with `git push`: a new head, a new run, the thread is resolved, it approves.
  3. Someone reruns the check, then the suite.
  4. A late `synchronize` for the old head, a duplicate, and a reversed pair: no second comment, run or verdict, and none about the old head.
  5. The App is down during a push: the merge stays blocked. It comes back, finds the failures and catches up.
  6. An admin merges without the check, and someone pushes to `main`: both refused.
  7. It merges, and hears `closed` with `merged`, and its `push`.
- Run on a step clock with `deliver`, and the main path on a wall clock with `wait`, as a separate process.
- How to run it by hand: `examples/reviewer`'s package comment, linked from the docs.

## Out of scope

A real model, a queue or a database; auto-merge and the merge queue; new twin behaviour. A gap found is fixed if small, else a backlog idea and a named refusal.

## Done when

- [ ] Every step above is a subtest, each registered in `cmd/contracts/main.go`, with its limitations.
- [ ] No step tells the App anything but by a delivery, and none sleeps. The final state is read back over both REST versions and GraphQL.
- [ ] No delivery is `withheld` except those the test names; for each the App works without it.
- [ ] The saved log replays to the same state and calls nobody; the step clock run, done twice, gives the same log.
- [ ] Break the App's checks one at a time (signature, GUID, old head): a step fails for each.
- [ ] `docs/webhooks.md` gets "A worked example"; [app-writers](../../docs/app-writers.md) and `docs/contracts.md` link to it.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.
