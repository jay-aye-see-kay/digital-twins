# 223: Design repository rulesets

Depends on: 179

In parallel with: any package card.

## Goal

A design, as a section of [branch protection](../../docs/domain-branch-protection.md) or a doc of its own beside it, that the rulesets cards can be cut from, and the scope rules moved to match.

## Context

[Rulesets](../backlog/repository-rulesets.md) has what makes them different and what branch protection's model leaves open for them: read it first. Precedents: [164](../done/164-scope-branch-protection.md) for scoping this milestone, [198](../done/198-design-package-registries.md) for a design card and its card list. Sources: GitHub's rulesets docs, the pinned REST description (`repos/rules`, `repos/rule-suites`, `orgs/rules`, `orgs/rule-suites`) and GraphQL schema (`RepositoryRuleset`, its rules, conditions and bypass actors, three mutations).

## In scope

- **The model**: a ruleset (target, enforcement, conditions by include and exclude patterns with `~DEFAULT_BRANCH` and `~ALL`, rules with parameters, bypass actors and their modes), a repository's and an organisation's, branches and tags. Events as causes, each carrying the whole ruleset as a protection rule's do.
- **Combining**: every matching active ruleset and the branch's protection rule give one list of requirements, the strictest of each winning. Say exactly how each rule type combines, with its source, and how that list feeds the one function the merge, the push and `mergeStateStatus` already share (`prdomain.Decide` and the push check), so that a violation can say where it came from. What changes in that function's input, and what doesn't.
- **Rules**: which rule types the first slice serves (the backlog note's list), and for each of the others whether it is later or refused by name, and that a ruleset holding one the twin has no domain for is refused whole.
- **Bypass**: roles, teams, Apps, "always" against "pull requests only", and how it meets protection's own bypass ([who gets past](../../docs/domain-branch-protection.md#who-gets-past)).
- **Refusals**: the words and shape of a refused push, merge and API write under a ruleset, each sourced or left open.
- **Reading and writing**: who may, over REST and GraphQL; `GET /rules/branches/{branch}`; what a reader who isn't an admin sees; plans (organisation rulesets, private repositories on Free).
- **Rule suites**: each evaluation kept; whether the first slice serves them, and from what (derived from the log, never stored).
- **Webhooks**: `repository_ruleset`, for Apps.
- **Evidence**: everything believed; public sources as cards 194 and 197 used them; an open questions table; what a capture must ask once the lab's admin is back.
- **The cards**: small enough for one agent each, with what depends on what and which pairs may run in parallel, as backlog ideas in one file for the main session to number.
- **Scope**: move the first slice's operations, fields and mutations from `later` to `in` for milestone 6 in `internal/scope`, with reasons for what stays, and regenerate `docs/scope/`.

## Out of scope

Any behaviour. The merge queue.

## Done when

- [ ] The design exists, is linked from `AGENTS.md`'s index if it is a doc of its own, and labels every rule with its source.
- [ ] The cards are in `tasks/backlog/ruleset-cards.md`, in order.
- [ ] `go run ./cmd/scope summary` shows milestone 6's new counts, and the Outcome says what moved.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.
