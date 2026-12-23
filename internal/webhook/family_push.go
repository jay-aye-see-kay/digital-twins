package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// push is the push event, not built yet: these move, make or delete a ref.
func push() Family {
	const event = "push"
	return Family{Event: event, Causes: unbuilt(event,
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
		orgdomain.TypeRepoCreated,
		orgdomain.TypeRepoForked,
		orgdomain.TypeRepoGenerated,
	)}
}
