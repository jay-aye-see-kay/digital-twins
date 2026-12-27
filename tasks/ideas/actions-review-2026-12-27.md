# Review of the twin's Actions, 2026-12-27

> An adversarial review of the GitHub twin's Actions before a release, driven over HTTP on the built binary: two things must be fixed, a false green at merge and token minting that fails after a saved log is loaded; the rest held up, and the other findings are refusals or silences on popular shapes.

Everything below was driven on the built binary of main at `7cd7a8e8` as a consumer would: REST, GraphQL, git, gh 2.106.1, and a repository webhook read back through `GET /_twin/webhooks`. Real workflow files were pushed (CI with a matrix and concurrency, path filters with a required check, a `workflow_run` chain, dispatch by a bot, a merge queue, fork pull requests) and a small program played the runner through `/_twin/events`. GitHub's behaviour is from the pages of docs.github.com named in each finding, read on 2026-12-27, from the twin's own captures and observations where said, or "from memory". No API of GitHub's was called.

## Findings, by cost

### 1. Must fix. A check run made with a job's token still meets a required check after its workflow has a newer run on the commit

- **What happens:** the pull request reads `unstable` and `PUT …/merge` answers `merged: true` while the newer run is still queued.
- **GitHub:** "If the check run is attached to an older workflow run, and the same workflow has a newer run on the commit, the check run doesn't count toward the requirement" (https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks, "Check runs created with GITHUB_TOKEN stay Expected"). The check shows "Expected".
- **Reproduction:**
  1. Protect `main` requiring `verify`.
  2. Add a workflow `on: pull_request` with `permissions: {checks: write}`; start its job and take its token (`POST /_twin/actions/token`).
  3. With the token, `POST /repos/{owner}/{repo}/check-runs {"name":"verify","head_sha":"…","status":"completed","conclusion":"success"}`; end the job.
  4. Close and reopen the pull request, so run #2 of the workflow is queued on the same commit.
  5. `PUT …/pulls/{n}/merge`: it succeeds. GraphQL shows `verify` with `isRequired: true` in run #1's suite beside run #2's queued job.
- **Where:** `internal/eventlog/prdomain/gate.go:415` (`run.job != 0 && newest[…] != suite`) and `internal/projection/prproj/gate.go:441` (`c.job IS NOT NULL AND …`). Only jobs are marked older.
- **Fix:** mark every check run in an Actions suite older when the suite isn't its workflow's newest, in both places and in `MeetsRequired` (`internal/projection/prproj/read_required.go:65`). Decide the same for a token-made check in a dispatched run's suite, which wasn't tested.

### 2. Must fix. After a saved log is loaded, the first token requests fail

- **What happens:** `POST /app/installations/{id}/access_tokens` answers 500 (`twin error: the domain refused a write its operation doesn't map: … already exists: token "ghs_jCLiN…"`) and `POST /_twin/actions/token` answers 422, once for each token the log already holds. The random source restarts at its seed and redraws the same strings. Any App backend started on a saved world fails at its first authentication.
- **GitHub:** mints a token, 201 (from memory).
- **Reproduction:**
  1. Start a twin on the base world.
  2. Mint two installation tokens for `acme-ci` (a JWT signed with the key of `go run ./cmd/app-key acme-ci`, `POST /app/installations/287/access_tokens`).
  3. Save `GET /_twin/events` and start a twin on that file.
  4. Mint again: 500, 500, then 201. The same with a job's token: 422, 422, then 201.
  5. `-random-seed 7` avoids it.
- **Where:** `internal/twin/twin.go:172` (the `api` fork), `internal/github/rest/service_apps.go:436` and `:510`, `internal/twin/job_token.go:31`.
- **Fix:** draw each token from a fork keyed by the event's sequence, or redraw until `CheckTokenFree` passes. Add a mint-after-load step to `TestASavedLogLoads`.

### 3. Should. On the default step clock, creating a repository and then pushing or writing a file is refused, and retrying never helps

- **What happens:** `PUT …/contents/…` answers 501 `not implemented: GitHub's answer to this contents write`; `git push` is declined naming `repo_setup_delay`. A refused write records nothing, so the step clock never reaches the set-up's end. Only some other successful write unblocks it.
- **GitHub:** answers the creation only once set-up is done, so the next write works (the twin's own capture, `docs/consistency.md`, "Repository set-up").
- **Reproduction:**
  1. Start a twin on the base world with the default clock.
  2. `POST /orgs/acme/repos {"name":"fresh","auto_init":true}`.
  3. The same `PUT /repos/acme/fresh/contents/a.txt` twice: 501, 501. A clone, a commit and `git push origin main` twice: declined twice.
- **Where:** `internal/eventlog/prdomain/events_contents.go:189`, `internal/eventlog/prdomain/events_repo.go:496`, `internal/github/rest/service_contents.go:429`.
- **Fix:** on a step clock, have the creation step past the set-up. At the least, make REST's 501 name the setting as git's message does.

### 4. Should. A matrix on `runs-on: ${{ matrix.os }}` that is skipped or cancelled before it expands makes its run's jobs unreadable

- **What happens:** `GET …/runs/{id}/jobs` and `…/attempts/{n}/jobs` answer 501, `gh run view` fails, and the `workflow_job` delivery is withheld. This hits CI with a matrix and concurrency whenever a newer push cancels a run whose matrix waits on `needs`, and any OS matrix behind an `if:`.
- **GitHub:** lists one job with the raw name (the twin's own observation, A21 in `docs/actions.md`); its labels aren't known.
- **Reproduction:**
  1. Push a workflow `on: [push, pull_request]` with `e2e: {if: github.event_name == 'pull_request', strategy: {matrix: {os: [ubuntu-latest, windows-latest]}}, runs-on: ${{ matrix.os }}, steps: [{run: e2e}]}` beside any other job.
  2. Run the other job, so the push's run completes with `e2e` skipped.
  3. `GET …/actions/runs/{id}/jobs`: 501, "the labels of a matrix skipped or cancelled before it was expanded, whose jobs run on different ones (A21)". `gh run view {id}`: "failed to get jobs: HTTP 501".
- **Where:** `internal/github/rest/rep_actions.go:97`.
- **Fix:** answer with a believed label (the raw expression, as the name already is) rather than refuse the page.

### 5. Should. A pull request whose commits reach its base another way stays open, silently

- **What happens:** state `open`, `merged: false`, `commits: 0`, `mergeable_state: clean`, no `closed` delivery, no `closed` workflow run, nothing in `GET /_twin/actions`.
- **GitHub:** "A pull request can be marked as merged if its head branch commits become reachable from the base branch outside that pull request. This can happen when the same commits are merged through another pull request or pushed directly to the default branch" (https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/about-pull-request-merges, "Indirect merges").
- **Reproduction**, two ways, both run:
  1. Open pull request 1 `a` into `main` and pull request 2 `b` into `main`, with `b` on top of `a`; merge pull request 2 with a merge commit; read pull request 1.
  2. With pull request `f1` into `main` open, `git push origin f1:main`; read it.
- **Where:** stated as a gap in `docs/actions.md`, "Other events"; no code handles it.
- **Fix:** after any event that moves a branch, mark as merged the open pull requests into it whose head it now contains.

### 6. Should. `schedule`, `watch`, `fork` and `public` start nothing and say nothing

- **What happens:** `GET /_twin/actions` lists only the `issues` run as `event-unbuilt`, and `GET …/actions/runs` is an empty 200.
- **GitHub:** each is a trigger (https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows).
- **Reproduction:**
  1. Put a workflow on a private repository's default branch with `on:` `watch` (`started`), `fork`, `public`, `schedule` (`*/5 * * * *`) and `issues` (`opened`).
  2. Make the repository public, star it, fork it, move the clock an hour, open an issue.
  3. Read `GET /_twin/actions` and the runs.
- **Where:** `docs/actions.md`, "Other events", says so; it is the one place in Actions where an empty list stands for "not built".
- **Fix:** list them as `event-unbuilt` like the others; for `schedule`, when the clock passes a cron time of a file on the default branch.

### 7. Should. An App without `actions` or `checks` permission gets 403 reading runs and check runs of a public repository

- **What happens:** `acme-ci` gets 403 `Resource not accessible by integration` on `GET /repos/{owner}/{repo}/actions/runs`, and `acme-reader` 403 on `…/commits/main/check-runs`; with no credential both answer 200.
- **GitHub:** "This endpoint can be used without authentication or the aforementioned permissions if only public resources are requested" (https://docs.github.com/en/rest/actions/workflow-runs, "List workflow runs for a repository"; https://docs.github.com/en/rest/checks/runs, "List check runs for a Git reference").
- **Reproduction:** on a public repository of `acme` with a run, read both addresses with `fake-token-acme-ci-installation`, with `fake-token-acme-reader-installation` and with no `Authorization`.
- **Where:** `docs/actions.md`, "A run, a job and a workflow", already doubts it; `tasks/backlog/apps-public-reads.md`.
- **Fix:** do that backlog card before release; the owner's consumers are Apps.

### 8. Should. Runs and checks exist in the same instant as the push, and no setting delays them

- **What happens:** a bot that reads "all checks green?" straight after `synchronize` always sees the new queued run here.
- **GitHub:** there is a gap of seconds with no checks on the new head (from memory; the twin's own observation has jobs made "in the second its last need completed, or the next").
- **Reproduction:** on a manual clock, push to a pull request's branch and read `GET …/actions/runs?head_sha=…` without moving the clock: the run is there. With `push_visibility_delay` at 3 the pull request still reads its old head, and the run of the new one is listed.
- **Where:** `docs/actions.md`, "Derived state", says the delay "would be a consistency setting"; none exists (`docs/consistency.md`).
- **Fix:** a `workflow_run_delay` beside `push_visibility_delay`, hiding the run and its checks until then.

### 9. Could. A run the twin can't start makes the lists 501 again on every occurrence

- **What happens:** with a `workflow_run` chain, `GET …/actions/runs` and `gh run list` answer 501 after every CI completion on `main`; `pull_request_target` does it on every pull request. `POST /_twin/actions/dismiss` clears one occurrence.
- **GitHub:** makes the run.
- **Reproduction:** push `ci.yml` (`on: [push, pull_request]`) and `deploy.yml` (`on: {workflow_run: {workflows: [CI], types: [completed], branches: [main]}}`) to `main`; run CI's job; list the runs; dismiss; push again and run it; list again.
- **Where:** `docs/actions.md`, "A run that isn't started".
- **Fix:** a standing dismissal by repository and reason or path, recorded as an event.

### 10. Could. "No delivery withheld" can't be asserted with ordinary workflows

- **What happens:** every skipped job withholds a `check_run` `completed` (W6), and every copied job of a re-run withholds two (A35). One session had 13 and 8.
- **Reproduction:** a workflow with a job whose `if:` is false; run it; `GET /_twin/webhooks` and count `state: withheld`.
- **Where:** `docs/webhooks.md`, open question W6; `docs/actions.md`, A35.
- **Fix:** give withheld deliveries a class a test can filter on, or settle W6 with a believed answer.

### 11. Could. The `push` delivery is withheld for a new branch built on a non-default branch's commits (W51)

- **What happens:** a branch made from `feat` plus one commit: `push` withheld. The same from `main`: sent. An App that reacts to pushes misses stacked branches.
- **Reproduction:** with `feat` one commit ahead of `main`, `git checkout -b bot1 origin/feat`, commit, `git push origin bot1`; read `GET /_twin/webhooks`.
- **Where:** `docs/webhooks.md`, open question W51.

### 12. Could. A loaded log puts the clock back at its last event

- **What happens:** the next write is stamped one step earlier than in the run that saved it (`…:05` against `…:06` for the same comment). After `advance`, `now` goes back, so what had expired by the clock alone reads unexpired again.
- **Reproduction:** save `GET /_twin/events`, start a second twin on it, and post the same comment to both; compare `created_at`, and `now` in `GET /_twin/status`.
- **Where:** `internal/engine/command/command.go:66` (`-clock-start` defaults to the seed's last event).
- **Fix:** save the clock's now with the log, or say this beside "replays exactly".

### 13. Could. Popular bot shapes end in 501

- **What happens:** a job's token can push with git, comment, post statuses and checks, and dispatch. Contents and git-data writes, labels, opening a pull request, auto-merge and approving are 501. A fork's pull request made without `maintainer_can_modify` is 501 too.
- **Reproduction:** with a job's token of `permissions: {contents: write, pull-requests: write, issues: write}`: `PUT …/contents/x.txt`, `POST …/git/blobs`, `POST …/issues/{n}/labels`, `POST …/pulls`, `enablePullRequestAutoMerge`, `POST …/pulls/{n}/reviews {"event":"APPROVE"}`. As a user, `POST …/pulls {"head":"erin:patch","base":"main"}` without `maintainer_can_modify`.
- **Where:** `docs/app-writers.md`; `docs/actions.md`, "Job tokens".
- **Fix:** none needed for honesty; the release notes should name them (auto-commit over the API, create-pull-request, labeler, Dependabot auto-merge).

## Attacked and found sound

- **Triggers:**
  - Push filters: `branches`, `tags`, `paths` with `!`, `[skip ci]` including in a squash title, and more than three tags at once (no runs, no deliveries).
  - Pull request activities: `labeled` once per label, drafts, and `closed` with `merged`.
  - Forks: first-time against known contributor.
  - Planning: eight real-world files (Node, CodeQL, Python matrix with `include`, `exclude` and `max-parallel`, Docker, Dependabot, preview, stale, dynamic matrix) planned as GitHub documents or were refused by name.
- **The gate:**
  - A paths-filtered required check stays expected.
  - A job skipped after a failed need passes, as GitHub's page says.
  - Re-run, run deletion, ruleset added or removed, pending concurrency, and a dispatched run all gave the right state.
  - REST and GraphQL agreed everywhere.
- **Concurrency:** `cancel-in-progress` with an `always()` job holding the group, pending runs, a re-run of an old run cancelling the new one, deleting a two-week-old holder, and a merge queue with one shared group (it churned and neither crashed nor stuck).
- **Limits:** the 6-hour job, the 35-day run, 30 days and 50 re-runs, 409 on cancelling a finished run.
- **Dispatch:** `gh workflow run` with inputs and refusals, a job's token dispatching both kinds, `return_run_details`.
- **Job tokens:** read-only for a fork's pull request across 12 writes over REST, GraphQL and git; 401 once the job ends; other private repositories 404; workflow-file pushes refused by branch, by tag, under a revert, by mode change and by symlink.
- **Logs and artifacts:** bytes back as told, the archive identical after a reload, a name taken once per attempt, expiry 410, `gh run view --log-failed` and `gh run download`.
- **Saved logs:** five save-and-load round trips to identical bytes (up to 746 events, after clock jumps, 50 re-runs and the queue), with matching reads.
- **Kept memory:**
  - A refused push leaves no object (the API answers 422 and 404, git "not our ref").
  - Old commits stay readable after a force push or a deleted branch.
  - A deleted and remade repository is empty.
  - A fork has no runs or checks.
  - 133 reads were identical between a long-lived twin and a fresh load after hostile git traffic.
- **Webhooks:** the order within an event as documented, and the payload fields of `workflow_run` and `workflow_job` in each state.
- **Lists:** paging without duplicates or gaps under eleven filters, and no 500 from 41 malformed requests.

## Not looked at

- Webhooks to an App (only a repository's own hook), their permission filtering, signatures, faults and disorder.
- The `2026-03-10` REST version, rate limits, and who sees the runs of a private repository.
- Deleting a fork under a run (the persona's token lacked the scope).
- `rerequestCheckSuite`, step-level reads, and `Workflow.runs` over GraphQL beyond one query.
- Large artifacts in the blob store across a reload with another blob directory.
- Performance at scale, the test suites themselves, and anything that needs a capture.
- Two things that couldn't be settled against GitHub: whether `repository_dispatch` `types` take globs (the twin matches exactly), and whether a job's token may write under `.github/workflows/sub/` (the twin allows it).
