# Checks and statuses over REST and GraphQL

> How the twin serves milestone 5 over both APIs: the operations and fields built so far, where each value comes from, who may read and write, what is believed and what is refused. [domain-checks.md](domain-checks.md) is the model; later cards (143 to 146) extend this file.

Checks and statuses are an API surface, independent of who produces them: nothing here assumes GitHub Actions or any CI. A CI system (a future Buildkite twin, an Actions runner, a script) produces the same events by calling the same API a consumer reads. Nothing is captured yet: every rule below is **believed** from GitHub's pinned descriptions in `specs/github/` and its docs, until card 147 records them.

```mermaid
flowchart LR
  ci["any CI: a user's token,<br/>or an App with statuses:write"] -- "POST /statuses/{sha}" --> cmd[command handler]
  seed["seed / story builder<br/>w.Repo(..).Status(sha, ctx)"] --> ap[append]
  cmd --> ap["append status_posted"]
  ap --> proj["prproj: commit_statuses"]
  proj --> comb["prproj.Combine<br/>latest per context, state"]
  comb --> rest["GET /commits/{ref}/status"]
  comb --> gql["Commit.status"]
  proj --> list["GET /commits/{ref}/statuses<br/>newest first"]
```

## The GraphQL rollup (card 142)

`Commit.statusCheckRollup` combines the latest status per context with the latest run per name in each suite. `PullRequest.statusCheckRollup` follows the current head, not the previous head or a test merge. A commit with nothing reported has a null rollup. `TestConsumerReadsRollup` posts both kinds of reports through REST and checks the GraphQL view through state changes and a retry.

`contexts` pages statuses first, then runs. The counts describe the whole connection, not one page. Completed runs count by conclusion; other runs count by status. See [the state rules](domain-checks.md#derived-state). Two unresolved cases return `NOT_IMPLEMENTED` for `state` without preventing reads of the contexts or counts: a status error alongside another failing context, and a stale run when its treatment changes the verdict.

`Commit.checkSuites` leads to the App, runs and annotations. In `CheckRunFilter`, `statuses` overrides `status`. The twin refuses an empty `statuses` list or a nonpositive `appId` rather than silently returning all runs. `CheckSuite.creator` is the user who triggered the push, not necessarily the commit author. A rerequest doesn't replace the creator. The schema requires a User for a non-null result, so the twin explicitly refuses the field for a bot trigger until that case is observed. App runs have no Actions steps or workflow run. `isRequired` belongs to card 144. The node prefixes for runs (`CR_`), suites (`CS_`), status contexts (`SC_`), combined statuses (`S_`) and rollups (`SCR_`) are believed. Cross-API agreement tests and the [CLI differential](server.md#gh-against-the-lab-github-and-the-twin) do not replace a capture of a populated rollup.

## Check suites over REST (card 141)

A suite groups one App's runs on one repository commit. Read it at `GET /repos/{owner}/{repo}/check-suites/{id}`, or list a ref's suites at `GET /repos/{owner}/{repo}/commits/{ref}/check-suites` with optional `app_id` and `check_name` filters. Its status and conclusion come from its runs, not a separate CI report. See [derived state](domain-checks.md#derived-state) for the believed conclusion precedence.

- A push can create a queued suite before the App has reported any runs. A repository admin can turn this off per App with `PATCH /repos/{owner}/{repo}/check-suites/preferences`, for example `{"auto_trigger_checks":[{"app_id":123,"setting":false}]}`. This changes future pushes, not existing suites.
- An installation with `checks:write` can still `POST /repos/{owner}/{repo}/check-suites` with a `head_sha`, or let its first check run establish the suite.
- The owning App or a user with write access can `POST` to `check-suites/{id}/rerequest` or `check-runs/{id}/rerequest` under the repository. The suite returns to `queued` without a conclusion. Existing runs keep their results; the twin does not run CI. The twin accepts a rerequest only for a completed suite or its latest completed run of a given name. It refuses to reset an active suite, repeat a pending rerequest or rerequest a superseded attempt. These are limits of the model, not observed GitHub refusals.

## Check runs over REST (card 140)

Use the [base world's CI App](base-world.md) to report a check on a pull request's head. A commit status can come from a user; a check run belongs to an App. Only an installation with `checks:write` can create one, and only the same App can update it.

1. Look up existing runs with `GET /repos/{owner}/{repo}/commits/{ref}/check-runs`. Filter by `check_name` and `app_id` so another App's identically named run doesn't count. Percent-encode slashes in a ref (for example `feature%2Fbuild`). Use `status` to narrow the lifecycle state and `filter=all` to include earlier attempts instead of just the latest.
2. If there is no run, `POST /repos/{owner}/{repo}/check-runs` with `name`, `head_sha` and `status`. The first run creates its App's implicit suite for that commit. A new head needs a new run.
3. Update the run with `PATCH /repos/{owner}/{repo}/check-runs/{id}`. A conclusion completes it; completing it requires a conclusion. When sending `output`, include `summary` even if it is the empty string (as in the pinned in-progress example). Each request can append up to 50 annotations in `output.annotations`. Don't resend earlier batches. The twin returns `501` before writing if it can't build an annotation's `blob_href` because its path isn't a file at the head commit. An explicitly empty `check_name=` filter is also unmodelled.
4. Read it back with `GET /repos/{owner}/{repo}/check-runs/{id}`, its annotations at the same path plus `/annotations`, or its peers at `GET /repos/{owner}/{repo}/check-suites/{suite_id}/check-runs`.

Both REST versions read the same `check_run_created` and `check_run_updated` history. An unfinished run reads as completed with conclusion `stale` after 14 days on the simulated clock; reading it doesn't append an event. The twin refuses to model eviction at the 1000-runs-per-name limit. See [the domain model](domain-checks.md) for IDs, permissions and open questions.

## Commit statuses (card 139)

**The event.** `status_posted` (repo, sha, state, context, description, target URL) lives in `prdomain` ([events_status.go](../internal/eventlog/prdomain/events_status.go)), not a checks domain of its own, because it needs the repository's git store to know the SHA is a commit of it. It records the cause only: the combined state and the latest status per context are computed by the projection ([apply_status.go](../internal/projection/prproj/apply_status.go), `prproj.Combine`). Its check: a user needs write on the repository; an App's bot needs its installation's `statuses` at write (its other permissions don't count); the state is one of `error`, `failure`, `pending`, `success`; the context is not empty; the SHA is a commit of the repository; at most 1000 statuses per SHA and context, contexts compared ignoring case (`ErrStatusLimit`). A status doesn't bump a pull request's `updatedAt` (C9). The story builder posts one with `w.Repo("acme/api").Status(sha, "ci/build").By("alice").Pending()`. The base world has three on `acme/api#3`'s head (`rework-config`), by Bob: `ci/build` pending then success, `ci/lint` failure.

**REST** ([service_status.go](../internal/github/rest/service_status.go)), both API versions:

| Operation | Behaviour |
| --- | --- |
| `POST /repos/{o}/{r}/statuses/{sha}` (`repos/create-commit-status`) | 201 with the status and `Location: …/statuses/{sha}`. `context` defaults to `default`. Needs `repo:status` (or `repo`) on a classic token, `statuses=write` on an installation. A user without push: 404 on a private repository; on a public one GitHub's wording isn't known, so a named 501. Archived: 403. An unknown SHA: 422 `No commit found for SHA: x`. A branch name or abbreviated SHA in the path: 501 (C8). The 1001st status of a context: 422 `Validation Failed` with a `custom` error on `context`. A body the description refuses (an unknown state): 501, as elsewhere. |
| `GET /repos/{o}/{r}/commits/{ref}/statuses` (`repos/list-commit-statuses-for-ref`) | Every status of the commit, newest first, by ID; `ref` a SHA, branch or tag; paged with `Link`. |
| `GET /repos/{o}/{r}/commits/{ref}/status` (`repos/get-combined-status-for-ref`) | `state`: `failure` if any latest status is `error` or `failure`, else `pending` if any is pending or there are none, else `success`. `statuses`: the latest of each context, newest first (C10), as `simple-commit-status` (no `creator`), paged by `per_page`/`page` with no `Link` (the description declares none). `total_count` counts contexts. `repository` is the minimal repository; `commit_url` and `url` are API URLs. |

A status's fields: `id` its event's sequence; `node_id` `SC_` in the repository (C11); `url` the commit's statuses; `avatar_url` its creator's (an App's avatar for its bot); `created_at` = `updated_at`, as statuses never change; `creator` the simple user. `required` (on combined entries) waits for card 144 and is not served.

**GraphQL** ([resolver_commit_status.go](../internal/github/graphql/resolver_commit_status.go)):

- `Commit.status`: null for a commit with no status (C3); else a `Status` with `id` (`S_`, keyed by the repository and SHA, C11), `state` (as REST's combined state, upper case), `contexts` (the latest per context, REST's combined order) and `context(name:)` (ignoring case; null if none), and `commit`.
- `StatusContext`: `id`, `state`, `context`, `description`, `targetUrl`, `avatarUrl(size:)` (with the size, default 40), `creator`, `createdAt`, `updatedAt`, `commit`.
- Not implemented: `Status.combinedContexts` (the rollup's connection, card 142), `StatusContext.isRequired` (card 144), and `node(id:)` for `SC_` and `S_` IDs.
- An installation token needs `statuses` read for `Commit.status` and to see a `Status` or `StatusContext`, as REST's reads.

**Agreement.** The `commit statuses` entity compares REST's combined statuses with `Status.contexts`, and `commit combined status` its state, SHA and count with `Commit.status`, declaring that GraphQL's is null where REST's is pending with none. Both are in the `pulls` shard. The newest-first list has no GraphQL counterpart.

**Workflow.** `TestConsumerGatesOnCommitStatus` ([status_workflow_test.go](../internal/server/status_workflow_test.go)): a CI posts pending on two contexts, then success and failure, then reruns the failure; a gate reads REST's combined state and history and GraphQL's `Commit.status`, which agree.

**For card 147 to capture:** every body shape above (a status, the combined status and its `url`, `avatar_url` for a user and an App); the `X-Accepted-OAuth-Scopes` of the three operations; a read-only user's refusal on a public repository and its wording; the 1001st status's error; an unknown, an abbreviated SHA and a branch name in `POST /statuses/{sha}` (C8); whether the combined status sends `Link`; the combined order (C10); `Commit.status` for a commit with none (C3); the `SC_` and `S_` prefixes (C11); `avatarUrl`'s URL with its default size.
