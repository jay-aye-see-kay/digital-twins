package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// branchProtectionRule is the branch_protection_rule event, not built yet: a rule set through the seed, which makes, edits or removes it.
func branchProtectionRule() Family {
	const event = "branch_protection_rule"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeReviewRuleSet,
		prdomain.TypeBranchChecksRuleSet,
	)}
}
