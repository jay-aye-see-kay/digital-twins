package webhook

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutPull is what a pull_request payload is about: the pull request, by its
// ID, and what its action adds.
type AboutPull struct {
	Pull int64
	// Before and After are synchronize's: the head commit it had, and has.
	Before, After string
	// Changes are edited's.
	Changes PullChanges
	// Label is the name of labeled's or unlabeled's label, and Reviewer the
	// login, or Team the slug, of a review request.
	Label, Reviewer, Team string
	// Assignee is the login assigned's or unassigned's is about, and Milestone
	// the number of the milestone entered or left.
	Assignee  string
	Milestone int
	// Reason is why auto-merge was disabled, or why the pull request left its merge
	// queue (prdomain.QueueExit).
	Reason string
}

// PullChanges are the old values of what an edit changed, nil for what it
// didn't.
type PullChanges struct {
	Title, Body *string
	Base        *PullBase
}

// PullBase is the branch and commit a pull request was based on.
type PullBase struct{ Ref, SHA string }

const (
	edited       = "edited"
	demilestoned = "demilestoned"
)

// Why the twin can't make a pull_request delivery.
const (
	pullEmptyBody       = "what changes.body.from is when there was no body isn't documented (open question W21)"
	pullReopenedHead    = "whether a pull request reopened with another head commit sends synchronize too isn't documented (open question W22)"
	pullRenamed         = "what renaming the head or base branch of an open pull request sends isn't documented (open question W23)"
	pullHeadDeleted     = "GitHub closes an open pull request whose head branch is deleted, and the twin doesn't (open question W24)"
	pullLosesFacet      = "whether deleting a label or a milestone is announced for each pull request that has it isn't documented (open question W25)"
	pullLosesUser       = "whether unassigning a collaborator as they are removed, or someone blocked, is announced for each pull request isn't documented (open question W205)"
	pullRetargeted      = "what the automatic change of a deleted base branch sends isn't documented (open question W7)"
	pullAutoMergeOff    = "who GitHub names as the sender when it disables auto-merge itself isn't documented (open question W72)"
	pullAutoMergeQueued = "whether auto-merge is announced as disabled when it adds the pull request to a merge queue isn't documented (open question Q83)"
	pullOtherMilestone  = "whether a pull request that goes from one milestone to another sends demilestoned too isn't documented (open question W100)"
)

// pullRequest is the pull_request event: what an event does to the pull request
// it names, and what it does to others by moving a branch (pullsMoved) or by having
// a merge queue remove them (dequeued).
func pullRequest() Family {
	causes := map[eventlog.Type]Rule{
		prdomain.TypePROpened: onPull(func(_ prdomain.PROpened, _, now prproj.PullState) []Notice {
			return []Notice{pullNotice("opened", AboutPull{Pull: now.ID})}
		}),
		prdomain.TypePREdited:           onPull(pullEdited),
		prdomain.TypePRClosed:           onPull(pullClosed),
		prdomain.TypePRMerged:           onPull(pullAction[prdomain.PRMerged]("closed")),
		prdomain.TypePRReopened:         onPull(pullReopened),
		prdomain.TypePRReadyForReview:   onPull(pullAction[prdomain.PRReadyForReview]("ready_for_review")),
		prdomain.TypePRConvertedToDraft: onPull(pullAction[prdomain.PRConvertedToDraft]("converted_to_draft")),
		prdomain.TypePRReviewRequested: onPull(func(p prdomain.PRReviewRequested, _, now prproj.PullState) []Notice {
			return []Notice{pullNotice("review_requested", AboutPull{Pull: now.ID, Reviewer: p.Reviewer, Team: p.Team})}
		}),
		prdomain.TypePRReviewRequestRemoved: onPull(func(p prdomain.PRReviewRequestRemoved, _, now prproj.PullState) []Notice {
			return []Notice{pullNotice("review_request_removed", AboutPull{Pull: now.ID, Reviewer: p.Reviewer, Team: p.Team})}
		}),
		prdomain.TypeAutoMergeEnabled:  onPull(pullAction[prdomain.AutoMergeEnabled]("auto_merge_enabled")),
		prdomain.TypeAutoMergeDisabled: onPull(pullAutoMergeDisabled),
		prdomain.TypeIssueLabeled: onPull(func(p prdomain.IssueLabeled, _, now prproj.PullState) []Notice {
			return []Notice{pullNotice("labeled", AboutPull{Pull: now.ID, Label: p.Label})}
		}),
		prdomain.TypeIssueUnlabeled: onPull(func(p prdomain.IssueUnlabeled, _, now prproj.PullState) []Notice {
			return []Notice{pullNotice("unlabeled", AboutPull{Pull: now.ID, Label: p.Label})}
		}),
		prdomain.TypeIssueAssigned: onPull(func(p prdomain.IssueAssigned, _, now prproj.PullState) []Notice {
			return []Notice{pullNotice(assigned, AboutPull{Pull: now.ID, Assignee: p.User})}
		}),
		prdomain.TypeIssueUnassigned: onPull(func(p prdomain.IssueUnassigned, _, now prproj.PullState) []Notice {
			return []Notice{pullNotice(unassigned, AboutPull{Pull: now.ID, Assignee: p.User})}
		}),
		prdomain.TypeIssueMilestoned: onPull(pullMilestoned),
		prdomain.TypeIssueDemilestoned: onPull(func(_ prdomain.IssueDemilestoned, was, now prproj.PullState) []Notice {
			return []Notice{pullNotice(demilestoned, AboutPull{Pull: now.ID, Milestone: was.Milestone})}
		}),
		prdomain.TypeIssueLocked:   onPull(pullAction[prdomain.IssueLocked]("locked")),
		prdomain.TypeIssueUnlocked: onPull(pullAction[prdomain.IssueUnlocked]("unlocked")),
		prdomain.TypeLabelDeleted: pullsLosing("unlabeled", pullLosesFacet, func(p prdomain.LabelDeleted) prproj.PullStateFilter {
			return prproj.PullStateFilter{Repo: p.Repo, Label: p.Label}
		}),
		prdomain.TypeMilestoneDeleted: pullsLosing(demilestoned, pullLosesFacet, func(p prdomain.MilestoneDeleted) prproj.PullStateFilter {
			return prproj.PullStateFilter{Repo: p.Repo, Milestone: p.Number}
		}),
		orgdomain.TypeCollaboratorRemoved: pullsLosing(unassigned, pullLosesUser, pullsAssigned),
		orgdomain.TypeUserBlocked:         pullsLosing(unassigned, pullLosesUser, pullsBlocked),
		prdomain.TypePREnqueued:           after(pullEnqueued),
		prdomain.TypeMergeGroupMerged:     pullsLanded(),
		prdomain.TypeHeadRefDeleted:       pullsMoved(),
		prdomain.TypeBranchRenamed:        pullsMoved(),
	}
	// Whatever moves a branch may move a head, a type added later included.
	for _, p := range new(prdomain.Domain).Payloads() {
		if _, moves := p.(prdomain.BranchMove); moves {
			causes[p.EventType()] = pullsMoved()
		}
		if _, ok := causes[p.EventType()]; !ok && prdomain.MovesQueues(p) {
			causes[p.EventType()] = after(func(ctx context.Context, t *Tick, _ eventlog.Payload) error {
				return t.oweInOrder(ctx, nil)
			})
		}
	}
	return Family{Event: "pull_request", Causes: causes}
}

func pullNotice(action string, about AboutPull) Notice { return Notice{Action: action, About: about} }

// pullAction is an action that adds nothing to the pull request.
func pullAction[P eventlog.Payload](action string) func(P, prproj.PullState, prproj.PullState) []Notice {
	return func(_ P, _, now prproj.PullState) []Notice {
		return []Notice{pullNotice(action, AboutPull{Pull: now.ID})}
	}
}

// pullMilestoned announces the milestone entered, and by name the one it
// replaces.
func pullMilestoned(p prdomain.IssueMilestoned, was, now prproj.PullState) []Notice {
	var out []Notice
	if was.Milestone != 0 {
		out = append(out, Notice{Action: demilestoned, Withheld: pullOtherMilestone})
	}
	return append(out, pullNotice(milestoned, AboutPull{Pull: now.ID, Milestone: p.Milestone}))
}

// pullEdited announces what an edit changed: nothing, for one that restates
// what was there, which no API makes an event of.
func pullEdited(_ prdomain.PREdited, was, now prproj.PullState) []Notice {
	var c PullChanges
	if was.Title != now.Title {
		c.Title = &was.Title
	}
	if was.BaseBranch != now.BaseBranch {
		c.Base = &PullBase{Ref: was.BaseBranch, SHA: was.BaseSHA}
	}
	if text(was.Body) != text(now.Body) {
		if was.Body == nil {
			return []Notice{{Action: edited, Withheld: pullEmptyBody}}
		}
		c.Body = was.Body
	}
	if c == (PullChanges{}) {
		return nil
	}
	return []Notice{pullNotice(edited, AboutPull{Pull: now.ID, Changes: c})}
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

const autoMergeDisabled = "auto_merge_disabled"

// pullClosed announces the close, and the end it makes of auto-merge.
func pullClosed(p prdomain.PRClosed, was, now prproj.PullState) []Notice {
	out := pullAction[prdomain.PRClosed]("closed")(p, was, now)
	if was.AutoMerge {
		out = append(out, Notice{Action: autoMergeDisabled, Withheld: pullAutoMergeOff})
	}
	return out
}

// pullAutoMergeDisabled announces auto-merge disabled by someone, with the reason
// its timeline event has (inferred: open question W71).
func pullAutoMergeDisabled(p prdomain.AutoMergeDisabled, _, now prproj.PullState) []Notice {
	end, _ := prdomain.AutoMergeEnds(p)
	return []Notice{pullNotice(autoMergeDisabled, AboutPull{Pull: now.ID, Reason: end.Reason})}
}

func pullReopened(_ prdomain.PRReopened, was, now prproj.PullState) []Notice {
	out := []Notice{pullNotice("reopened", AboutPull{Pull: now.ID})}
	if was.HeadSHA != now.HeadSHA {
		out = append(out, Notice{Action: "synchronize", Withheld: pullReopenedHead})
	}
	return out
}

// onPull is the rule of an event that names a pull request, or an issue, which
// is announced by another webhook event and owes nothing here. own is what it
// owes for that one, given as it was and is; what it does to the others is
// moved's.
func onPull[P eventlog.Payload](own func(p P, was, now prproj.PullState) []Notice) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		open, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{Open: true})
		if err != nil {
			return nil, fmt.Errorf("pull request: %w", err)
		}
		// Nobody has the ID a new pull request will: its opening's sequence.
		was := prproj.PullState{ID: t.Event.Seq}
		if about, ok := any(p).(prdomain.IssueEvent); ok {
			repo, number := about.Issue()
			named, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{Repo: repo, Number: number})
			if err != nil {
				return nil, fmt.Errorf("pull request: %w", err)
			}
			if len(named) == 0 {
				return nil, nil // an issue
			}
			was = named[0]
		}
		return func(ctx context.Context) error {
			now, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{ID: was.ID})
			if err != nil {
				return fmt.Errorf("pull request: %w", err)
			}
			if len(now) != 1 {
				return fmt.Errorf("%w: %s names no pull request", ErrRule, t.Event.Type())
			}
			notices := []pullOwed{}
			for _, n := range own(p, was, now[0]) {
				notices = append(notices, pullOwed{pull: now[0], notice: n})
			}
			return t.owePulls(ctx, open, notices)
		}, nil
	})
}

// pullsMoved is the rule of an event that names a branch.
func pullsMoved() Rule {
	return before(func(ctx context.Context, t *Tick, _ eventlog.Payload) (After, error) {
		open, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{Open: true})
		if err != nil {
			return nil, fmt.Errorf("pull requests moved: %w", err)
		}
		return func(ctx context.Context) error { return t.owePulls(ctx, open, nil) }, nil
	})
}

// pullEnqueued announces a pull request added to a merge queue, by name with the end
// of the auto-merge that added it.
func pullEnqueued(ctx context.Context, t *Tick, p prdomain.PREnqueued) error {
	now, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{Repo: p.Repo, Number: p.Number})
	if err != nil {
		return fmt.Errorf("pull request enqueued: %w", err)
	}
	notices := make([]pullOwed, 0, len(now))
	for _, pr := range now {
		notices = append(notices, pullOwed{pull: pr, notice: pullNotice("enqueued", AboutPull{Pull: pr.ID})})
		if p.Auto {
			notices = append(notices, pullOwed{pull: pr, notice: Notice{Action: autoMergeDisabled, Withheld: pullAutoMergeQueued}})
		}
	}
	return t.oweInOrder(ctx, notices)
}

// pullsLanded is pullsMoved for a merge queue's landing, which closes each pull
// request it lands.
func pullsLanded() Rule {
	return before(func(ctx context.Context, t *Tick, p prdomain.MergeGroupMerged) (After, error) {
		open, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{Open: true})
		if err != nil {
			return nil, fmt.Errorf("pull requests landed: %w", err)
		}
		return func(ctx context.Context) error {
			var notices []pullOwed
			for _, number := range p.Numbers {
				landed, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{Repo: p.Repo, Number: number})
				if err != nil {
					return fmt.Errorf("pull requests landed: %w", err)
				}
				for _, pr := range landed {
					notices = append(notices, pullOwed{pull: pr, notice: pullNotice("closed", AboutPull{Pull: pr.ID})})
				}
			}
			return t.owePulls(ctx, open, notices)
		}, nil
	})
}

// pullsAssigned are a removed collaborator's pull requests in the repository.
func pullsAssigned(p orgdomain.CollaboratorRemoved) prproj.PullStateFilter {
	return prproj.PullStateFilter{Repo: p.Repo, Assignee: p.User}
}

// pullsBlocked are a blocked user's in the blocker's repositories.
func pullsBlocked(p orgdomain.UserBlocked) prproj.PullStateFilter {
	return prproj.PullStateFilter{Owner: p.Blocker, Assignee: p.User}
}

// pullsLosing withholds the action for every pull request that has what the
// event deletes or takes from it.
func pullsLosing[P eventlog.Payload](action, reason string, has func(P) prproj.PullStateFilter) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		losing, err := t.Pulls.PullStates(ctx, has(p))
		if err != nil {
			return nil, fmt.Errorf("pull requests: %w", err)
		}
		return func(ctx context.Context) error {
			for _, pr := range losing {
				if err := t.Owe(ctx, Notice{Action: action, To: Repository(pr.RepoID), Withheld: reason}); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}

// pullOwed is a notice about a pull request, before it has its audience.
type pullOwed struct {
	pull   prproj.PullState
	notice Notice
}

// owePulls owes the notices given, for each pull request open both before the
// event and after those of its branches the event moved, and one for each code
// owner the event asked (W70).
func (t *Tick) owePulls(ctx context.Context, open []prproj.PullState, notices []pullOwed) error {
	still, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{Open: true})
	if err != nil {
		return fmt.Errorf("pull requests moved: %w", err)
	}
	now := make(map[int64]prproj.PullState, len(still))
	for _, pr := range still {
		now[pr.ID] = pr
	}
	for _, was := range open {
		if is, ok := now[was.ID]; ok {
			for _, n := range t.moved(was, is) {
				notices = append(notices, pullOwed{pull: is, notice: n})
			}
		}
	}
	reached, err := t.mergedAnotherWay(ctx)
	if err != nil {
		return err
	}
	for _, pr := range reached {
		notices = append(notices, pullOwed{pull: pr, notice: pullNotice(closed, AboutPull{Pull: pr.ID})})
	}
	asked, err := t.Pulls.OwnersAsked(ctx, t.Event.Seq)
	if err != nil {
		return fmt.Errorf("pull requests moved: %w", err)
	}
	for _, pr := range still {
		for _, o := range asked[pr.ID] {
			about := AboutPull{Pull: pr.ID, Reviewer: o.Name}
			if o.Team {
				about.Reviewer, about.Team = "", o.Name
			}
			notices = append(notices, pullOwed{pull: pr, notice: pullNotice("review_requested", about)})
		}
	}
	return t.oweInOrder(ctx, notices)
}

// mergedAnotherWay are the pull requests whose base took in their head by the event, which
// isn't their merge.
func (t *Tick) mergedAnotherWay(ctx context.Context) ([]prproj.PullState, error) {
	merged, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{MergedBy: t.Event.Seq})
	if err != nil {
		return nil, fmt.Errorf("pull requests merged: %w", err)
	}
	var number []int
	switch p := t.Event.Payload.(type) {
	case prdomain.PRMerged:
		number = []int{p.Number}
	case prdomain.MergeGroupMerged:
		number = p.Numbers
	}
	return slices.DeleteFunc(merged, func(pr prproj.PullState) bool { return slices.Contains(number, pr.Number) }), nil
}

// oweInOrder owes the notices, and after them one for each pull request that the
// event had leave a merge queue: by repository and number, with a pull request's in
// that order. A queue's bot removes them, but for one that someone dequeued.
func (t *Tick) oweInOrder(ctx context.Context, notices []pullOwed) error {
	left, err := t.Pulls.QueueRemovals(ctx, t.Event.Seq)
	if err != nil {
		return fmt.Errorf("pull requests dequeued: %w", err)
	}
	for _, r := range left {
		n := pullNotice("dequeued", AboutPull{Pull: r.PullID, Reason: string(r.Reason)})
		if r.Reason != prdomain.ExitManual {
			n.Sender = orgdomain.MergeQueueBot
		}
		notices = append(notices, pullOwed{pull: prproj.PullState{ID: r.PullID, RepoID: r.RepoID, Number: r.Number}, notice: n})
	}
	slices.SortStableFunc(notices, func(a, b pullOwed) int {
		return cmp.Or(cmp.Compare(a.pull.RepoID, b.pull.RepoID), cmp.Compare(a.pull.Number, b.pull.Number))
	})
	for _, n := range notices {
		n.notice.To = Repository(n.pull.RepoID)
		if err := t.Owe(ctx, n.notice); err != nil {
			return err
		}
	}
	return nil
}

// moved is what an open pull request's own webhook event says of its branches
// as the event moved them, and of the auto-merge it ended.
func (t *Tick) moved(was, now prproj.PullState) []Notice {
	var out []Notice
	if was.HeadSHA != now.HeadSHA {
		out = append(out, pullNotice("synchronize", AboutPull{Pull: now.ID, Before: was.HeadSHA, After: now.HeadSHA}))
	}
	_, renamed := t.Event.Payload.(prdomain.BranchRenamed)
	_, own := t.Event.Payload.(prdomain.PREdited) // its own notice has the new base
	switch {
	case was.BaseBranch == now.BaseBranch || own:
	case renamed:
		out = append(out, Notice{Action: edited, Withheld: pullRenamed})
	default:
		out = append(out, Notice{Action: edited, Withheld: pullRetargeted})
	}
	if was.HeadBranch != now.HeadBranch {
		out = append(out, Notice{Withheld: pullRenamed})
	}
	if _, own := t.Event.Payload.(prdomain.AutoMergeDisabled); was.AutoMerge && !now.AutoMerge && !own {
		out = append(out, Notice{Action: autoMergeDisabled, Withheld: pullAutoMergeOff})
	}
	if !was.HeadDeleted && now.HeadDeleted {
		out = append(out, Notice{Action: "closed", Withheld: pullHeadDeleted})
	}
	return out
}
