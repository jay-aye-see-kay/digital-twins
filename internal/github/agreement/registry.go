package agreement

import "slices"

// allEntities is every entity compared, by domain, in the order each shard
// runs its own. A new file of entities adds its list here, one line; an entity
// in a listed file needs none (docs/api-agreement.md).
func allEntities() []entity {
	return slices.Concat(
		orgEntities(),
		teamEntities(),
		socialEntities(),
		prEntities(),
		issueTypeEntities(),
		plainIssueEntities(),
		milestoneEntities(),
		peopleEntities(),
		linkEntities(),
		timelineEntities(),
		pullTimelineEntities(),
		refEntities(),
		gitObjectEntities(),
		commitEntities(),
		statusEntities(),
		commitCommentEntities(),
		checkRunEntities(),
		deploymentEntities(),
		releaseEntities(),
		environmentEntities(),
		checkSuiteEntities(),
		checkRollupEntities(),
		actionsEntities(),
		branchEntities(),
		contentsEntities(),
		rulesetEntities(),
		searchEntities(),
	)
}
