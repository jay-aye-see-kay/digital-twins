# 223: Design repository rulesets

Depends on: 179

In parallel with: any package card.

## Goal

A design, as a section of [branch protection](../../docs/domain-branch-protection.md) or a doc of its own beside it, that the rulesets cards can be cut from, and the scope rules moved to match.

## Context

The backlog note on rulesets (now [the cards](../backlog/ruleset-cards.md)) has what makes them different and what branch protection's model leaves open for them: read it first. Precedents: [164](../done/164-scope-branch-protection.md) for scoping this milestone, [198](../done/198-design-package-registries.md) for a design card and its card list. Sources: GitHub's rulesets docs, the pinned REST description (`repos/rules`, `repos/rule-suites`, `orgs/rules`, `orgs/rule-suites`) and GraphQL schema (`RepositoryRuleset`, its rules, conditions and bypass actors, three mutations).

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

- [x] The design exists, is linked from `AGENTS.md`'s index if it is a doc of its own, and labels every rule with its source.
- [x] The cards are in `tasks/backlog/ruleset-cards.md`, in order.
- [x] `go run ./cmd/scope summary` shows milestone 6's new counts, and the Outcome says what moved.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

[Rulesets](../../docs/rulesets.md) is the design, a doc of its own, and [15 cards](../backlog/ruleset-cards.md) build it: 12 for the first slice, then tags, exempt actors and an end-to-end check. No Go changed; nothing is served, and nothing is captured. [capture-rulesets](../backlog/capture-rulesets.md) is what to ask GitHub. The backlog note this started from is folded into them and gone, with the links to it moved, two of them in 164 and this card.

**Decided**

- **Layers, not a merged rule.** A branch has its protection rule and every matching active ruleset as a list. All must be satisfied, which makes the strictest of each win. The list stays apart because two reported tests show a bypass lifts one ruleset only. `Decide` and `Gate` keep their inputs; what builds those inputs, `WhoPasses` and `Violations` take the list.
- Signed commits join the note's list of rules, since the model has them already, as a card of their own.
- `exempt` waits for its own card: it makes `mergeStateStatus` differ by who looks.
- History is in the first slice, as the log holds every version.

**The card's premise that doesn't hold.** Rule suites can't be derived from the log: a refused push or merge appends no event, so only passes and bypasses could be listed. They stay `later`. Serving them means deciding whether a refused attempt is an event.

**Scope, milestone 6**

|                 | Before (in, out, later) | After                             |
| --------------- | ----------------------- | --------------------------------- |
| REST operations | 34, 0, 19               | 42, 0, 11: the 8 of `repos/rules` |
| GraphQL fields  | 83, 0, 120              | 151, 3, 68                        |
| Mutations       | 3, 0, 5                 | 6, 0, 2                           |

Milestone 4's later fields went from 65 to 56: `PullRequestParameters` moved to 6. The other 10 new fields are parameter and condition types no rule named before. The fidelity report's milestone 6 block now reads 42 operations in scope with 34 implemented, 151 fields with 83, and 6 mutations with 3; it was not met before either. 0 unexplained.

**Weakest evidence**: how protection and a ruleset read when both refuse (R10), what parts several violations in an API's message (R3), and one report against the bypass rule (R6).
