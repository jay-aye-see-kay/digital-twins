package prdomain

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Payloads are the content of every type of write of the pull request domain. Each list is
// beside its types.
func Payloads() []eventlog.Payload {
	return slices.Concat(
		repoPayloads(),
		rulePayloads(),
		rulesetPayloads(),
		refPayloads(),
		branchPayloads(),
		syncPayloads(),
		revertPayloads(),
		contentsPayloads(),
		gitObjectPayloads(),
		issuePayloads(),
		issueLifecyclePayloads(),
		issueMovePayloads(),
		issueSubscriptionPayloads(),
		prPayloads(),
		autoMergePayloads(),
		actionsPayloads(),
		queuePayloads(),
		commentPayloads(),
		issueCommentPayloads(),
		pendingPayloads(),
		viewedPayloads(),
		statusPayloads(),
		commitCommentPayloads(),
		checkPayloads(),
		checkSuitePayloads(),
		issueLinksPayloads(),
		deploymentPayloads(),
		environmentPayloads(),
		actionsEnvironmentPayloads(),
		releasePayloads(),
		releaseAssetPayloads(),
		releaseReactionPayloads(),
	)
}

// ActorIdentity is the git identity of an account that pushes without naming
// an author: its login and its noreply address, which carries its database ID
// (docs/test-org.md "Actors"). The projection uses it too, so both compute the
// same commit SHAs.
func ActorIdentity(login string, accountID int64) gitmodel.Identity {
	return gitmodel.Identity{Name: login, Email: gitmodel.NoReplyEmail(accountID, login)}
}

// requireWholeSecond checks a time given in an event.
func requireWholeSecond(t *time.Time, what string) error {
	if t == nil {
		return nil
	}
	return wholeSeconds(*t, what)
}
