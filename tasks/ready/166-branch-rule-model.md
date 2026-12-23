# 166: Branch protection rules, keyed by pattern

Depends on: none

In parallel with: nothing. Every other milestone 6 card builds on it.

## Goal

A repository's protection is one rule per pattern, wildcards included, and every read and gate the twin has today asks for the branch's **effective rule**. The two half-rule events are gone. Nothing a consumer sees of an exact-name rule changes.

## Context

The model is decided: [the rule](../../docs/domain-branch-protection.md#the-rule) (matching, precedence, the table of `File.fnmatch` answers) and [causes](../../docs/domain-branch-protection.md#causes) (the three events, the JSON, the migration, the plan). Read both in full first. Today: `review_rule_set` ([events_repo.go](../../internal/eventlog/prdomain/events_repo.go)) and `branch_checks_rule_set` ([events_rule.go](../../internal/eventlog/prdomain/events_rule.go)), kept as `rs.rules` and `rs.checksRules` by branch name in `state.go` and as four tables in the projection ([apply_rule.go](../../internal/projection/prproj/apply_rule.go), `read_rule.go`, `gate.go`, `decision.go`, `apply_repo.go`).

## In scope

- **`prdomain`**: `ProtectionRule` and its actor list type; `branch_protection_rule_created`, `_edited`, `_deleted`; a matcher in its own file, table-tested with the doc's answers; `effectiveRule(branch)`, pure over the rules, shared with the projection. Everything reading `rs.rules[branch]` or `rs.checksRules[branch]` asks it: the merge gates, `decision`, `moveHead`'s stale dismissal, `protected`, `events_pr.go`'s base change, renames. The branch needn't exist.
- **Refusals by name**: `ErrProtectionUnmodelled` for every setting not built yet, from **one list** in one place (`conversations`, `signatures`, `linear_history`, `enforce_admins`, `lock`, `fork_syncing`, `pushers`, `block_creations`, `force_pushes`, `force_pushers`, `deletions`, and in reviews `code_owners`, `last_push`, `dismissers`, `bypassers`), which later cards shorten; and the other cases the doc lists. Actor lists are validated (they exist, the owner is an organisation) before the setting is refused.
- **The plan**: `orgdomain` keeps `org_plan_set`'s name. `ErrProtectionPlan` for a private repository of a `free` organisation, by name for a user's private repository; making a repository private or lowering the plan over a rule, by name (B5). `acme` is on Free in the base world and `acme/shop` is private, so the app-writers story gets an `org_plan_set` to `team` as its **last** event, which moves no sequence number; tests that set a rule on another private repository set the plan first.
- **Projection**: one feature. Rules, checks and actor lists in tables; the effective rule of a branch computed in the tick for every branch a rule may match, so SQL that joins by branch keeps working; pull requests re-gated when a rule is made, edited or deleted, a branch is made, renamed or retargeted.
- **Migration**: both old types, their payloads and handlers deleted; `internal/world/base.jsonl`, the stories, the lab chapters (`internal/fidelity/lab`), test JSON and `/_twin/events` examples in docs regenerated or rewritten, one event for one event, so no ID or SHA moves. `RequireReviews` and `RequireChecks` in `internal/story/pr.go` stay and emit the right one of the three; an approvals of 0 with nothing else on (as the lab's `merge_ok.go` and `merge_gate.go` say "removed") is `_deleted`.
- **Existing reads take patterns**: GraphQL `pattern`, `matchingRefs` (refs whose effective rule it is), `Repository.branchProtectionRules` in creation order, `Ref.branchProtectionRule`, `isRequired`; REST's `protected`, `protection` and `protected=` filter. The rule's database ID is the created event's sequence, as now.

## Out of scope

Any new setting, any write over the APIs, updates over the refs API and `git push`.

## Done when

- [ ] The matcher passes every row of the doc's table. Exact over wildcard, the older wildcard, a rule for a branch made later, a rename onto and off a wildcard are tested in the domain and the projection, with the existing test that both agree after every event.
- [ ] Workflow test `TestConsumerReadsAWildcardRule` in `internal/server` (a rule on `release/*`: a pull request into `release/1.0` is `BLOCKED` until approved, then merges; one into `main` isn't gated; both APIs show it), registered in `cmd/contracts`.
- [ ] `rg 'review_rule_set|branch_checks_rule_set' internal cmd docs` finds nothing; no golden or recording changed but by event names.
- [ ] Docs: [the rule](../../docs/domain-branch-protection.md#the-rule), its causes and [build state](../../docs/domain-branch-protection.md#build-state); the event tables of `docs/pull-request-events.md` and `docs/domain-checks.md`; `docs/checks.md#required-checks`; `docs/base-world.md` for the story's plan.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
