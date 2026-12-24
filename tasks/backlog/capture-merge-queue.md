# Capture the merge queue

Needs test org: yes, with an **admin** (flagged since 2026-12-13, [test org](../../docs/test-org.md)) to make the ruleset. The test org can have a queue: its repositories are public and an organisation's. The questions are [Q1 to Q72](../../docs/merge-queue.md#open-questions). A throwaway branch of `sandbox-a` as the base, never `main`, with one ruleset that names it: a queue with `check_response_timeout_minutes` 1 to 5 and one required check that a writer posts as a commit status, so that no workflow runs. Everything deleted after.

In the order that matters to a consumer:

1. **Three pull requests in a row**, none reported on: the entries, states, positions and commits over GraphQL, the refs, and the `merge_group` deliveries to an App with Merge queues: read, whose `base_sha` answers Q21. Then all pass at once: how many pushes, and the order and senders of `closed`, `dequeued`, `destroyed` and `push`, whether the landing's commits are `distinct`, and what `create`, `delete` and `check_suite` say of the groups' branches, whose own pushes are to be kept whole. (Q6, Q21, Q22, Q70, Q72; W36 and W51 in [webhooks](../../docs/webhooks.md#open-questions))
2. **Failures.** The middle one fails first; the front one fails; one conflicts with the one ahead; nobody reports. When each leaves, with which reason, and what the others' groups do. (Q9, Q11, Q14)
3. **While queued**: close it, make it a draft, give it a new base, push to its head by git and over the contents API, push to a fork's head, edit the parameters, turn the queue off. (Q12, Q13)
4. **Getting in and out**: each refusal to enqueue, raw; by the author without write; dequeuing one that isn't queued; auto-merge on one that is ready and one that isn't; `merge-async` with each `merge_action`, on a branch with and without a queue. `mergeStateStatus` before and while queued. (Q15 to Q20)
5. **The rule**: zeros, `~ALL`, two rulesets with one each. A minimum of 2 with a short wait, landing twice. A linked issue. (Q1 to Q3, Q10, Q23)
6. **Admins**: `jump`, by a writer and an admin; a bypass's direct merge with entries waiting, and each `destroyed`'s `reason` (Q71); protection's own queue, set on the web page, and what `PUT …/protection` does to it. (Q4, Q5, Q7, Q8)
