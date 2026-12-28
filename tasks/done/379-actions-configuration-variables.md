# 379: Configuration variables of repositories and organisations

Depends on: 325

## Goal

`gh variable set`, Terraform and a backend read and write GitHub Actions' configuration variables of a repository and of an organisation over REST, as on GitHub.

## Context

[GitHub Actions](../../docs/actions.md#later) names variables among the settings that are stored and read back. No capture: the pinned descriptions, the pages of `docs.github.com` and gh's source, each rule labelled by [how sure it is](../../docs/labels.md), in a doc of its own, [Actions configuration](../../docs/actions-config.md).

## In scope

- The 15 operations of `actions/variables` that aren't an environment's, in both versions: a repository's five, an organisation's five with `visibility` and its selected repositories (four), and the organisation's variables that a repository can read.
- Events, the projection, the names' rules, the 409s and 422s, who may.
- The scope rules, the counts and a capture task.

## Out of scope

- The `vars` context (380), secrets (381), an environment's variables (the deployments agent's environments aren't in main).

## Done when

- [x] Each operation answers as documented, or refuses by name what no page says.
- [x] A saved log replays to the same answers.
- [x] `mise run verify` passes.

## Outcome

**Built.** The 15 operations of a repository's and an organisation's configuration variables, in both REST versions: five event types of `orgdomain` (`actions_variable_created`, `_updated`, `_deleted`, `_repository_added`, `_repository_removed`), one table of the projection that secrets will share, and `orgproj.Reader.ActionsFor`, which is what a repository's workflows have (its organisation's by visibility and plan, under its own). The rules, each with what it rests on, and eight open questions V1 to V8: [Actions configuration](../../docs/actions-config.md), a new doc, so that it doesn't meet the cards on `docs/actions.md` that are in flight.

**Nothing is captured.** Documented: names, upper case, limits, visibilities, the Free plan, precedence, scopes, permissions, the statuses of a success and the 409 of selected repositories. From gh's source: the 409 for a name that is taken. Believed or remembered: every other refusal's status and words.

**Refused by name** (501), where no page says the answer: an empty value, a value over 48 KB, more variables than the limit, `selected_repository_ids` with another visibility than `selected`, a selected repository that isn't the organisation's.

**Decisions**

- **Whoever can write to a repository** may read and write its variables, as the pages say, not only who administers it.
- **An App's permissions** are `actions_variables` and `organization_actions_variables`, from memory: the pinned description's `app-permissions` has neither (V6).
- **The base world's organisation is on the Free plan**, so its private repositories read none of its variables: documented, and worth knowing for a seed.
- **`updated_at` moves with the selected repositories** (V3).

**Scope.** `actions/variables` is in milestone 9: 15 in, an environment's 5 later; the counts in `milestones-scope.md` moved (36 to 51 in, 5 to 10 later, 636 to 616 in none).

**The agreement suite** selects, samples and skips as before: the six reads are in `checkRESTUnmatched` with a reason (GraphQL has none), the nine writes are sent by `TestVariablesReadBack`, and the five types have bump cases that expect nothing.

**Deferred.** The `vars` context (380). An environment's variables: environments aren't in main. [The capture](../backlog/capture-actions-config.md) is new in the backlog.
