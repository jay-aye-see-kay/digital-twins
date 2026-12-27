package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutIssue is what an issues payload is about: the plain issue, by its ID,
// and what its action adds.
type AboutIssue struct {
	Issue int64
	// Title and Body are edited's: the old values, nil for what didn't change.
	Title, Body *string
	// Label is the name of labeled's or unlabeled's label, Assignee the login of
	// assigned's or unassigned's, Milestone the number of milestoned's or
	// demilestoned's, and Type the ID of typed's or untyped's.
	Label, Assignee string
	Milestone       int
	Type            int64
}

// The actions that are owed in one place and withheld in another.
const (
	closed     = "closed"
	opened     = "opened"
	labeled    = "labeled"
	assigned   = "assigned"
	unassigned = "unassigned"
	milestoned = "milestoned"
	typed      = "typed"
	untyped    = "untyped"
)

// Why the twin can't make an issues delivery.
const (
	issueEmptyBody   = "what changes.body.from is when there was no body isn't documented (open question W21)"
	issueLosesFacet  = "whether deleting a label or a milestone is announced for each issue that has it isn't documented (open question W25)"
	issueLosesUser   = "whether unassigning a collaborator as they are removed, or someone blocked, is announced for each issue isn't documented (open question W205)"
	issueOpenedWith  = "whether what an issue is opened with is announced besides its opening isn't documented (open question W80)"
	issueOtherStone  = "whether moving an issue to another milestone announces its leaving the first isn't documented (open question W81)"
	issueOtherType   = "whether another type for an issue that has one is typed, untyped or both isn't documented (open question W81)"
	issueTransferred = "which moment a transferred issue's two halves are of, and what an App that reads only one of the repositories is told, isn't documented (open question W82)"
	issueOtherReason = "what giving a closed issue another reason sends isn't documented (open question W83)"
	issueStatusMoved = "whether an issue's status that follows its state or its assignees is announced isn't documented (open question W84)"
	issueTypeGone    = "whether deleting an issue type is announced for each issue that has it isn't documented (open question W87)"
	issueClosedByPR  = "GitHub closes an issue when a pull request that says it closes it is merged into the default branch, and the twin doesn't (open question W88)"
)

// issues is the issues event: what happens to a plain issue. The same on a pull
// request is pull_request's.
func issues() Family { //nolint:funlen // a row an event
	causes := map[eventlog.Type]Rule{
		prdomain.TypeIssueOpened: after(issueOpened),
		prdomain.TypeIssueEdited: onIssue(issueEdited),
		prdomain.TypeIssueClosed: onIssue(issueAction[prdomain.IssueClosed](closed)),
		prdomain.TypeIssueReopened: onIssue(
			issueAction[prdomain.IssueReopened]("reopened")),
		prdomain.TypeIssueReasonChanged: onIssue(func(prdomain.IssueReasonChanged, prproj.IssueState, prproj.IssueState) []Notice {
			return []Notice{{Action: statusChanged, Withheld: issueOtherReason}}
		}),
		// The issue as it was, so rendered before it goes.
		prdomain.TypeIssueDeleted: before(func(ctx context.Context, t *Tick, p prdomain.IssueDeleted) (After, error) {
			gone, err := t.issuesThat(ctx, prproj.IssueStateFilter{Repo: p.Repo, Number: p.Number})
			if err != nil {
				return nil, err
			}
			return nil, t.oweIssues(ctx, gone, func(is prproj.IssueState) Notice { return issueNotice(deleted, AboutIssue{Issue: is.ID}) })
		}),
		prdomain.TypeIssueTransferred: after(func(ctx context.Context, t *Tick, p prdomain.IssueTransferred) error {
			if err := t.oweIn(ctx, p.Repo, Notice{Action: "transferred", Withheld: issueTransferred}); err != nil {
				return err
			}
			return t.oweIn(ctx, p.To, Notice{Action: opened, Withheld: issueTransferred})
		}),
		prdomain.TypeIssueAssigned: onIssue(func(p prdomain.IssueAssigned, _, now prproj.IssueState) []Notice {
			return []Notice{issueNotice(assigned, AboutIssue{Issue: now.ID, Assignee: p.User})}
		}),
		prdomain.TypeIssueUnassigned: onIssue(func(p prdomain.IssueUnassigned, _, now prproj.IssueState) []Notice {
			return []Notice{issueNotice(unassigned, AboutIssue{Issue: now.ID, Assignee: p.User})}
		}),
		prdomain.TypeIssueLabeled: onIssue(func(p prdomain.IssueLabeled, _, now prproj.IssueState) []Notice {
			return []Notice{issueNotice(labeled, AboutIssue{Issue: now.ID, Label: p.Label})}
		}),
		prdomain.TypeIssueUnlabeled: onIssue(func(p prdomain.IssueUnlabeled, _, now prproj.IssueState) []Notice {
			return []Notice{issueNotice("unlabeled", AboutIssue{Issue: now.ID, Label: p.Label})}
		}),
		prdomain.TypeIssueMilestoned: onIssue(issueMilestoned),
		prdomain.TypeIssueDemilestoned: onIssue(func(_ prdomain.IssueDemilestoned, was, now prproj.IssueState) []Notice {
			return []Notice{issueNotice(demilestoned, AboutIssue{Issue: now.ID, Milestone: was.Milestone})}
		}),
		prdomain.TypeIssueLocked:      onIssue(issueAction[prdomain.IssueLocked]("locked")),
		prdomain.TypeIssueUnlocked:    onIssue(issueAction[prdomain.IssueUnlocked]("unlocked")),
		prdomain.TypeIssuePinned:      onIssue(issueAction[prdomain.IssuePinned]("pinned")),
		prdomain.TypeIssueUnpinned:    onIssue(issueAction[prdomain.IssueUnpinned]("unpinned")),
		prdomain.TypeIssueTypeChanged: onIssue(issueTyped),
		prdomain.TypeLabelDeleted: issuesWithheld("unlabeled", issueLosesFacet, func(p prdomain.LabelDeleted) prproj.IssueStateFilter {
			return prproj.IssueStateFilter{Repo: p.Repo, Label: p.Label}
		}),
		prdomain.TypeMilestoneDeleted: issuesWithheld(demilestoned, issueLosesFacet, func(p prdomain.MilestoneDeleted) prproj.IssueStateFilter {
			return prproj.IssueStateFilter{Repo: p.Repo, Milestone: p.Number}
		}),
		orgdomain.TypeCollaboratorRemoved: issuesWithheld(unassigned, issueLosesUser, issuesAssigned),
		orgdomain.TypeUserBlocked:         issuesWithheld(unassigned, issueLosesUser, issuesBlocked),
		orgdomain.TypeIssueTypeDeleted: issuesWithheld(untyped, issueTypeGone, func(p orgdomain.IssueTypeDeleted) prproj.IssueStateFilter {
			return prproj.IssueStateFilter{TypeID: p.ID}
		}),
		prdomain.TypePRMerged:         after(issuesMerged),
		prdomain.TypeMergeGroupMerged: after(issuesMerged),
	}
	for _, p := range new(prdomain.Domain).Payloads() {
		if _, moves := p.(prdomain.BranchMove); moves {
			causes[p.EventType()] = after(issuesMerged)
		}
	}
	return Family{Event: "issues", Causes: causes}
}

// issuesAssigned are a removed collaborator's issues in the repository.
func issuesAssigned(p orgdomain.CollaboratorRemoved) prproj.IssueStateFilter {
	return prproj.IssueStateFilter{Repo: p.Repo, Assignee: p.User}
}

// issuesBlocked are a blocked user's in the blocker's repositories.
func issuesBlocked(p orgdomain.UserBlocked) prproj.IssueStateFilter {
	return prproj.IssueStateFilter{Owner: p.Blocker, Assignee: p.User}
}

const statusChanged = "status_changed"

func issueNotice(action string, about AboutIssue) Notice { return Notice{Action: action, About: about} }

// issueAction is an action that adds nothing to the issue.
func issueAction[P prdomain.IssueEvent](action string) func(P, prproj.IssueState, prproj.IssueState) []Notice {
	return func(_ P, _, now prproj.IssueState) []Notice {
		return []Notice{issueNotice(action, AboutIssue{Issue: now.ID})}
	}
}

// issueOpened announces the opening, and by name each thing the issue was opened
// with, in the order its timeline has them.
func issueOpened(ctx context.Context, t *Tick, p prdomain.IssueOpened) error {
	notices := []Notice{issueNotice(opened, AboutIssue{Issue: ids.Child(t.Event.Seq, 1)})}
	with := func(action string, n int) {
		for range n {
			notices = append(notices, Notice{Action: action, Withheld: issueOpenedWith})
		}
	}
	if p.Milestone != 0 {
		with(milestoned, 1)
	}
	with(assigned, len(p.Assignees))
	with(labeled, len(p.Labels))
	if p.Type != "" {
		with(typed, 1)
	}
	for _, n := range notices {
		if err := t.oweIn(ctx, p.Repo, n); err != nil {
			return err
		}
	}
	return nil
}

// issueEdited announces what an edit changed: nothing, for one that restates
// what was there, which no API makes an event of.
func issueEdited(_ prdomain.IssueEdited, was, now prproj.IssueState) []Notice {
	about := AboutIssue{Issue: now.ID}
	if was.Title != now.Title {
		about.Title = &was.Title
	}
	if text(was.Body) != text(now.Body) {
		if text(was.Body) == "" {
			return []Notice{{Action: edited, Withheld: issueEmptyBody}}
		}
		about.Body = was.Body
	}
	if about.Title == nil && about.Body == nil {
		return nil
	}
	return []Notice{issueNotice(edited, about)}
}

func issueMilestoned(p prdomain.IssueMilestoned, was, now prproj.IssueState) []Notice {
	var out []Notice
	if was.Milestone != 0 {
		out = append(out, Notice{Action: demilestoned, Withheld: issueOtherStone})
	}
	return append(out, issueNotice(milestoned, AboutIssue{Issue: now.ID, Milestone: p.Milestone}))
}

func issueTyped(_ prdomain.IssueTypeChanged, was, now prproj.IssueState) []Notice {
	switch {
	case was.TypeID == 0:
		return []Notice{issueNotice(typed, AboutIssue{Issue: now.ID, Type: now.TypeID})}
	case now.TypeID == 0:
		return []Notice{issueNotice(untyped, AboutIssue{Issue: now.ID, Type: was.TypeID})}
	}
	return []Notice{{Withheld: issueOtherType}}
}

// onIssue is the rule of an event that names a plain issue, or a pull request,
// which is announced by another webhook event and owes nothing here. own is
// what it owes, given the issue as it was and is; a planning status that moved
// with it is added.
func onIssue[P prdomain.IssueEvent](own func(p P, was, now prproj.IssueState) []Notice) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		repo, number := p.Issue()
		named, err := t.issuesThat(ctx, prproj.IssueStateFilter{Repo: repo, Number: number})
		if err != nil {
			return nil, err
		}
		if len(named) == 0 {
			return nil, nil // a pull request
		}
		was := named[0]
		return func(ctx context.Context) error {
			now, err := t.issuesThat(ctx, prproj.IssueStateFilter{ID: was.ID})
			if err != nil {
				return err
			}
			if len(now) != 1 {
				return fmt.Errorf("%w: %s leaves no issue", ErrRule, t.Event.Type())
			}
			notices := own(p, was, now[0])
			if _, told := any(p).(prdomain.IssueReasonChanged); !told {
				notices = append(notices, statusMoved(was, now[0])...)
			}
			for _, n := range notices {
				if err := t.oweIssues(ctx, now, func(prproj.IssueState) Notice { return n }); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}

// issuesMerged withholds the closing of each issue that a pull request the event merged says
// it closes, by a merge of its own, a queue's or another way.
func issuesMerged(ctx context.Context, t *Tick, _ eventlog.Payload) error {
	merged, err := t.Pulls.PullStates(ctx, prproj.PullStateFilter{MergedBy: t.Event.Seq})
	if err != nil {
		return fmt.Errorf("%s: %w", t.event, err)
	}
	for _, pr := range merged {
		closes, err := t.issuesThat(ctx, prproj.IssueStateFilter{ClosedByRepoID: pr.RepoID, ClosedBy: pr.Number})
		if err != nil {
			return err
		}
		if err := t.oweIssues(ctx, closes, func(prproj.IssueState) Notice { return Notice{Action: closed, Withheld: issueClosedByPR} }); err != nil {
			return err
		}
	}
	return nil
}

// issuesWithheld withholds the action for every issue that the event does
// something to without naming it, found before it is applied, and beside it a
// planning status that moved with it, as onIssue does.
func issuesWithheld[P eventlog.Payload](action, reason string, which func(P) prproj.IssueStateFilter) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		found, err := t.issuesThat(ctx, which(p))
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			for _, was := range found {
				now, err := t.issuesThat(ctx, prproj.IssueStateFilter{ID: was.ID})
				if err != nil {
					return err
				}
				if len(now) != 1 {
					return fmt.Errorf("%w: %s leaves no issue", ErrRule, t.Event.Type())
				}
				notices := append([]Notice{{Action: action, Withheld: reason}}, statusMoved(was, now[0])...)
				for _, n := range notices {
					if err := t.oweIssues(ctx, now, func(prproj.IssueState) Notice { return n }); err != nil {
						return err
					}
				}
			}
			return nil
		}, nil
	})
}

// statusMoved withholds status_changed for an issue whose planning status isn't
// what it was.
func statusMoved(was, now prproj.IssueState) []Notice {
	if was.Planning() == now.Planning() {
		return nil
	}
	return []Notice{{Action: statusChanged, Withheld: issueStatusMoved}}
}

func (t *Tick) issuesThat(ctx context.Context, f prproj.IssueStateFilter) ([]prproj.IssueState, error) {
	found, err := t.Pulls.IssueStates(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", t.event, err)
	}
	return found, nil
}

// oweIssues owes a notice about each issue, to the Apps on its repository.
func (t *Tick) oweIssues(ctx context.Context, about []prproj.IssueState, notice func(prproj.IssueState) Notice) error {
	for _, is := range about {
		n := notice(is)
		n.To = Repository(is.RepoID)
		if err := t.Owe(ctx, n); err != nil {
			return err
		}
	}
	return nil
}
