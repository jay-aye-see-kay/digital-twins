# 238: The slice end to end

Depends on: 233, 235.

## Goal

The slice end to end, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

A consumer's day over both APIs and git: an App that reads what holds its pull request, reviews, merges and is refused; a repository moved from a protection rule to rulesets. [milestone-six-check](../backlog/milestone-six-check.md) counts the rest.

## Out of scope

What the design gives to another card.

## Done when

- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Two workflows over REST, GraphQL, webhooks and real git, each step a [contract](../../docs/contracts.md) of its own (16 rows). All believed.

- **`TestAppUnderRulesets`** (`rulesets_app_workflow_test.go`): a reviewer App on the private acme/ledger, whose main an approval ruleset and a strict checks ruleset hold. It is told of both, reads what holds main, reviews, is refused, sees auto-merge go through on its check, updates the next pull request, gets past one ruleset while the other holds it, is refused a push (GH013), and as an `always` actor pushes and is told what it bypassed.
- **`TestMoveFromProtectionToARuleset`** (`rulesets_migration_workflow_test.go`): a script turns acme/api's rule into a ruleset, disabled, then active beside the rule, then alone. Five pull requests, each held by one thing or by none, stand the same at every stage; the history has each step.

**Found**

- **A gap between cards, in the tests' own check**: a `check_suite` webhook to an App subscribed to `repository_ruleset` failed the payload validator, since GitHub's list of values for `app.events` there lacks it. Every App with Checks: write that also hears of rulesets meets it. The payload was right, by the description's own schema of an App, so `corrected.txt` has a third form, `value:…`, and one line (R140, new).
- **No bug in the twin** on these paths. By hand, the pinned `gh`'s `ruleset list`, `view` and `check`, `pr view`, `pr checks --required` and `pr merge` with `--auto`, `--disable-auto` and `--admin` work on a branch that only a ruleset holds.

**Refused by name on the way**, the worst first. Each is pinned by a step, but where it says otherwise.

1. R18: `GET …/branches/main`, any page of `…/branches` with it, `…/branches-where-head` (not pinned here) and `refUpdateRule`, as soon as the protection rule is gone.
2. P30: an App enabling auto-merge. A person does it here.
3. R14: anyone but an admin listing or reading rulesets while one is disabled, which is the first step of a careful move.
4. R19: the App isn't told that who gets past changed. It reads `current_user_can_bypass`.
5. `statusCheckRollup` for an App without both Checks and Commit statuses: read. This one has both.
6. R7: a merge commit where only the bypassed ruleset forbids it.
7. W6: `check_run completed` for a run made already completed. Withheld, and not looked at here.

**A difference a move shows**, as designed: a failed check `has failed.` under the rule and `is failing.` under a ruleset, and an admin's push past a ruleset prints a notice, where one past the rule prints none (R11).

[milestone-six-check](../backlog/milestone-six-check.md) and milestone 6's row say what is covered and what is left. What the agreement suite selects, samples or skips didn't change. The new tests were run once with `-race`.
