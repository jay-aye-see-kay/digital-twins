package prdomain

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog"

// IssueEvent is an event on one existing issue or pull request (a number of
// a repository), which every cause but opening one, pushing, and defining
// labels, milestones and review rules is. The projection's bump table reads
// the number from it.
type IssueEvent interface {
	eventlog.Payload
	// Issue is the repository ("owner/name") and number of the issue or pull
	// request.
	Issue() (repo string, number int)
}

// Issue implements IssueEvent.
func (p IssueEdited) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueClosed) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueReopened) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PREdited) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PRClosed) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PRReopened) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PRMerged) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p AutoMergeEnabled) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p AutoMergeDisabled) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PRReadyForReview) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PRConvertedToDraft) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueLabeled) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueUnlabeled) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueMilestoned) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueDemilestoned) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueAssigned) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueUnassigned) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PRReviewRequested) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p PRReviewRequestRemoved) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueLocked) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueUnlocked) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p HeadRefDeleted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueCommentPosted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueCommentEdited) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueCommentDeleted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewSubmitted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewStarted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewCommentDrafted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewDeleted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewDismissed) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewEdited) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewThreadResolved) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewThreadUnresolved) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewCommentEdited) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReviewCommentDeleted) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReactionAdded) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p ReactionRemoved) Issue() (string, int) { return p.Repo, p.Number }

var (
	_ IssueEvent = IssueEdited{}
	_ IssueEvent = IssueClosed{}
	_ IssueEvent = IssueReopened{}
	_ IssueEvent = PREdited{}
	_ IssueEvent = PRClosed{}
	_ IssueEvent = PRReopened{}
	_ IssueEvent = PRMerged{}
	_ IssueEvent = AutoMergeEnabled{}
	_ IssueEvent = AutoMergeDisabled{}
	_ IssueEvent = PRReadyForReview{}
	_ IssueEvent = PRConvertedToDraft{}
	_ IssueEvent = IssueLabeled{}
	_ IssueEvent = IssueUnlabeled{}
	_ IssueEvent = IssueMilestoned{}
	_ IssueEvent = IssueDemilestoned{}
	_ IssueEvent = IssueAssigned{}
	_ IssueEvent = IssueUnassigned{}
	_ IssueEvent = PRReviewRequested{}
	_ IssueEvent = PRReviewRequestRemoved{}
	_ IssueEvent = IssueLocked{}
	_ IssueEvent = IssueUnlocked{}
	_ IssueEvent = HeadRefDeleted{}
	_ IssueEvent = IssueCommentPosted{}
	_ IssueEvent = IssueCommentEdited{}
	_ IssueEvent = IssueCommentDeleted{}
	_ IssueEvent = ReviewSubmitted{}
	_ IssueEvent = ReviewStarted{}
	_ IssueEvent = ReviewDeleted{}
	_ IssueEvent = ReviewCommentDrafted{}
	_ IssueEvent = ReviewDismissed{}
	_ IssueEvent = ReviewEdited{}
	_ IssueEvent = ReviewThreadResolved{}
	_ IssueEvent = ReviewThreadUnresolved{}
	_ IssueEvent = ReviewCommentEdited{}
	_ IssueEvent = ReviewCommentDeleted{}
	_ IssueEvent = ReactionAdded{}
	_ IssueEvent = ReactionRemoved{}
)
