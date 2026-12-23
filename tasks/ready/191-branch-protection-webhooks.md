# 191: `branch_protection_rule` webhooks

Depends on: 182, and the branch protection cards (166–179) that model a rule and its creation, change and deletion

## Goal

An App with Administration read learns that a branch's protection was made, changed or removed.

## Context

The payload's `rule` (`webhooks_rule`: 28 fields, enforcement levels `off`, `non_admins`, `everyone`) is neither REST's protection object nor GraphQL's `BranchProtectionRule`, but should render from the same model. Read the branch protection doc those cards wrote before starting: the events' names there win.

## In scope

- `created`, `edited` with `changes`, and `deleted` with the rule as it was, caused over REST, GraphQL and the seed.
- A field whose level or default the model or the docs don't settle is left out with its reason, or the delivery is `withheld` if GitHub's schema requires it and nothing gives it.

## Out of scope

`branch_protection_configuration`, `repository_ruleset`.

## Done when

- [ ] A workflow test: an owner protects a branch, changes one setting and removes it; the deliveries validate against the schema, and `rule` agrees with REST's and GraphQL's reading of the rule.
- [ ] An App without Administration gets nothing and can't subscribe.
- [ ] Registered in `cmd/contracts/main.go`.
- [ ] Its row in `docs/webhooks.md`, and a link from the branch protection doc.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with any of 184 to 190.
