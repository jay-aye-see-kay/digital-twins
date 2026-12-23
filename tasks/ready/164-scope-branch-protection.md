# 164: Scope and model milestone 6, branch protection first

Depends on: none (believed work: no capture or check card blocks it)

## Goal

Milestone 6 is scoped and modelled, and its branch protection part is carded: scope rules, a domain doc, and numbered cards in `ready/` that take classic branch protection to 100% for reads and writes over REST (both versions) and GraphQL. Rulesets, auto-merge and the merge queue are scoped here and carded later.

## Context

Jack's target (2026-12-23): develop a GitHub App at work, an AI reviewer, against the twin. It must be able to block a merge, unblock it, and merge, under real protection rules set through GitHub's own API. Order agreed: branch protection (this card's cards), then the webhooks an App reviewer needs ([card 165](165-design-app-webhooks.md)), then the whole scenario, then release v0.0.6. Rulesets, auto-merge and the merge queue follow the release.

Today a branch's rules are two seeded events, `review_rule_set` and `branch_checks_rule_set` ([events_rule.go](../../internal/eventlog/prdomain/events_rule.go)), per exact branch, from a story or `/_twin/events` only. `TestAppReviewGate` ([App writers](../../docs/app-writers.md#a-review-gate)) is the consumer that needs more: it sets its rules through `/_twin`, and "require conversation resolution" isn't modelled, so its thread blocks only because the consumer fails its own check.

Precedent for this card: [138](../done/138-scope-checks-milestone.md). Jack authorised the main session (2026-12-23) to move and prioritise cards in `ready/`; this card writes its implementation cards there directly.

No GitHub calls: the lab's admin is flagged and an appeal is open, so every lab account stays quiet. Everything is **believed**, from the pinned specs in `specs/github/` and GitHub's public docs (cite the page and the date read); what no document settles is refused by name and listed as an open question, which becomes the capture list.

## In scope

- **Scope rules** (`internal/scope`, `docs/scope/` regenerated, a milestone 6 section in [milestone scopes](../../docs/milestones-scope.md), `scope.Milestones` 6): REST `branches/branch-protection` (33 operations), `repos/rules`, `orgs/rules`, `repos/rule-suites`, `orgs/rule-suites`; GraphQL `BranchProtectionRule` and its connections (`matchingRefs`, `branchProtectionRuleConflicts`, the allowances, `Ref.branchProtectionRule`, `Repository.branchProtectionRules`), `create`/`update`/`deleteBranchProtectionRule`, the ruleset types and mutations, auto-merge and merge queue types and mutations. Each in, out (plan or enterprise only, with the reason) or later with a reason. If the scope tool can't express "in milestone 6, carded later", say how you handled it.
- **Model:** `docs/domain-branch-protection.md`, in the shape of [domain-checks](../../docs/domain-checks.md). At least:
  - the rule as an entity keyed by **pattern** (fnmatch, GitHub's precedence when several match, a pattern matching no branch), replacing or absorbing the two per-branch events: decide which, and what happens to existing seeds and stories (a schema change regenerates fixtures);
  - every setting REST and GraphQL expose: required approving reviews (count, dismiss stale, code owner reviews, last-push approval, who may dismiss, bypass allowances), required status checks (strict, contexts, App-pinned checks), **required conversation resolution**, enforce admins, required linear history, required signatures, restrictions on who may push (users, teams, Apps), allow force pushes, allow deletions, block creations, lock branch, allow fork syncing;
  - what each setting does in the twin: the merge gate and `mergeStateStatus`/`mergeable_state`, pushes over git (the `pre-receive` hook: force push, deletion, restrictions, linear history, required checks on a direct push), ref writes over the API, update-branch, and what an admin or a bypass actor may do when admins are or aren't enforced;
  - CODEOWNERS: the file's locations and precedence, pattern matching, who owns a changed file, review requests it causes, and what "require review from code owners" then needs;
  - who may read and write protection (admin; an App with `administration`), what each viewer sees, and the answers for an unprotected branch, a missing branch and a private repository on a plan without protection (the lab is Free: say what is plan-gated and how the twin's plan model, if any, answers);
  - REST against GraphQL (REST is per branch, GraphQL per rule and pattern: what REST shows and writes when the matching rule is a pattern);
  - an App that merges: which grant, and what protection asks of it. Fold in backlog [graphql-merge-app-permission](../backlog/graphql-merge-app-permission.md) and what [App writers](../../docs/app-writers.md) refuses today.
- **Cards**, numbered **166 to 179** (don't use numbers outside that range; fewer is fine), in dependency order, each sized for one implementer session, each naming its Done-when, the one domain doc section it updates, and the consumer workflow test or contract it adds. Mark which pairs could be built at the same time without touching the same files. Include: the rule model and its migration; REST reads and writes; GraphQL reads and mutations; pushes under protection; conversation resolution in the gate; CODEOWNERS; admin enforcement and bypass; the App merging; `TestAppReviewGate` setting its rules through GitHub's API in place of `/_twin`. A capture card (`Needs test org:`) and a milestone 6 check card are **not** numbered: write them as backlog ideas, since the lab is quiet.
- Backlog ideas (not numbered) for rulesets and the merge queue, beside the existing [auto-merge](../backlog/auto-merge.md), each saying what the model here leaves open for it.

## Out of scope

- Implementing any of it.
- `AGENTS.md` and `tasks/milestones.md`: the main session edits both after this card and card 165, which runs at the same time in another worktree. Say in the Outcome what line each needs.
- Webhooks (`branch_protection_rule` and the rest): card 165.

## Done when

- [ ] Scope rules and `docs/scope/` regenerated, the milestone 6 section written.
- [ ] `docs/domain-branch-protection.md` written: every rule labelled believed with its source, open questions numbered.
- [ ] Cards in `ready/` within 166 to 179; backlog ideas for the captures, the check, rulesets and the merge queue.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.
