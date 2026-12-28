# 371: Environments over REST

Depends on: 370

## Goal

An administrator's tooling (Terraform, a set-up script) can make a repository's environments, say what protects them and which refs may deploy to them, and read them back; a deployment makes the environment it names.

## Context

The second part of [deployments](../../docs/domain-deployments.md#environments). Nothing can be captured: implement from the pinned specs and GitHub's documentation, label every rule believed, refuse by name what no source settles. What a workflow's job does with an environment is the next card's.

## In scope

- Events `environment_configured`, `environment_deleted` and `deployment_branch_policy_created`, `_updated`, `_deleted`; an environment made by the deployment that names it first.
- REST `repos/get-all-environments`, `get-environment`, `create-or-update-environment`, `delete-an-environment`, and the five operations of `deployments/branch-policies`; both API versions.
- Which plan has which protection for a private repository.

## Out of scope

GraphQL's `Environment` (backlog), custom protection rules, environment secrets and variables, `can_admins_bypass`, and anything a job does.

## Done when

- [x] `TestEnvironments` (rest) passes: made by a deployment, configured, said anew, name patterns, deleted, who may do which.
- [x] docs/domain-deployments.md has the rules with their sources and open questions.
- [x] The scope rules and tables have the operations.
- [x] `mise run verify` passes.

## Outcome

Environments are served over REST from five events in `prdomain`, and a deployment, or a status that renames one's environment, makes the environment it names if the repository has none of that name (ignoring case, as GitHub's names do). The rules are in [docs/domain-deployments.md](../../docs/domain-deployments.md#environments).

- **REST**: the four operations of `deployments/environments` and the five of `deployments/branch-policies`, both versions. An environment's body is written past the encoder (its `protection_rules` are an anyOf of three objects), as a branch's protection is.
- **Plans**: for a private repository, reviewers and wait timers need Enterprise and deployment branches Team or Enterprise (documented). What GitHub answers for a protection the plan lacks isn't known, so it is refused by name.
- **Believed, all of it**: the pinned description, and GitHub's pages read on 2026-12-28. Open questions DP13 to DP16 are added to the doc and to `tasks/backlog/capture-deployments.md`'s list.
- **Refused by name**: every 422 of a write (GitHub's words aren't recorded): a reviewer who can't read the repository or is nobody, more than six reviewers, both policies or neither, a wait over 30 days, a name pattern the environment has already (GitHub's 303); any environment of a private repository on Free, of a user's private repository, or of an organisation whose plan isn't told; a write by someone who sees a public repository and doesn't administer it; an environment whose reviewers include a team the viewer can't see. `can_admins_bypass` and custom protection rules aren't served.

**Decisions**, recorded in the doc:

- `PUT` says an environment anew: what its body leaves out the environment no longer has (DP13). If GitHub keeps what is left out, a client that sends only what it changes loses protections here.
- An environment's name patterns go when its policy is no longer `custom_branch_policies` (DP14).
- GraphQL's `Environment` isn't served: `tasks/backlog/environments-graphql.md`. The four reads are in the agreement suite's `restUnmatched` with that reason.

**The card changes what the agreement suite selects**: four `restUnmatched` lines, a writes test over REST alone (`TestEnvironmentWritesReadBack`), and five bump cases. The privacy lab (`internal/github/hidden`) has an environment with reviewers and a name pattern in each repository, and two marks.

**Nothing reads the protections yet**: no job waits for a reviewer or a timer, and no ref is refused. That is card 372.
