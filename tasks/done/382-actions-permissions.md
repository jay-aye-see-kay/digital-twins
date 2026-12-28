# 382: Whether Actions is on, for a repository and an organisation

Depends on: 325, 379

## Goal

GitHub's "Actions permissions" of a repository and of an organisation are read and set over REST, and decide what they decide on GitHub: where Actions is turned off, no workflow runs.

## Context

[GitHub Actions](../../docs/actions.md#later) leaves the settings for later, but for [a token's defaults](../../docs/actions.md#job-tokens), which card 325 made real. Terraform's `github_actions_repository_permissions` and `github_actions_organization_permissions` write these. No capture: the pinned descriptions and GitHub's pages, in [Actions configuration](../../docs/actions-config.md).

## In scope

- `GET` and `PUT` of `/repos/{owner}/{repo}/actions/permissions` and `/orgs/{org}/actions/permissions`, and the organisation's selected repositories (four operations), in both versions.
- `enabled` and `enabled_repositories`, which the twin's own start of runs obeys.
- What the twin can't model the effect of is refused by name: `allowed_actions` other than `all`, `sha_pinning_required`.

## Out of scope

- The selected actions, the access of other repositories' workflows, a private repository's fork settings and the self-hosted runners' settings: they stay "not implemented", each with its reason in the doc.
- Retention and fork approvals (383).

## Done when

- [x] Turning Actions off for a repository, or for it by its organisation, starts no run there, and turning it on starts them again.
- [x] Each operation answers as documented, or refuses by name.
- [x] `mise run verify` passes.

## Outcome

**Built.** Eight operations in both REST versions: a repository's `actions/permissions` and its organisation's, and the organisation's selected repositories. Three event types of `orgdomain` (`actions_permissions_set`, `actions_repository_enabled`, `actions_repository_disabled`). **The setting is real**: `orgdomain.Domain.StartsRuns`, which every trigger asks, is false where Actions is off, so no push, pull request, schedule or other event starts a run there (`TestActionsOffStartsNoRun`), and the domain and the projection agree on it after every event of a story. The rules and V15: [whether Actions is on](../../docs/actions-config.md#whether-actions-is-on).

**The default workflow permissions were real already** (card 325): a job's token is worked out from them as it is given. Nothing to add.

**Refused by name** (501)

- `allowed_actions` other than `all`, and `sha_pinning_required`: the twin runs no action, so a stored policy would decide nothing while reading back as if it did. The selected actions' four operations stay without a row for the same reason, with the access of other repositories' workflows (2), a private repository's fork settings (4) and where self-hosted runners may be used (6): the doc lists them.
- Turning Actions on in a repository that its organisation's policy has off; reading or changing the selected repositories of a policy that isn't `selected`; dispatching a workflow where Actions is off. Each is documented to be impossible, and no page says the answer.

**Decisions for the owner**

- **`allowed_actions` is refused rather than stored.** Terraform's `github_actions_repository_permissions` with `allowed_actions = "selected"` gets a 501 by name. Storing it, as `can_approve_pull_request_reviews` is stored, would be the other choice.
- **A dispatch where Actions is off is a 501**, where GitHub very probably has a 4xx of its own.

**One line outside my files**: `service_dispatch.go` asks `s.actionsOn` before a workflow dispatch.

**Scope.** Milestone 9 is at 74 in, 15 later; 588 in none.

**The agreement suite** selects, samples and skips as before: three reads in `checkRESTUnmatched`, five writes sent by `TestActionsEnabledReadBack`, bump cases that expect nothing.

**Deferred.** Retention and fork approvals (383). Steps 10 and 11 of [the capture](../backlog/capture-actions-config.md).
