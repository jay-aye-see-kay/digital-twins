# 408: Nothing of the log is left

Depends on: 397 to 407

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

The event log, its domains and all that served replay are gone, and every suite is green.

## Context

Until here red was allowed. This card ends that.

## In scope

- What is left of `internal/eventlog`, the old domains and `internal/domains`; the image and rebuild code that only replay needed; words such as 'projection' and 'event' where they name what isn't there any more, if cheap.
- Every red test: mended, or listed for Jack with why.
- The mutation gate, read traces and agreement suite work again. The main session runs `mise run mutants` once; a mutant whose code is gone goes.
- `TestStoryCoversEveryEventType` wants a story with the twin's own writes: a merge group merged, refused and timed out, `workflow_runs_due` and `workflow_runs_dismissed`.
- GraphQL's `timedOut` once hit a nil response in `cmd/github-twin` on a busy machine (409, seen once in three runs): read the code, and mend it or say why it can't be.
- `ReactionAdded`'s check can ask an App's grant, as a comment's does, now that no saved world tells one without ([400](400-issues-and-comments.md)): then the APIs needn't.
- Beside [402](402-checks-and-deployments.md): the old domains are gone, and no write is unchecked. `olddomain.go` has `Unscheduled` left.

## Out of scope

- What is slow, and how long the tests take: [416](../ready/416-speed.md).
- The control plane.

## Done when

- [ ] `mise run verify` passes: all but `TestBaseHasNoBuildForEver`, which is [413](../ready/413-no-more-events.md)'s.
- [x] `mise run fidelity` has no divergence that main didn't.
- [ ] `mise run mutants`, by the main session.

## Outcome

Nothing of the log is left but what a seed's lines need, and one test is red. No expected answer changed. The fidelity report is main's, byte for byte (96.3%).

**What went**

- `Unscheduled`, `ErrNotYet`, `ExecOne`, and the branch of both APIs for a batch that is half taken, which can't be any more.
- **`no_workflow_runs`** of `repo_created` and `repo_generated`, which was there to repair a log of v0.0.8. A seed says `workflow_runs_set` instead.
- Tests of saved logs, with the log of v0.0.8 that one read; `TestStoryCoversEveryEventType`, as `TestNarrowSystemsMissNothing` asks more; and in `TestBotVerdicts` the writes after which nobody compared any more.
- In the docs, the schedule, dry runs, a saved log, a broken twin. `event-log.md` is now what a write is and how to add one, in 4,700 words for 8,100. `AGENTS.md` has the rules of the one state.

**What was mended**

- **GraphQL's nil response**: gqlgen runs nothing, and gives none, for a request whose client has gone by then. That was a panic. Now nothing is answered (`TestAskedAndGone`).
- **`scripts/capture/dry-run.sh`**, broken since 394, counts invitations by what the scripts asked. Tried with `restore-org.sh` and `org-writes.sh`.
- The oracles of `updatedAt`, counts and pushes look after every single write, the twin's own too, and still hold. `prtest.Story` is the one story, `WholeStory`'s.

**Not done: `ReactionAdded`'s check doesn't ask an App's grant.** The example world itself has a bot that reacts with `pull_requests` alone. With the check, and those two reactions a person's, `TestReactionsAndBots` and `TestPullRequestConnections` expect another answer. The APIs have to check a token anyway, as it can be narrower than its installation.

**The gate is ready to be run.** Each mutant's text is there once, and each builds. None was gone.

### Proposal: names at the end

Do it in one commit once nobody works beside it (415), by a script: import paths and the word before the dot. The compiler finds what is wrong.

| Now | Then | Files | Uses |
| --- | --- | --- | --- |
| `eventlog`, `Event`, `ErrInvalid` | `write`: `write.Write`, `write.Draft`, `write.ErrInvalid` | 605 | 6,152 |
| `projection`, `Projection` | `state`: `state.Module`, `state.DB`, `state.State` | 432 | 4,197 |
| `eventlog/orgdomain`, `prdomain`, `pkgdomain` | `github/org`, `pr`, `pkg` | 526, 467, 56 | 5,572, 8,623, 745 |
| `projection/orgproj`, `prproj`, `pkgproj` | `github/orgstate`, `prstate`, `pkgstate` | 319, 215, 25 | 2,225, 2,123, 174 |
| `faultdomain` with `faultproj`, and so `consist` and `hook` | One package each: `github/faultrules`, `consistency`, `hooks` | 68 | 508 |
| `domains`, `eventlog/typetable` | `github/modules`, `github/writetypes` | 20 | 30 |

- **Keep two packages for the three large ones.** What a write says, with the pure rules, is what stories, webhooks and handlers use, and has no SQL. In one, `pr` would be 48,000 lines, with some 30 names that clash.
- **Buildkite's and npm's `domain` is another thing**: contents, checks and changes, where `proj` only reads. Make each pair one package (`npm/org`): the largest is 4,000 lines without tests.
- **`Apply`, `Check`, systems, follow-ups and deadlines** are right as they are. 'Projection' in the docs (`projection.md`) becomes 'state', and `event-log.md` `writes.md`; some 360 paths in docs, cards and settings follow.
- **Not by script**: comments that say "the domain" for a check (150 or more), 'appended' for written, and `typetable`, which finds a type's file by its package's name.
- What it costs besides: every branch that is open then.

### For later cards

- **413**: what goes with seeds is in [its list](../ready/413-no-more-events.md#in-scope).
- **415**: dead on main too, and left: `prproj.Reader`'s `ReleaseAnywhere` and `EnvironmentReviewerAccount`, `prproj.ListState`, `scope.InScopeFields`, and the columns `reviews.dismissed_by_id` and `gone_issues.to_repo_id`, which nothing reads. `execOne`, `exec` and `one` of `prproj` and `orgproj` are `Tx.Exec`, `ExecAll` and `Get` with an error that nobody can answer: 433 calls.
