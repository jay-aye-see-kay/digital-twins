# Capture branch protection

Needs test org: yes, all of it, with an **admin** (flagged since 2026-12-13, [test org](../../docs/test-org.md)). Nothing here can run as a member. The App steps also need an installed App with `contents:write` ([live evidence](app-writer-live-evidence.md) has the safety rules).

Turns milestone 6's believed rules into recorded ones. The questions are [B1 to B25](../../docs/domain-branch-protection.md#open-questions), and `C2`, `C6` and `C7` of [checks](../../docs/domain-checks.md#open-questions) ride along. Work on throwaway branches of `sandbox-a` (public, so the Free plan protects it), never `main`, and delete the rules and branches after. Each step in both REST versions. Small sittings, days apart; stop on any throttling or account message.

In the order that matters to an App reviewer:

1. **Reads and refusals.** `GET …/protection` and each part: unprotected, missing branch, a part that is off, a name with `*`; as admin, writer, reader, anonymous, the reader App. A writer's `PUT` and `DELETE`. `PUT` on the private `private-sandbox` (the plan's refusal). GraphQL `branchProtectionRules` and `refUpdateRule` as each. (B1, B20)
2. **Merge words.** One pull request, one block at a time, `PUT /merge` and `mergePullRequest`: an open thread, an outdated one, a minimized one, a missing check, a failed one, two blocks at once, `merge` under linear history, the lock, a push restriction. `mergeStateStatus` at each. (B1, B6, B7, B10)
3. **An App.** The writer App merging with `contents:write`: held, allowed, in the bypass list; then with `administration:write` too, held by a review and by a check, `enforce_admins` off and on. (B13, B12)
4. **Which App a check is pinned to.** `contexts`, and `checks` without `app_id`, for a name that never ran, one an App ran today, one two Apps ran, one last run over a week ago, one an App only posted a status of; read back. `DELETE …/contexts` of a name that isn't required, and with a string for a body. (B22, B25)
5. **`PUT` over a full rule**, sending the four keys alone: which of signatures, the force push list, the bypass and dismissal lists survive. `required_pull_request_reviews: {}`. (B21)
6. **Wildcards**, made over GraphQL: two that match one branch, and an exact one; `GET`, `PUT`, `PATCH`, `DELETE` over REST on the branch, then all rules read back. `branchProtectionRuleConflicts`. A duplicate pattern, and one differing by case. (B2, B4, B23)
7. **Updates.** `POST /merges`, `update-branch` onto a protected head, `createCommitOnBranch`, `deleteRef`, a contents update and delete, a branch creation under `block_creations`; `git push` of each violation alone and in pairs, and of two refs, one protected (`git-push.sh`'s push 6 is written and never ran); a push of an approved pull request's merge. (B1, B14, B15, B16)
8. **Reviews.** Last push approval with an Update branch click and an empty push; stale dismissal after each; a dismissal by someone not listed, and by an admin under `enforce_admins`; two pull requests with one head. (B8, B9, B24)
9. **CODEOWNERS.** An opening, a draft made ready, a push and a base change that bring in a new owner, a renamed file, an unknown owner, a bot; `codeowners/errors`. (B17 to B19)
10. **Settings that collide.** Linear history with neither squash nor rebase allowed, and the reverse; a protected head with `delete_branch_on_merge`. (B3, B11) A repository made private under a rule (B5) needs a throwaway repository: last, and only with Jack's word.
