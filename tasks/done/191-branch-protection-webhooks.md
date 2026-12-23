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

- [x] A workflow test: an owner protects a branch, changes one setting and removes it; the deliveries validate against the schema, and `rule` agrees with REST's and GraphQL's reading of the rule.
- [x] An App without Administration gets nothing and can't subscribe.
- [x] Registered in `cmd/contracts/main.go`.
- [x] Its row in `docs/webhooks.md`, and a link from the branch protection doc.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with any of 184 to 190.

## Outcome

An App with Administration: read is told of a branch protection rule `created`, `edited` and `deleted`. Everything about GitHub here is believed: from the pinned schema, GitHub's docs and the published samples (S12). How it works is in [webhooks](../../docs/webhooks.md#payloads). It was the last family of the App's slice, so `unbuilt`, the rule for a family without its card, is gone.

**Built**

- `webhook/family_branch_protection_rule.go` and `rest/payload_branch_protection_rule.go`. The rule is made from `prproj.BranchRule`, which GraphQL's fields are made from too. `changes` is the difference between the rule rendered before the edit and after.
- `created_at` and `updated_at` of a rule in the projection, which no API shows, and `prproj.Reader.RuleState`, a rule by its pattern for no viewer.
- Tests: `TestProtectionRuleWebhooks` (the contract), `TestProtectionRuleWebhookAudience` and `TestProtectionRuleWebhooksWithheld`. The first compares every member of `rule` that either API has with both, as the installation reads them, and a deleted rule with the reading just before. It was tried by breaking four members, each of which failed it.

**All 28 fields of `rule` are sent.** What no API or setting gives, and why it has the value it has:

- `merge_queue_enforcement_level` and `required_deployments_enforcement_level` are `off`, and `authorized_actors_only`, `require_code_owner_review`, `authorized_dismissal_actors_only`, `require_last_push_approval` and `create_protected` false: true, as the twin refuses a rule with any of them.
- `ignore_approvals_from_contributors` is false, and the approving count 1 where no pull request is required: every published sample's (W65).
- A level is `everyone` under a rule that includes admins (W64).

**Left out**, in `omitted.txt`: `enterprise`; `changes` when an edit changes none of the eleven settings the schema names there, such as the number of approvals (W61); and each member of `changes` that the edit didn't change.

**Withheld, by name**: an edit that changes nothing the payload shows, as of the bypass list (W62); a branch renamed with its rule (W63); a rule that lets only some force push (W64); one that says who may push, which the domain refuses today (W65). The new questions, W61 to W67, are in the [capture idea](../backlog/capture-app-webhooks.md).

**Not tested**: a rule written over GraphQL. Its mutations aren't built ([177](../ready/177-graphql-protection-mutations.md)). They will record the same three events, so nothing is to be added here for them.

**Tests changed**: no existing expectation.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 175** (push restrictions): a rule with `pushers` is `withheld` by a guard in `branchProtectionRulePayload`, and `authorized_actor_names` is always empty. A user's login is settled by the samples; a team's and an App's name aren't (W65). `create_protected` follows `block_creations` already.

**For card 177** (GraphQL's mutations): have its workflow test read a delivery too. A pattern changed alone is an `edited` with no `changes`, and `bypassForcePushActorIds` makes a rule whose deliveries are `withheld` (W64). An update that changes nothing should append nothing, as the card says, or it owes a `withheld` one.

**For card 192**

- `acme/ledger` is private and `acme` is on Free in the `app-reviewer` story: protecting `main` is a 403 until an `org_plan_set` puts `acme` on Team.
- The reviewer App has no Administration, so it hears nothing of rules, and needn't: a merge that is refused says why.
