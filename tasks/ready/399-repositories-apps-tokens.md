# 399: Repositories, Apps and tokens

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Repositories, collaborators, stars, Apps, tokens, webhooks' configuration and Actions' settings are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `orgdomain`: `events_repo`, `_template`, `_topics`, `_star`, `_app…`, `_token`, `_repo_webhook`, `_org_webhook`, `_actions_…`, `_workflow_…`, `job_token`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- From [405](../done/405-rules-merges-queue.md#for-the-later-cards): `KnowRules`, `KnowQueues`, `KnowAutoMerges` and `strandsAutoMerge` go with the checks of settings, visibility and plan.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [x] The area's tests are green, over REST and GraphQL.
- [x] None of its state is left in Go maps, but for what 402's and 408's old code reads.

## Outcome

**In short.** Repositories, collaborators and their invitations, stars, topics, Apps, installations, tokens, webhooks' configuration and Actions' settings are checked on the rows: 57 types of write. All 73 red tests of the card are green. The collaborators' invitations were in 398's list too, and are done here.

### The shape

- **Who may** is in `orgproj/may.go`, beside `InRepo` and `InOrg`: `UserOf`, a write that only a person makes; `ownedOrg`, an owner; `orgSetting`, an owner or an App with a permission of the organisation's.
- **Checks**: `check_app.go`, `check_repo.go`, and beside the change where they are short (tokens, own webhooks, Actions' values and settings). What can be said of a payload alone is its `Valid`, or an exported `Check…`, in `orgdomain`.
- **One new thing in the engine, `Module.Objects`**: why a module has something against a write of another's, asked once that one's own check took it. `orgproj` comes before `prproj` and can't ask it, and a repository's settings, its visibility and an organisation's plan are refused for what its branches, rules, merge queues and auto-merges are. `prproj/check_repo.go` says so, in one place. It replaces five callbacks (`KnowBranches`, `KnowRules`, `KnowQueues`, `KnowAutoMerges`, and `KnowRunsNotStarted` with 406). That settings are valid at all is checked there too, for the order in which a consumer hears of them.
- **No follow-up and no deadline** in the area. What a write leaves elsewhere (a removed collaborator's assignments, a fork's branches) were systems already.

### What went

The old checks, with the maps of stars, subscriptions, tokens, webhooks, Apps' settings, variables, secrets, and whether Actions is on; the callbacks above, `OnUnassigned`, `OnApplied`, `OnRepoDeleted`; in `prdomain`, the auto-merges that wait and who moved a branch. Tests that asked those maps ask `InRepo`.

### How we know

- **Beside main**: a script sent both the same random writes of the area, by people, bots, installations and the harness, with others' (blocks, members, settings, rules, queues, auto-merges) as main took them, and compared every answer, number and `next_due`, and the reads of five viewers. In the last 67 runs, with 3,800 writes taken and 13,700 refused, nothing differed. Before that: that an archived repository is named as the write spells it, and not as it is called (`RequireLive`, 396's words), and the next point.
- **Mended**: a variable, a secret or Actions' policy told the same selected repository twice broke main's twin for good. It is now selected once.
- **A token of a job that is revoked** acts no more: the thin path had it revoked for reads alone.

### Changed

- **A repository's name that can't be one** is an unknown repository (398 settled it in `InRepo`).
- **The clock after `repo_created`**: over the API it steps until the repository is set up, as on main (`twin.Writer`). Over `/_twin/events` it steps once, where main steps twice. That door goes with 413, so nothing is done about it.
- **`gh_config_test.go`** no longer reads the saved log. No answer of the API was changed in a test.

### For the later cards

- **402 and 408**: of the area, the old `orgdomain.Domain` still has repositories with their collaborators and invitations, Apps, installations, the workflows' token's permissions and jobs' tokens, as `prdomain`'s and `pkgdomain`'s old code asks for them. All go with it.
- **411**: `orgdomain.AppRegistered.CheckSettings` and `CheckNames` are what `PUT apps/{slug}` can be refused for.
- **408**: `ReservedActorID` is asked in `orgproj`'s `Check`, for users, organisations and Apps.
