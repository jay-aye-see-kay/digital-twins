# 346: The other triggers, and a pull request merged another way

Depends on: 338, 343

## Goal

A workflow on any event that the twin has starts its runs, a schedule too; a pull request whose commits reach its base is merged; an App reads what is public.

## Context

[The review](../ideas/actions-review-2026-12-27.md), findings 3, 5, 6, 7, 8 and 11; card 13 of [the Actions cards](../backlog/actions-cards.md); [Apps' public reads](../backlog/apps-public-reads.md).

## Done when

- [x] 6: `watch`, `fork`, `public` start runs, and `schedule` does by the simulated clock, with a cap on what one clock move may make that says what it left out; `workflow_run` chains and `pull_request_target` as far as the pages say, and the rest named as missing, never a silent empty list.
- [x] 5: a pull request whose head becomes reachable from its base by a push or another merge is merged, with who, when and which commit, the `closed` delivery, the timeline and the runs, as the page and any capture say; not for a head that never had commits of its own.
- [x] 7: an App without a permission reads the public repositories' resources whose pages say so, over REST and as far as is known over GraphQL; the backlog note goes.
- [x] 3: a repository just made can be written to on the default clock, or the refusal names the setting and the way on.
- [x] 8: a consistency setting holds back runs and their checks after a push.
- [x] 11: the `push` delivery of a branch made from another branch's commits is sent, if a page or a capture says what it holds. _Neither does, so it stays withheld (Outcome)._
- [x] The docs and `docs/releases/v0.0.9.md` say what changed. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Five of the six findings are fixed, each in a commit of its own; 11 was looked into and nothing is built.**

**5. Merged another way** ([the rules](../../docs/domain-pull-requests.md#merged-another-way), P31). It is derived as a branch moves, with no event of its own, so a log of v0.0.8 moves no ID by it. Who moved the base merged it, then, and the merge commit is the first on the base's first-parent line that has the head. The `closed` delivery, the timeline, the linked issues and the runs follow. A head that never had commits of its own stays open. GraphQL's revert of one is refused by name.

**7. Apps' public reads** ([the rule](../../docs/server.md#apps)). 83 rows of the operations table end in `or public`, each from its page. GraphQL follows REST (believed), but not for what administers, for teams, or for one value of many repositories.

**6. The other triggers, and schedules** ([other events](../../docs/actions.md#other-events), [schedules](../../docs/actions.md#schedules)). Whatever event of the documented triggers the twin has starts its runs. What isn't known is missing by name (`event-unclear`, `event-unbuilt`, `schedule-unclear`), and a member of the payload that isn't known keeps a file that hangs on it from being started. A schedule's time is an event, `workflow_schedule_due`, and the run follows it. One move of the clock makes at most 500, the latest; `workflow_schedules_left_out` says the rest. A chain of `workflow_run` ends at three.

**3. A repository just made** ([set-up](../../docs/consistency.md#repository-set-up)). On a clock that steps, the creation steps until the set-up is over (`eventlog.Taker`). Where the clock stands still the refusal names the setting and the way on, over REST, GraphQL and git.

**8. `workflow_run_delay`** ([what it holds back](../../docs/consistency.md#workflow-runs)). The runs are made late, by an event `workflow_runs_due`, rather than hidden: the review asked for hiding, but that is a rule in every reader of a check, the merge gate and the deliveries, and the times would be wrong. It is 0 by default, and holds back whatever starts runs but a dispatch and a schedule.

**11. Not built.** The page has "Pushed commits are all commits that are included in the compare", and for a new ref that isn't "directly based on the default branch" the compare "shows all commits until the after commit", without saying from where. No recording has a push's delivery. So it stays `withheld` as W51, whose row now has what the page says; `create` tells of such a branch. The capture is ready: step 13 of [the App webhooks' capture](../backlog/capture-app-webhooks.md), and `scripts/capture/plans/41-hook-refs.sh`.

**Assertions changed**

- 7: tests that had a 403 or `FORBIDDEN` of a public repository now have an answer, or a private repository: in `agreement`, `rest`, `graphql`, `server` (artifacts) and the gh CLI's cases.
- 6: `TestOtherEventsAreListed` is gone, as those events start runs; the tests of each trigger take its place.
- 3: `TestRepositoryEventWebhooks` has no set-up time, as it compares a delivery of the creation with a later read.
- 8: `TestConsistency` has the new field.

**For later cards**

- A harness that moves the clock until `next_due` is empty never ends once a repository has a schedule.
- Whatever makes a run goes through `Domain.start`, which is where it is held back.
- Not seen at all, as the twin has no such event: deployments, discussions, releases, wiki pages, page builds, image versions. A deleted head branch closing its pull request is W24. GitHub turning a public repository's schedule off after 60 days isn't built (A18).

**Least sure of**: P31 (who, which commit, and that the head branch isn't deleted); that GraphQL lets an App read what is public; the titles, actors and payloads of the other events (A76), and when `check_run` starts a workflow (A77); that a schedule is on the minute; and how long GitHub's gap before the runs is, which is from memory.

**The agreement suite**: nothing that it samples or skips changed. Some of its cases use a private repository where a public one no longer refuses. No mutants were run.
