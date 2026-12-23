package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// checkSuite is the check_suite event, not built yet: a suite's own events, the runs that complete it, and the pushes that make one.
func checkSuite() Family {
	const event = "check_suite"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeCheckSuiteCreated,
		prdomain.TypeCheckSuiteRerequested,
		prdomain.TypeCheckRunCreated,
		prdomain.TypeCheckRunUpdated,
		prdomain.TypeCommitsPushed,
		prdomain.TypeRefCreated,
		prdomain.TypeRefUpdated,
		prdomain.TypeRefDeleted,
		prdomain.TypeHeadRefDeleted,
		prdomain.TypeFileCommitted,
		prdomain.TypeFileDeleted,
		prdomain.TypeBranchCommitted,
		prdomain.TypeBranchesMerged,
		prdomain.TypeBranchRenamed,
		prdomain.TypeCommitReverted,
		prdomain.TypePRMerged,
	)}
}
