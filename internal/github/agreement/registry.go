package agreement

import "slices"

// allEntities is every entity compared, by domain. A new domain adds its list
// here (docs/api-agreement.md).
func allEntities() []entity {
	return slices.Concat(orgEntities(), teamEntities(), socialEntities(), prEntities(), issueTypeEntities(), plainIssueEntities(), milestoneEntities(), peopleEntities(), linkEntities(), timelineEntities(), pullTimelineEntities(), refEntities(), gitObjectEntities(), commitEntities(), statusEntities(), checkRunEntities(), checkSuiteEntities(), checkRollupEntities(), branchEntities(), contentsEntities())
}
