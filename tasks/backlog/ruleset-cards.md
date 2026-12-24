# Ruleset cards

[Rulesets](../../docs/rulesets.md) is the design each of these builds and updates: a card turns its part from "will" to "does", and says there what it found otherwise. In order, for the main session to number. Card 223 made the list.

Numbered: card N here is ready card 223 + N (224 to 238). The numbered cards are the ones to work from; this file keeps the order and the diagram.

Every card also: takes its refusals from the design's open questions by number, registers a [contract](../../docs/contracts.md) for the workflow it serves, takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else, and ends with `mise run verify`.

```mermaid
flowchart LR
    c1[1 model] --> c3[3 refs and pushes] --> c5[5 pull request, update] --> c7[7 checks, linear] --> c9[9 bypass] --> c11[11 signatures] --> c13[13 tags]
    c2[2 layers] --> c3
    c1 --> c4[4 REST rulesets] --> c6[6 branch rules, history] --> c8[8 GraphQL reads] --> c10[10 GraphQL writes]
    c4 --> c12[12 webhook]
    c9 --> c14[14 exempt]
    c9 --> c15[15 end to end]
    c10 --> c15
```

**Two chains.** The odd cards to 11 and card 13 are the domain, the projection and the doors; 4, 6, 8, 10 and 12 are the APIs that read and write rulesets.

**Pairs that share no files** but the lists every card appends to and `docs/rulesets.md` (different sections): 1 with 2, 3 with 4, 5 with 6, 7 with 8, 9 with 10, 11 with 12. 13, 14 and 15 touch what the others do: alone, or with a card from another milestone.

## The first slice

### 1. The ruleset model

Depends on: none.

The three events ([causes](../../docs/rulesets.md#causes)), the state by ID, conditions and which branches match, limits, the plan, the refused list. Projection tables for what a ruleset says. The story builder's `Ruleset`. An `active` or `disabled` ruleset is refused until its rules' effects are built, so this card serves only one with no rules, and tests the rest beneath that gate.

Done when: a table test has each condition form against each kind of name; every refused rule, target, mode and pattern is refused by name from a seed; a rename of an actor keeps them listed; a seed rebuilds the same.

Files: new ones in `prdomain` and `prproj`, their module lists, `story`.

### 2. The layers

Depends on: none.

A refactor with no change of behaviour. `Layer`, `RuleSource`, `layers(branch)` with protection's one layer; every gate, `held`, `WhoPasses`, `Violations`, `reviewAsks`, `gateRequirements`, `MayDismiss` and stale dismissal take the list; `Violation.From`. `LayersFor` for the APIs. In SQL `branch_layers` and `branch_asks`, which the decision and gate systems read. [What the functions need](../../docs/rulesets.md#what-the-decision-functions-need).

Done when: no existing test changes but for the signatures it calls; unit tests give each function two layers and find [the strictest of each](../../docs/rulesets.md#how-they-combine); the domain and the projection agree for them.

Files: `prdomain`'s `update`, `bypass`, `merge`, `decide`, `gate`, `signatures`, `conversations`, `dismissers`, `pushers`, `auto_merge`; `prproj`'s `decision`, `gate`, `read_protection`, `read_branch`; the callers of `RuleFor` in `pullwrite` and `graphql`.

### 3. Creations, deletions and force pushes

Depends on: 1, 2.

`creation`, `deletion`, `non_fast_forward`: matching rulesets become layers, and the refusals get a ruleset's shape at every door: refs, contents, GraphQL's ref mutations, a revert's branch, a rename, and `git push`'s GH013. Protection and a ruleset violated together (R10).

Done when: each door's refusal is tested against [the words](../../docs/rulesets.md#the-words), and a real `git push` prints them; protection's own are unchanged.

### 4. Rulesets over REST

Depends on: 1.

`GET` (list and one), `POST`, `PUT`, `DELETE`. The command handlers in `rulewrite`, for GraphQL to share. Who sees `bypass_actors`, disabled rulesets, `current_user_can_bypass`. An App's grants.

Done when: a created ruleset reads back; a partial `PUT` keeps the rest; every viewer of the base world is in a table test; answers pass the schemas of both versions.

### 5. Pull requests and updates

Depends on: 3.

`pull_request` with reviews, conversations, dismissers and `allowed_merge_methods`, and `update`, at the merge and at every update; `mergeStateStatus`, `reviewDecision`, auto-merge; the merge's words. Not `required_reviewers`.

Done when: two rulesets and a protection rule with different counts hold a merge until the highest is met; `update` alone blocks a merge and reads `BLOCKED`; the domain and the projection agree after every event.

### 6. A branch's rules, and history

Depends on: 4.

`GET …/rules/branches/{branch}`, for a branch that isn't there too; `…/history` and `…/history/{version_id}`, from the ruleset's events.

Done when: the list has every matching ruleset's rules uncombined, and no disabled one's or protection's; each version reads as it stood.

### 7. Required checks and a linear history

Depends on: 5.

`required_status_checks`, with `strict` and `do_not_enforce_on_create`, and `required_linear_history`, at the merge, an update and a creation; `isRequired`; the words where a push is told of the pull request and the checks both.

Done when: the union of two rulesets' and protection's checks holds a merge, words included; a new branch is held or not by `do_not_enforce_on_create`.

### 8. Rulesets over GraphQL

Depends on: 6.

`Repository.ruleset` and `rulesets`, `Ref.rules`, `node(id:)`, the rule parameters, conditions and bypass actors in scope. Agreement with REST.

Done when: every field in scope resolves or is refused as [the design](../../docs/rulesets.md#reading-and-writing) says, and the agreement suite compares rulesets. Its selection changes: say so in the Outcome.

### 9. Bypass actors

Depends on: 7.

`always` and `pull_request`, for each kind of actor: at the merge, at each door, beside protection's own exemptions; the notice after a bypassed push; `viewerCanMergeAsAdmin`; `merge-async`.

Done when: one table test has each actor and mode against each block, at a merge and at an update, with one ruleset and with a second that doesn't list them.

### 10. Ruleset mutations

Depends on: 8. After 4's handlers.

`createRepositoryRuleset`, `updateRepositoryRuleset`, `deleteRepositoryRuleset`.

Done when: each does what REST does to the same world, refusals included.

### 11. Signed commits

Depends on: 9.

`required_signatures`: at a merge and an update as protection's, and at a creation, for the commits no other branch reaches.

### 12. The webhook

Depends on: 4.

`repository_ruleset` in the catalogue, `changes` included; `administration:read`; the App's page of events.

Done when: the three payloads pass GitHub's schemas, and an edit that changes only the bypass actors is withheld by name (R19).

## After it

### 13. Tag rulesets

Depends on: 11.

The `tag` target with `creation`, `update`, `deletion`, `non_fast_forward` and signatures, for tags over REST, GraphQL and `git push`. Tags have no protection, so this is their first gate.

### 14. Exempt actors

Depends on: 9.

The `exempt` mode. A merge state that depends on who asks, over both APIs, in the projection's reads and what filters by it. Worth it for merge bots, which are told to use it (_mergify_).

### 15. The slice end to end

Depends on: 10, 12.

A consumer's day over both APIs and git: an App that reads what holds its pull request, reviews, merges and is refused; a repository moved from a protection rule to rulesets. [milestone-six-check](milestone-six-check.md) counts the rest.

## Not carded, and why

- **Organisation rulesets**: a paid plan, which the test org hasn't. More layers by the same function when wanted ([design](../../docs/rulesets.md#organisation-rulesets)).
- **Rule suites**: the log has no refused attempts, and whether it should is a decision for Jack ([design](../../docs/rulesets.md#rule-suites)).
- **Required reviewers, name and metadata patterns**: their own matching. No consumer has asked.
- **The [merge queue](merge-queue-cards.md)**: its own [design](../../docs/merge-queue.md).
- **[The capture](capture-rulesets.md)**: when the lab's admin is back.
