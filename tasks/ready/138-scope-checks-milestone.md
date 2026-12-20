# 138: Scope and model milestone 5, checks and statuses

Depends on: 131

## Goal

Milestone 5 (checks and statuses) is scoped, modelled and carded, as card 047 did for milestones 1 to 4 and card 089 for issues: a scope section in [milestone scopes](../../docs/milestones-scope.md) generated from `internal/scope`'s rules, a domain doc, and numbered implementation cards in `ready/` that take it to 100% for reads and writes.

## Context

Decided 2026-12-20: checks and statuses are their own milestone after pull requests ([milestones](../milestones.md) row 5). The backlog idea checks-domain is folded in here:

- Commit statuses and check runs: `Commit.statusCheckRollup` and its `contexts` (`StatusContext`, `CheckRun` with its suite and workflow run), `Commit.status`, `checkSuites`, and REST's `commits/{ref}/status`, `statuses`, `check-runs` and `check-suites`. Card 041 left them "not implemented", and they are what keeps gh's default `gh pr view`, `gh pr view --comments`, `gh pr checks` and `gh pr status` from working against the twin ([server](../../docs/server.md) "Pointing gh at the twin"). A pipeline that gates on CI reads them too.
- `gh pr status` also needs `Query.search` (`viewerCreated`, `reviewRequested`) and `PullRequest.baseRef { branchProtectionRule { requiresStrictStatusChecks } }`. Decide where each belongs (milestone 5, milestone 6's branch protection, or search).

The human authorised the main session (2026-12-20) to add cards to `ready/`, so this card writes the implementation cards there directly.

## In scope

- **Scope:** the REST operation groups (statuses, checks: runs, suites, annotations, rerequest; combined status; what of Actions' workflow runs a check run points at) and GraphQL types, fields and mutations (`createCheckRun`, `updateCheckRun`, `createCheckSuite`, `rerequestCheckSuite`, `updateCheckSuitePreferences`, the rollup and its `contexts`), each in, later or out with a reason, as rules in `internal/scope` with `docs/scope/` regenerated. Who may write: statuses need push access; check runs and suites need a GitHub App (check what the twin's App personas can express; a PAT is refused).
- **Model:** a `docs/domain-checks.md` in the shape of [domain-pull-requests](../../docs/domain-pull-requests.md): entities, the causes as events (who may cause them), derived state (the combined state, the rollup's state, conclusion precedence, a suite's status from its runs, the latest status per context, `isRequired` once milestone 6 exists), REST against GraphQL, visibility, `updatedAt`, ordering and pagination, and open questions. Use GitHub's pinned specs in `specs/github/` and its docs; check `captures/` for anything already recorded; label unrecorded rules **believed**.
- **Cards:** numbered from 139, in dependency order, each small enough for one implementer session (precedent: cards 089 to 115 for issues and git, 119 to 137 for pull requests), plus a capture card (`Needs test org:`) and a final milestone check card. Each card names its Done-when, the docs it updates, and the consumer workflow test and contract it adds. Fold in or link the backlog ideas that belong (search the backlog).
- Update [milestones](../milestones.md) row 5 (carded, the card range) and link the new doc from AGENTS.md's Docs list.

## Done when

- [ ] Scope rules and `docs/scope/` regenerated, the scope section written; `docs/domain-checks.md` written and linked; cards 139 onwards in `ready/`; milestones row 5 updated; `mise run verify` passes; fidelity 0 unexplained.
