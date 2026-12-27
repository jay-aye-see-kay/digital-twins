# 332: Concurrency of workflows and jobs

Depends on: 324

## Goal and scope

`concurrency` of a workflow and of a job, `pending`, `cancel-in-progress`, `max-parallel`, the three operations.

Before the release: a workflow with `cancel-in-progress` is among the commonest there are, and its second run can't start without this.

## Context

Card 14 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

Written from the brief before the work began.

- [x] A pull request whose workflow has `group: ${{ github.workflow }}-${{ github.ref }}` and `cancel-in-progress: true`, pushed to twice and then five times quickly: the older run is asked to stop, those between are cancelled without a job run, the newest is `pending` on the commit in REST, GraphQL and the rollup, and nothing merges past it. No run is listed as missing.
- [x] `cancel-in-progress` as an expression, true and false. With false one runs, one is pending, and an older pending one is cancelled.
- [x] A group is the repository's: shared by several workflows, by jobs, by the jobs of a matrix, and by a run and a job, whatever its case. A job in the group its own run holds is told what becomes of it.
- [x] `queue: max`, which the page has, up to its 100; `max-parallel`.
- [x] Re-running a run into a taken group, and cancelling, force-cancelling and deleting one that waits. The clock: no limit of a queue while a job is pending, and the run's own 35 days.
- [x] `pending` of a run and a job in REST, GraphQL, checks, the rollup, the merge gate and the lists' `status` filter; what the webhooks send of it.
- [x] The three operations on concurrency groups, in both versions.
- [x] Environments and called workflows, with a group of either level, are still refused by name.
- [x] All that the twin does is a follow-up in the log, and a saved log loads to the same bytes. A model written apart from the code agrees with the domain over random schedules, and the projection with the domain after every event.
- [x] Where GitHub promises no order the twin's choice is labelled as such.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `concurrency` of a run and of a job, with `cancel-in-progress` and `queue: max`; `max-parallel`; the status `pending` everywhere it can be read; the three reads of concurrency groups in both versions. The rules, and how sure each is: [concurrency](../../docs/actions.md#concurrency). In code: `Arrive` in [`actions_concurrency.go`](../../internal/eventlog/prdomain/actions_concurrency.go), one function that the domain and the projection ([`apply_concurrency.go`](../../internal/projection/prproj/apply_concurrency.go)) both ask. Contract: "Push again while a workflow runs", which is the case that decides the card.

**The pages have more than the card knew**: `queue: max`, with its 100, and what `pending` means for a check run. They have nothing on the statuses of `max-parallel`, nor on a job in its own run's group.

**Decisions**

- **A run that waits has its first jobs, as `pending` check runs** (believed, A61). The page says it of "the check run", and not whether a run's own group counts; GitHub may well have no jobs until the turn comes. Then such a commit has no check there and reads clean where nothing is required. Of the two mistakes this one can't make a consumer merge too soon.
- **`workflow_job` says `queued` once the turn comes**, and nothing before: its payload can't say `pending` (D). A runner that takes what is queued then never takes one too soon. The same for what `max-parallel` holds back.
- **No event but the twin's own jobs and cancels.** Who holds a group is derived. `check_run_created` and `check_run_updated` say `concurrency` when a job comes into its group, as a job may be pending for other reasons first; `cancel-in-progress` is `workflow_run_cancel_requested` by `github-actions[bot]`.
- **A run that never had its turn runs nothing once stopped**, `always()` neither (believed). One that had is stopped as by a person, and keeps the group while a job on `always()` goes on (A64).
- **A job in the group its own run holds** is made and cancelled (A62), from memory of GitHub's "deadlock" message.
- **The 24 hours of a self-hosted queue begin when a job is queued**, not while it is pending.
- **Two runs of one push in one group**: the first is there first. So with `cancel-in-progress` the second workflow by its path wins (twin).
- The group reads are refused while a run is missing from the repository, as the lists of runs are.

**Tests.** `TestConcurrency` plays 18 schedules, with the states after every step. `TestGroupsBesideAModel` plays 400 random ones beside a second model written from the doc, and once, by hand, 6,000; its invariants (one let in a group, none waiting in a free one) hold on their own. `TestGroupsAgree` compares the projection, the webhooks' rules and the domain after every event of 12 (once, 200). 19 faults were put in by hand: 15 were caught by an assertion and one by a loop without an end; three showed code that did nothing, which went. `TestASavedLogLoads` has a shared group now.

**Assertions changed**

- `TestGroupsOfRuns` (a run of a taken group isn't started) is gone with the rule; `TestGroupsOfFiles` has its files.
- `TestMissingInTheGate` and `TestMissingRunsAreSaid` have an environment for what the twin can't start, where they had a concurrency group. What they expect is the same.
- `workflowplan`: `unplanned-concurrency` and `unplanned-parallel` are gone from `TestRefusals` and `plans.want`, whose file with `max-parallel` is planned. `TestRunsGroup` is `TestGroups`.
- `Plan.State` and `Plan.Next` take whether the run waits, so their callers in tests have one argument more.

**For later cards**

- **Dispatches and the other events**: `startFile` looks at no group any more. A run that starts comes into its group as it is applied, a told one and a re-run too.
- **Reusable workflows**: a called workflow's group of either level comes with the call. The operations' descriptions speak of leases held for a run by its called workflows; `GroupMember` would need a third kind.
- **Environments**: a job that waits for an approval is `waiting`, not `pending`, and has a place in `letting`.
- **Matrices and groups from outputs**: a group is worked out as the run is requested, so one that reads `needs.x.outputs` is refused (`job-output`).
- **`concurrency` in the request is an object** now, where 324 had a text. No release has either.

**Nothing v0.0.8 saved stops loading**, and no ID of the base world or a story moved. A log saved since 324 with a text for `concurrency` doesn't load. `docs/releases/v0.0.9.md` says what a client sees of `pending`.

**The agreement suite**: nothing it selects, samples or skips changed; the three reads have no GraphQL side and are listed as unmatched with their tests. No mutants were run.

**Least sure**: the pending jobs of a waiting run (A61); a job in its own run's group (A62); what `max-parallel` holds back reading `pending` and not `queued` (A63).

**Network.** Some 13 ordinary pages of `docs.github.com`. No API, account or token.

**With main and its cards 330 and 331 merged in**, no rule of either changed. A job that waits for its turn can leave no artifact, one told to stop for a newer run still can, and a re-run that waits keeps what the attempt before it left and may leave the same name in its own (`TestPendingArtifacts`). The base world's runs name no group, which is an empty list (`TestActionsNoGroups`). Milestone 9 has 35 operations in. 331's open questions are A58 to A60, and this card's A61 to A66.

`mise run verify`, `mise run gen:check` and `mise run contracts` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.
