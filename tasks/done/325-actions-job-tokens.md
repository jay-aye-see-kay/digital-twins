# 325: Job tokens for Actions

Depends on: 300, 317

## Goal and scope

A token of the Actions App for one job, with its permissions; that what it does starts no runs, once 11 is there; packages' `GITHUB_TOKEN` line.

What a token does starts no runs: card 324 is being built beside this one, so leave the mark that it reads (who caused an event, and with what kind of token) and agree on it.

## Context

Card 16 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A harness gets a running job's token by the control plane, or tells it by an event: one for each job, in its repository alone (a person's repository too), and the token's string is treated in the log as other tokens' are. No GitHub API gives one.
- [x] Its permissions are the job's, else the workflow's, else the default of the repository capped by its organisation's; a pull request from a fork has them read-only. A plan told by hand says them, and `workflowplan` fills them from a file. The default is an event, and GitHub's four operations read and set it, in both versions.
- [x] It ends as its job does, however that is, or after 24 hours: a 401 then, over REST, GraphQL, git and the registries. The domain refuses what a log says an ended job did.
- [x] With it a consumer comments, reviews, sets a status, makes and updates a check run, pushes, merges, publishes a package and reads the API, as `github-actions[bot]`, and is refused what its permissions or its repository don't allow. Each is a contract or a test over the public server, and a replay of the log gives the same.
- [x] What it can't do is refused by name or in GitHub's documented way: another repository, workflow files, approving, a job's own check run.
- [x] Each event it causes has the mark agreed with card 324 (its actor) and says which job did it. `workflow_dispatch` and `repository_dispatch` are left room.
- [x] Its rate limit is 1,000 requests an hour for a repository, over REST and GraphQL.
- [x] Webhooks have it as their sender, and a check run it makes is no job.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `job_token_issued`, and `POST /_twin/actions/token` that appends it: a job in progress gets one token, as `github-actions[bot]`, in its workflow's repository alone, until it is over or for 24 hours. REST, GraphQL, git and both registries take it. `permissions` in a planned job, filled by `workflowplan` from the file. `workflow_permissions_set`, and GitHub's four operations on the default workflow permissions, in both versions. A budget of 1,000 an hour for each repository. The rules and how sure each is: [job tokens](../../docs/actions.md#job-tokens). Contracts: "Comment, report and push from a workflow's job" and "Publish a package from a workflow".

**In code.** `orgdomain/job_token.go` keeps what each token may do and holds every domain to it, through `CheckActing`, `BotGrant` and `PermissionOf`; `prdomain/events_job_token.go` issues and ends them, as it has the jobs. The projection has a row of `installation_tokens` with a job and no installation, so every read that asks an installation token's reach works as it did. `TestJobTokensAgree` holds the two together after each event.

**The mark, agreed with card 324**: the event's actor is `github-actions[bot]`, a seed's too, and `prdomain`'s one function there reads nothing else. Beside it an event has `job` in its envelope (`eventlog.Event.Job`), the check run of the job whose token was used. A push by a token starts nothing, in silence; the runs that a token's pull request would have on GitHub, waiting for an approval, are 324's to list by name. Dispatches can pass, as the test is per trigger.

**Decisions**

- **The token is asked for, not given with the job's start**, so a harness that needs none sees nothing new. The event says no permissions: they follow from the plan, the settings and the fork, and would otherwise be the fixture author's to get right.
- **One a job.** A runner that asks twice is refused, as GitHub makes one.
- **A check run it makes** is in its run's suite and is no job (believed, A53). That had to be told from a job in the jobs API, the logs, the webhooks and the merge gate.
- **Refused by name**: approving and asking for changes (A54), giving a branch somebody else's change of a workflow file by any way (A55), a check run on another commit, changing a job's own (A53), a fork that can't be told.
- **A push that changes a workflow file is refused**, to any ref, in words that are remembered. No page read says it of this token; that `workflows` isn't among a workflow's permissions is documented.
- **Packages**: a job publishes a new package, which K5 still refuses to other Apps, as a page documents it. It is public if its repository is, unlike a person's. It also deletes and restores over REST, against the description and by the page. K5 lost that line.
- **`can_approve_pull_request_reviews` is stored and served, and decides nothing.**

**Assertions changed.** None of an answer. `workflowplan`'s `plans.want` has `permissions` where the corpus asks for them. Tests that replay a story's events by hand pass on `Installation` and `Job` too. The list of what a payload may leave out has the Actions App's `client_id` in a comment's App. A `token_issued` for Actions is refused in other words. `milestones-scope.md` counts four more operations in milestone 9.

**Nothing saved stops loading**, so `docs/releases/v0.0.9.md` has no new entry: the new fields are optional, and the events that were taken still are.

**For later cards**

- **Runs from files (324)**: copy `workflowplan.Job.Permissions` to the planned job. A fork's are made read-only as the token is given, so the plan has the file's.
- **Runner rules** for Actions: a rule could ask for the token itself. A consumer that is a job has to have it from the harness.
- **Dispatches**: `actions: write` is there to ask; only the test of who triggered it is left.
- **Artifacts, caches and OIDC** want a runtime token of their own, which isn't this one. `id_token` is among the permissions and buys nothing yet.
- **Approving a fork's run** and sending write tokens to forks are settings of the same page.
- **Access to a package for another repository's workflows** is a list no event tells of.
- A53 to A57 are new, with a step in [the capture](../backlog/capture-actions.md). A47 to A52 are 324's.

**Least sure of**: which suite a token's check run is in (A53), what the permissive default has exactly (A56), and whether a job may give a branch a workflow change that is in the repository already, which is refused by name (A55).

**The agreement suite**: nothing it selects, samples or skips changed. The two new reads are listed as unmatched, since GraphQL has none of it; one write test and five bump cases are new. No mutants were run.

**Network.** 13 ordinary pages of `docs.github.com`, one of which wasn't there. No API, account or token.

`mise run verify` exit 0, `mise run contracts` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.

**After a review**

- **A run whose job made a check run couldn't be run again**: the projection read the check run for a job, and the twin broke. Runs with one are now run again, whole, in part and by their suite, cancelled, deleted and reloaded in `TestRunsWithAJobsCheckRun`. Of the other queries over a suite's runs, deleting its logs took it for a job too, in the domain and the projection.
- **The refusal of workflow files was passed by a tag**, or a second ref of the push. It is asked of every ref a job makes or moves, and of every commit that no ref had, by its parents. A branch that is there keeps its workflow files whichever way it is moved, so a push, a merge, an update of a branch and a merge queue agree. A new branch or a tag at a commit the repository has is taken ([the rules](../../docs/actions.md#workflow-files)).
- **A token given up** by `DELETE /installation/token` ends in the domain as well.
- A check run that a job made is refused a rerequest as what it is, and the control plane's refusal of a request without a job says why.
