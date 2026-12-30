# 411: GitHub's people, Apps and pushes by `/__control`

Depends on: 409

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A script with only an HTTP client can set up any world that the GitHub twin can hold.

## Context

[Setting a world up](../../docs/one-state.md#setting-a-world-up), and [a push without git](../../docs/one-state.md#a-push-without-git). About 215 of GitHub's 252 writes have an API operation already. What hasn't: accounts, organisations' creation and plan, Apps, personal tokens, spam flags, two-factor, package settings, download counts.

## In scope

- `PUT users/{login}`, `orgs/{login}`, `apps/{slug}`, `apps/{slug}/installations/{account}`. An App's answer has its private key (`internal/appkey` makes one from the slug).
- `POST repos/{owner}/{repo}/push`.
- Package access, links and download counts, one endpoint each.
- Go through what no API operation causes, and say of each: an endpoint, or not wanted.

- `control.Routes` are whole paths: `users/{login}` needs patterns, as `http.ServeMux` has them. You make them, for [412](../ready/412-buildkite-npm-control.md) too.

## Out of scope

- Anything that one reasonable API call does.

## Done when

- [x] A test sets up, over HTTP alone, an organisation with two people, an App with a webhook, a repository with a workflow, and a pull request, and the App hears of its review.

## Outcome

**A script with an HTTP client alone sets a world up**: `TestWorldByRequests`, and the same as commands in [server.md](../../docs/server.md#setting-a-world-up), which has every shape.

### The shape

- **A thing that GitHub has is a `PUT` by its name** (`users`, `orgs`, `apps`, `installations`, `packages`), which makes it or changes it, in the words of GitHub's API. `null` takes away what is under a name, as in a push's files. It answers with the IDs alone, and there is no `GET`: GitHub's API has one. What somebody does is a `POST`: `push`, `request-action`, `actions/job`.
- **The harness names no actor** but in what one person does (`as`). An owner's click is made by the account's first owner (`orgproj.OwnerOf`), so webhooks have a sender.
- **`tokens` are by their own strings**, a user's and an installation's. A script need sign no JWT, which it would have to by the twin's clock.
- **One endpoint for a package**, where the card had one each for access, link and counts: they are one page on GitHub.
- **In Go**: `control.Arranges` decodes a body, and runs one function in one transaction (`engine.Shell.Arrange`): it asks the rows, does writes by whoever does each, and answers. `control.Routes` take `http.ServeMux`'s patterns.

### Every write that no API operation causes

| Write | Where |
| --- | --- |
| `user_created`, `user_email_set`, `user_two_factor_set`, `user_flagged`; `user_profile_changed` for `pronouns` and the time zone; a user's `token_issued` and `token_revoked` | `PUT users/{login}` |
| `org_created`, `org_plan_set`, `org_package_settings_changed`; `org_setting_changed` for the ten settings that `PATCH /orgs/{org}` lacks | `PUT orgs/{login}` |
| `app_registered`, `app_permissions_changed`, `app_webhook_changed` | `PUT apps/{slug}` |
| `app_installed`, `app_installation_changed`, `app_uninstalled`, an owner's `app_installation_suspended` and `_unsuspended`, a bot's `token_issued` with no JWT | `PUT`, `DELETE apps/{slug}/installations/{account}` |
| `commits_pushed`, which git causes | `POST repos/{owner}/{repo}/push` |
| `package_visibility_changed`, `_linked`, `_unlinked`, `_inheritance_changed`, `_access_granted`, `_access_removed`, `_downloads_recorded` | `PUT packages/…` |
| `check_run_action_requested` | `POST repos/{owner}/{repo}/check-runs/{check_run_id}/request-action` |
| `check_run_updated` of a workflow's job | `POST actions/job`, and [runner rules](../../docs/runners.md) |
| `invitation_limits_set`, `workflow_runs_set`, `workflow_runs_dismissed`, `job_token_issued`, faults, consistency, runners | As they were |
| `workflow_run_requested`, `workflow_runs_due`, `workflow_schedule_due`, `workflow_schedules_left_out`, a merge group's three, `webhook_delivery_attempted`, `release_asset_downloaded` | Not wanted: the twin makes them, of a push, the clock, a delivery or a download |
| `merge_queue` in a branch protection rule | Not wanted: a ruleset gives the same queue over REST |
| An organisation that nobody owns, an App's own `client_id` or key, `oauth_client_id`, `no_workflow_runs`, whether members create internal repositories | Not wanted: the lab's, said otherwise (`PUT actions`), or Enterprise Cloud's |

### What changed in the domain

`user_profile_changed` has `time_zone`, and `user_flagged` can be `lifted`: both could be told only once. `github-runner` reports at `POST actions/job` and no longer at `events`.

### For the later cards

- **412**: write a function for `control.Arranges`, as `putUser` is. Buildkite's `tokens` can be the same map, by the token's string.
- **413**: `github-runner` needs no `events` any more. In tests, `client_id` and the key are in the answer of `PUT apps`, where they are told now.
- **416**: an App's first `PUT` makes its key, holding the twin: 0.6 s on a busy machine (load 16), once for each slug and process. All else took milliseconds.

### Least sure of

- **A person joins an organisation by two calls of the API**, the owner's and their own. The rule says so, but it is what a script does most.
- **An App's name, description, homepage, owner and whether it is public** can't be changed once registered: no write says it. They are refused by name.
- **An installation's token never expires**, unlike GitHub's.
