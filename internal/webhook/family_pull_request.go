package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// pullRequest is the pull_request event, not built yet: a pull request's own events, those it shares with issues, and those that move its head or its base.
func pullRequest() Family {
	const event = "pull_request"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypePROpened,
		prdomain.TypePREdited,
		prdomain.TypePRClosed,
		prdomain.TypePRReopened,
		prdomain.TypePRReadyForReview,
		prdomain.TypePRConvertedToDraft,
		prdomain.TypePRReviewRequested,
		prdomain.TypePRReviewRequestRemoved,
		prdomain.TypeIssueEdited,
		prdomain.TypeIssueClosed,
		prdomain.TypeIssueReopened,
		prdomain.TypeIssueLabeled,
		prdomain.TypeIssueUnlabeled,
		prdomain.TypeIssueAssigned,
		prdomain.TypeIssueUnassigned,
		prdomain.TypeIssueMilestoned,
		prdomain.TypeIssueDemilestoned,
		prdomain.TypeIssueLocked,
		prdomain.TypeIssueUnlocked,
		prdomain.TypeLabelDeleted,
		prdomain.TypeMilestoneDeleted,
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
