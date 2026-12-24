# Capture rulesets

**Planned**: [capture plans](../../docs/capture-plans.md) 10, 12 and 20 to 27, for any account and not only the test org's; `scripts/capture/plans/list.sh questions` says which step settles which question. What is left is to run them, and then to make recordings of what they save.

Needs test org: yes, all of it, with an **admin** (flagged since 2026-12-13, [test org](../../docs/test-org.md)), but for step 1. The questions are [R1 to R19](../../docs/rulesets.md#open-questions). As [capture-branch-protection](capture-branch-protection.md): throwaway branches of `sandbox-a`, never `main`, both REST versions, small sittings, everything deleted after. Conditions name one throwaway branch, never `~ALL`.

In the order that matters to an App reviewer:

1. **What a reader sees**, as a member, a reader and the reader App, of whatever rulesets the org's public repositories have by then: the list, one ruleset, `rules/branches`, GraphQL's: the node IDs of a rule and a bypass actor, a role's name, `Ref.rules` in each order, and an ID that isn't there. (R13, R14, R91 to R94)
2. **Words.** One ruleset, one rule at a time, then two rules, two rulesets with the same rule, and a ruleset over a protection rule: `PUT /merge`, `mergePullRequest`, `PUT /contents`, `PATCH` and `DELETE /git/refs`, `POST /git/refs`, `git push`. The raw bodies, for what parts the violations; `mergeStateStatus` at each. (R2, R3, R8, R10)
3. **Bypass.** The writer App in each mode, then in one of two rulesets: a merge, a push, auto-merge, `current_user_can_bypass`, `mergeStateStatus` as it and as someone else. A listed role below the actor's own. An excluded merge method. Protection's bypass, pushing. (R4, R6, R7, R11, R17)
4. **Writes.** `PUT` of each key alone; a `POST` with only `name` and `enforcement`, and `pull_request` with only its five required parameters, read back; two rules of one type; a name taken; a bad condition, role and App; the order read back. (R1, R5, R12, R15, R16)
5. **Around it.** `GET /branches/{branch}` and `refUpdateRule` where only a ruleset matches; a rename; the webhook of an edit to the bypass actors alone, and of one that adds, changes and removes a rule, whole, to an App that only reads. (R9, R18, R19, R70 to R72)
6. **Tags.** A ruleset about throwaway tags with each of `pull_request`, checks and a linear history, a `pull_request` bypass actor and `~DEFAULT_BRANCH`: the answers. An annotated tag moved forward under `non_fast_forward`; a new tag, annotated too, on an unsigned commit that a branch has, that only another tag has, and that comes in the same push as its branch, under `required_signatures`; `refUpdateRule` of a tag. (R18, R130, R150 to R155)
