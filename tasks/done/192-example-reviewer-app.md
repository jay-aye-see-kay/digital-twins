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

- [x] Every step above is a subtest, each registered in `cmd/contracts/main.go`, with its limitations.
- [x] No step tells the App anything but by a delivery, and none sleeps. The final state is read back over both REST versions and GraphQL.
- [x] No delivery is `withheld` except those the test names; for each the App works without it.
- [x] The saved log replays to the same state and calls nobody; the step clock run, done twice, gives the same log.
- [x] Break the App's checks one at a time (signature, GUID, old head): a step fails for each.
- [x] `docs/webhooks.md` gets "A worked example"; [app-writers](../../docs/app-writers.md) and `docs/contracts.md` link to it.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

## Outcome

**Built.** `examples/reviewer` is an App to copy: `main.go` (settings, server, and in its comment how to run it by hand) and the package `app` (`app.go`, what it is told of and how it catches up; `review.go`, what it does; `github.go`, its requests). It uses Go's standard library and the public HTTP surface alone, which a `depguard` rule now enforces for `examples/`. What it does, and why each of its habits is there, is [a worked example](../../docs/webhooks.md#a-worked-example). All of it is believed: no recording has a delivery, or an installation token writing.

**The scenario**, `TestReviewerApp`, on a step clock. Each step is a subtest and a contract:

| Card's step | Subtests |
| --- | --- |
| Before 1 | `finds-what-is-open`: owen protects `main`; the App starts and reviews #1, which no delivery told it of |
| 1 | `opens-and-is-blocked`; bob's merge is a 405, and so is the App's own when he comments `/merge` |
| 2 | `a-fix-unblocks`; also `a-person-settles-a-thread`, where alice resolves it without a push |
| 3 | `runs-again`: the check, its button, the suite |
| 4 | `ignores-an-old-head`, `takes-a-duplicate-once`, `takes-a-pair-reversed`, `refuses-a-forgery` |
| 5 | `was-down-for-a-push`: refused connections, then a new App with no memory |
| 6 | `nobody-gets-past`: with the check alone missing, owen's merge is a 405, and his and alice's `git push` to `main` are GH006 |
| 7 | `merges`: dana, who can only read, is ignored; bob's request merges, and the App hears `push`, then `closed` with `merged`, from its own bot |
| After | `reads-the-same-everywhere`, `replays-silently`, `the-same-again` (all of it twice, one log to the byte) |

`TestReviewerAppOnAWallClock` (`cmd/github-twin`) builds the example and runs it as a process of its own, through 1, 2 and 7. Beside them: `TestReviewerFinishesWhatFailed` (GitHub answers 502 halfway through a review), `TestReviewerHeadMoves` (a push while it reads the diff), `TestReviewerLooksAgainAtANewBase` and `TestReviewerPointsItsWebhook`.

**The App's checks, broken one at a time**: `TestReviewerAppNeedsItsChecks` runs the scenario in a process of its own with an App that lacks one, and expects one step to fail. The App isn't changed: what comes between it and the twin signs whatever arrives, gives each delivery a new GUID, or shows it the payload's head in place of the API's. The first fails `refuses-a-forgery`, the second `takes-a-duplicate-once`, the third `ignores-an-old-head`.

**Withheld**: `pull_request_review` `dismissed`, for an approval that a push dismisses (W5), at each such push, and nothing else. The App looks for its own approval of a head before it makes one, so it doesn't need to be told. `TestReviewerPointsItsWebhook` also has a `ping` withheld (W9), for the changed URL.

**Decisions**

- **It answers 202 and works afterwards**, as one with a model must. A setting, `Background`, turns that off, and the step clock's scenario does so: only an App that works before it answers leaves the same log twice.
- **A new verdict is a new check run**, not a second conclusion on the old one (W35). So "one check run per head" is one until somebody asks again or settles a thread; required checks and the pages go by the latest.
- **It approves**, as `main` asks for an approval and the App has `contents:write`. It doesn't request changes: the thread and the check hold the merge.
- **It looks at the head again after it has read the diff**, which GitHub gives of whatever the head is then, and gives no verdict on a commit it didn't read.
- **It merges for someone with write only**, which it asks the API. Anyone who can read a pull request can comment on it.
- **It looks at open pull requests besides redelivering**: a lost delivery leaves no trace, and one answered 202 whose work then failed is listed as `OK`.
- **The determinism lint** is off for `time.Now` and timers in `examples/*/main.go` alone (`.golangci.yml`): a real App signs with the real time. The package `app` takes the time as a parameter. Nothing changed for the twin.

**Found**

- Fixed: the payload validator (test code, `webhooktest`) refused a bot's noreply address, `303+reviewer[bot]@users.noreply.github.com`, as not an email. It is what GitHub gives a bot's commit, and only an App's own merge had one: no test had rendered its payloads before. `TestEmailFormat` covers it.
- Met, refused by name already, and worked around: a push of the pull request's own head to `main` (B14), so step 6 pushes another commit; a rerequest of a suite that isn't completed, so in step 5 bob asks for #1's check. No new gap, no new open question, no backlog idea.

**Existing things changed**: the `app-reviewer` story ends with `org_plan_set` (Team), without which a private repository can't be protected. It is last, so no event's sequence moved. No existing test's expectation changed.

**Agreement suite**: nothing it selects, samples or skips changed.

**By hand**: the commands in `main.go`'s comment, run as written on ports 8080 and 8181, end in `true` and `"reviewer[bot]"`. Stopped, pushed to and started again, the App had its three failures redelivered and the new pull request went from `blocked` to `clean`.

**Fidelity**: unchanged, 95.8%: 562,749 values compared, 23,404 diverged, 0 unexplained.

**For others**: `tasks/milestones.md` links this card in `ready/` twice, and cards 171 to 190 in their Outcomes.
