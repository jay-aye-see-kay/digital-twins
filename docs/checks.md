# Checks and statuses over REST and GraphQL

> How the twin serves milestone 5 over both APIs: the operations and fields built so far, where each value comes from, who may read and write, what is believed and what is refused. [domain-checks.md](domain-checks.md) is the model; later cards (140 to 146) extend this file.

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
