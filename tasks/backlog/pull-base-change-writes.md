# Change a pull request's base over the APIs

> Let REST's pulls/update and GraphQL's updatePullRequest change the base branch, now that the timeline models `base_ref_changed`.

Card 128 models the `base_ref_changed` event of a `pr_edited` with a new base, but REST's `pulls/update` with another `base` and `updatePullRequest(baseRefName:)` still answer not implemented. Before lifting them, decide (from GitHub's docs, believed until captured, see `capture-graphql-pull-lifecycle`): the refusals (a base equal to the head, a base that doesn't exist, a closed pull request, a base in another repository), whether a base change dismisses approvals or marks threads outdated, and the permissions. Then serve both and test through both APIs and the agreement suite's `pull request timeline` entity.
