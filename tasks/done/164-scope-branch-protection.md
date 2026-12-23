# 164: Scope and model milestone 6, branch protection first

Depends on: none (believed work: no capture or check card blocks it)

## Goal

Milestone 6 is scoped and modelled, and its branch protection part is carded: scope rules, a domain doc, and numbered cards in `ready/` that take classic branch protection to 100% for reads and writes over REST (both versions) and GraphQL. Rulesets, auto-merge and the merge queue are scoped here and carded later.

## Context

Jack's target (2026-12-23): develop a GitHub App at work, an AI reviewer, against the twin. It must be able to block a merge, unblock it, and merge, under real protection rules set through GitHub's own API. Order agreed: branch protection (this card's cards), then the webhooks an App reviewer needs ([card 165](../ready/165-design-app-webhooks.md)), then the whole scenario, then release v0.0.6. Rulesets, auto-merge and the merge queue follow the release.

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
  - an App that merges: which grant, and what protection asks of it. Fold in backlog `graphql-merge-app-permission` and what [App writers](../../docs/app-writers.md) refuses today.
- **Cards**, numbered **166 to 179** (don't use numbers outside that range; fewer is fine), in dependency order, each sized for one implementer session, each naming its Done-when, the one domain doc section it updates, and the consumer workflow test or contract it adds. Mark which pairs could be built at the same time without touching the same files. Include: the rule model and its migration; REST reads and writes; GraphQL reads and mutations; pushes under protection; conversation resolution in the gate; CODEOWNERS; admin enforcement and bypass; the App merging; `TestAppReviewGate` setting its rules through GitHub's API in place of `/_twin`. A capture card (`Needs test org:`) and a milestone 6 check card are **not** numbered: write them as backlog ideas, since the lab is quiet.
- Backlog ideas (not numbered) for rulesets and the merge queue, beside the existing [auto-merge](../backlog/auto-merge.md), each saying what the model here leaves open for it.

## Out of scope

- Implementing any of it.
- `AGENTS.md` and `tasks/milestones.md`: the main session edits both after this card and card 165, which runs at the same time in another worktree. Say in the Outcome what line each needs.
- Webhooks (`branch_protection_rule` and the rest): card 165.

## Done when

- [x] Scope rules and `docs/scope/` regenerated, the milestone 6 section written.
- [x] `docs/domain-branch-protection.md` written: every rule labelled believed with its source, open questions numbered.
- [x] Cards in `ready/` within 166 to 179; backlog ideas for the captures, the check, rulesets and the merge queue.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

## Outcome

**Scoped** ([milestone 6](../../docs/milestones-scope.md#milestone-6-branch-protection), `internal/scope`, `docs/scope/`): REST 34 in (the 33 of `branches/branch-protection`, and `repos/codeowners-errors`), 19 later (rulesets and rule suites, a repository's and an organisation's); GraphQL 83 fields in, 120 later; 3 mutations in, 5 later. Nothing is out. `RefUpdateRule` is in, as the only protection a viewer who isn't an admin can read. The fields of `BranchProtectionRule` milestone 5 serves stay counted there. Auto-merge stays as milestone 4 has it.

- The scope tool has no "in this milestone, carded later". Rulesets and the merge queue are `6 later`, with the backlog file as the reason; the card that scopes them moves them to `in`. Until then milestone 6 can read MET without them.
- The rules that put these operations and mutations in milestones 1, 3, 4 and 5 as `later` are gone, so those milestones' `later` counts fell. No `in` or `out` count changed.

**Modelled** in [branch protection](../../docs/domain-branch-protection.md), with 24 numbered questions (B1 to B24). Decisions, each recorded there:

- **One whole-rule event, keyed by pattern** (`branch_protection_rule_created`, `_edited`, `_deleted`), replaces `review_rule_set` and `branch_checks_rule_set`. Seeds migrate event for event, so no sequence number, ID or SHA moves. The three are also the webhook's three actions.
- **One effective rule per branch**: exact name, then the oldest matching wildcard, by `File.fnmatch` (its table was run in Ruby).
- **A setting without its effect is refused whole**, from one list that the cards shorten, so no API can store a switch that does nothing.
- **An App is a writer under protection, never an admin**, except for push restrictions, where the docs say so; with `administration:write` it is refused by name where the difference would show (B13).
- **Grants for an App's merge**, from GitHub's permission table: merge `contents:write`, update-branch `pull_requests:write` with contents on the head. Both APIs are wrong today on one of the two; 171 fixes it. Backlog `graphql-merge-app-permission.md` is folded in and removed (150's and 162's Outcomes still link it).
- Where an outcome is documented and its words aren't, the twin serves its own words, marked **W** (B1). Where the outcome isn't documented, it refuses by name.

Not everything was unrecorded, as the card assumed: `PUT`, `PATCH` and `DELETE` of protection, the refs API's 422s, contents' 409 and `enforce_admins` on and off are in milestone 3's and 4's captures, labelled C. For who bypasses what, GitHub's docs are thin, and the best source is a third party's published tests (BloodHound), labelled T.

**Cards**, all in `ready/`. The App reviewer's path is 166 to 172; the rest widen it.

| Card | Depends on | Can run beside |
| --- | --- | --- |
| [166](../ready/166-branch-rule-model.md) the rule and the migration | — | nothing |
| [167](../ready/167-rest-branch-protection.md) REST: the rule and its review part | 166 | nothing |
| [168](../ready/168-rest-required-checks.md) REST: required checks, the App they are pinned to | 167 | 170 |
| [169](../ready/169-admin-merge-bypass.md) admins included, the bypass list | 167 | 176 |
| [170](../ready/170-conversation-resolution-gate.md) conversation resolution | 167 | 168 |
| [171](../ready/171-app-pull-merges.md) an App merges | 169 | 178 |
| [172](../ready/172-app-gate-protection.md) `TestAppReviewGate` on GitHub's API | 168, 170, 171 | 173 |
| [173](../ready/173-protected-branch-updates.md) updates over the APIs | 169 | 172, 177 |
| [174](../ready/174-protected-git-pushes.md) `git push`; lock, linear history, signatures | 173 | 177 |
| [175](../ready/175-push-restriction-lists.md) push restrictions, block creations | 173, 174 | 179 |
| [176](../ready/176-graphql-protection-reads.md) GraphQL reads | 166 | 169 |
| [177](../ready/177-graphql-protection-mutations.md) GraphQL mutations | 168, 169, 176 | 173, 174 |
| [178](../ready/178-codeowners-review-requests.md) CODEOWNERS and its review requests | 166 | 171 |
| [179](../ready/179-strict-review-rules.md) code owner and last push approval, dismissers | 169, 178 | 175 |

With two at a time: 166; 167; 168 and 170; 169 and 176; 171 and 178; 172 and 173; 174 and 177; 175 and 179. Every pair still shares the lists that merge as a union (`fields.txt`, the operations table), `cmd/contracts`'s registry, the refused list and the doc's build state.

**Backlog**: [capture-branch-protection](../backlog/capture-branch-protection.md), [milestone-six-check](../backlog/milestone-six-check.md), [repository-rulesets](../backlog/repository-rulesets.md), [merge-queue](../backlog/merge-queue.md); [auto-merge](../backlog/auto-merge.md), [merge-upstream](../backlog/merge-upstream.md) and [plan-derived-features](../backlog/plan-derived-features.md) say what the model leaves them.

**For the main session**, files this card didn't edit:

- `AGENTS.md`, under Domains, after domain-checks: `- [domain-branch-protection](docs/domain-branch-protection.md): the rule by pattern, what it does to merges and pushes, bypass, CODEOWNERS`.
- `tasks/milestones.md`, row 6: `| 6 | [Branch protection](../docs/milestones-scope.md#milestone-6-branch-protection), then rulesets and the merge queue | Carded | The cards, then captures, which need admin | [166](ready/166-branch-rule-model.md) to [179](ready/179-strict-review-rules.md); backlog [rulesets](backlog/repository-rulesets.md), [merge queue](backlog/merge-queue.md), [auto-merge](backlog/auto-merge.md) |`.

**What this makes out of date elsewhere**: 165's `branch_protection_rule` webhook can use the three events once 166 is in, and its last card needs 171 and 172. 147's and 148's runbook D (required checks under admin) is steps 1, 2 and 4 of capture-branch-protection.

**Known gap until 173 and 174**: a writer can move or delete a protected branch over the refs API and `git push`; that is so today, and [build state](../../docs/domain-branch-protection.md#build-state) says it. A story that has a writer push to a protected branch will start to fail in 173.

No agreement selection, sampling or skip changed. No twin behaviour changed.
