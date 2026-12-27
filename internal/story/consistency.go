package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Delays sets GitHub's delays from the next event on (card 023), as
// consistdomain.Settings describes them; the zero Settings is the twin's
// default, consistent at once. RepoSetupDelay is SetupDelay's, and ignored
// here, since its zero isn't the default. It is the harness's, so it is recorded as a
// consistency_set by "twin".
func (w *World) Delays(s consistdomain.Settings) *World {
	return w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{
		UpdatedAtDelay: &s.UpdatedAtDelay, MergeableDelay: &s.MergeableDelay, MergeablePushDelay: &s.MergeablePushDelay,
		PushVisibilityDelay: &s.PushVisibilityDelay, SearchDelay: &s.SearchDelay, IssueListsExcludePulls: &s.IssueListsExcludePulls,
		AnonymousCache: &s.AnonymousCache, WebhookDelay: &s.WebhookDelay, EventsDelay: &s.EventsDelay, WorkflowRunDelay: &s.WorkflowRunDelay,
	})
}

// SetupDelay sets how many seconds after its created_at GitHub finishes
// creating each repository made from the next event on (card 281,
// consistdomain.Settings.RepoSetupDelay). With 0 a push can come in the second
// of the creation.
func (w *World) SetupDelay(seconds int) *World {
	return w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{RepoSetupDelay: &seconds})
}
