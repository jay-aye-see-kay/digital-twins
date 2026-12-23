package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// branchProtectionRule is the branch_protection_rule event, not built yet: a rule made, edited or deleted (card 191).
func branchProtectionRule() Family {
	const event = "branch_protection_rule"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeBranchProtectionRuleCreated,
		prdomain.TypeBranchProtectionRuleEdited,
		prdomain.TypeBranchProtectionRuleDeleted,
	)}
}
