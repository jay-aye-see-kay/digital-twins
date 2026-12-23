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

- [x] The matcher passes every row of the doc's table. Exact over wildcard, the older wildcard, a rule for a branch made later, a rename onto and off a wildcard are tested in the domain and the projection, with the existing test that both agree after every event.
- [x] Workflow test `TestConsumerReadsAWildcardRule` in `internal/server` (a rule on `release/*`: a pull request into `release/1.0` is `BLOCKED` until approved, then merges; one into `main` isn't gated; both APIs show it), registered in `cmd/contracts`.
- [x] `rg 'review_rule_set|branch_checks_rule_set' internal cmd docs` finds nothing; no golden or recording changed but by event names.
- [x] Docs: [the rule](../../docs/domain-branch-protection.md#the-rule), its causes and [build state](../../docs/domain-branch-protection.md#build-state); the event tables of `docs/pull-request-events.md` and `docs/domain-checks.md`; `docs/checks.md#required-checks`; `docs/base-world.md` for the story's plan.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** One rule per pattern, three events, and every read and gate asks for the branch's effective rule. The two half-rule events are gone. Everything new is believed.

- **Domain**: [protection.go](../../internal/eventlog/prdomain/protection.go) (the settings, their validation, the plan check and `unbuilt`, the one list of refused settings), [events_rule.go](../../internal/eventlog/prdomain/events_rule.go) (the events, the index, `effectiveRule`), [pattern.go](../../internal/eventlog/prdomain/pattern.go) (`EffectivePattern`, `MatchesBranch`), and [orgdomain/protection.go](../../internal/eventlog/orgdomain/protection.go) (which plans protect private repositories, `ErrRulesStranded`). The matcher was also compared with Ruby 2.6's `File.fnmatch` on 600,000 generated pairs: none differed. That comparison isn't in the repo.
- **Projection**: one feature, [apply_rule.go](../../internal/projection/prproj/apply_rule.go). It stores every setting, those the domain refuses included. The `effective_rules` system runs before what reads it, and SQL joins the view `branch_protection`. The agreement oracle now compares the rules and every branch's effective rule after every event.
- **Story**: `Protect` and `Unprotect`, beside `RequireReviews` and `RequireChecks`.
- **APIs**: GraphQL's `pattern`, `matchingRefs`, both rule fields and `isRequired`, and REST's `protected`, `protection` and `protected=`, take patterns. `TestConsumerReadsAWildcardRule` is registered as a contract.

**Nothing moved.** The seeds differ in event 58 (its type and payload) and in app-writers' new last event, 335. No recording or golden file changed, and the fidelity report is the same line for line: 95.8% of 562,834 values, 0 unexplained.

**Decisions**, in [branch protection](../../docs/domain-branch-protection.md#causes) unless said:

- **A writer renaming a branch that has a rule is refused by name** (501). This is the one change to an exact-name rule's behaviour: the doc says it needs admin, and the twin let a writer do it.
- A private repository whose organisation's plan was never set, or isn't a name GitHub uses, is refused by name. Only `free` is `ErrProtectionPlan`.
- An actor listed twice in one list is refused by name.
- A rule with nothing on is a rule: the branch is protected. `"reviews": {"approvals": 0}` is a pull request required without approvals; the story's `RequireReviews(b, 0, false)` instead takes the review part off.
- `new_pattern` must be one no rule has, the rule's own included.
- A rule may exist for a branch that doesn't, so the first contents write that makes a branch of an empty repository isn't held by one.

**Existing tests changed**, besides event names and shapes:

- A rule on a missing branch and on a wildcard were refused and are now allowed: those cases moved to `TestBranchProtectionRuleEvents`, the wildcard and missing-branch ones expecting success.
- `TestBranchRuleIdentityAfterClearingChecks` is `TestBranchRuleIdentity`: a rule keeps its ID through edits, and one deleted and made again is new, as before.
- `decision_app_test.go` says "a rule needing no approvals" with `Protect`, as `RequireReviews` with 0 now deletes.
- The plan is set to `team` first in `TestIsRequiredPullRequestAccess` (a rule on private `acme/ops`) and in the agreement suite's "a public repository becomes private" (`acme/api` has a rule).

**For the mutation gate**: the agreement suite's change script now has `acme` on Team from that step on, and `bump_test.go` has cases for a rule made and deleted. What the suite selects and skips is unchanged.

**For later cards:**

- 167 on: a partial write starts from `Domain.Rules` or `Domain.EffectiveRule`, which give the whole rule with its actors as they are called now, and appends one `_edited`. `prproj.BranchRule` reads only the built settings; the other columns and `branch_rule_actors` are there to be read.
- A card that builds a setting takes its line out of `ProtectionRule.unbuilt` and out of `TestUnbuiltProtectionSettings`.
- 167 must claim the three event types in the replay. The lab still tells its rules itself.
- 175: that an App in `pushers` must be installed with `contents:write` isn't checked.
- [164](164-scope-branch-protection.md)'s table links this card in `ready/`; the main session's index pass should move the link.

Nothing deferred, and no new backlog ideas.
