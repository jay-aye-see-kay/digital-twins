package story

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// OpenIssue opens a plain issue in the repository, by author. Describe it
// straight away (Body, Labels, Assign, InMilestone); it is opened at the next
// step, with the repository's next number (pull requests share the counter),
// and the author acts for its later steps.
func (r *RepoRef) OpenIssue(author, title string) *Issue {
	is := &Issue{w: r.w, repo: r.name, actor: author, opened: prdomain.IssueOpened{Repo: r.name, Title: title}}
	r.w.stage(is)
	return is
}

// Issue refers to an existing issue by number: a plain issue, or a pull
// request's issue facet (its labels, milestone, assignees, lock, comments and
// reactions are the same rows). It has no default actor: say who acts with
// By.
func (r *RepoRef) Issue(number int) *Issue {
	r.w.settle()
	return &Issue{w: r.w, repo: r.name, number: number, actor: r.actor, created: true}
}

// Issue is an issue in the story. Until the next step an opened one is only
// being described; after that it exists and steps are events.
type Issue struct {
	w       *World
	repo    string
	number  int
	actor   string
	opened  prdomain.IssueOpened
	created bool
}

func (i *Issue) create() {
	i.number = i.w.nextNumber(i.repo)
	i.w.emit(i.actor, i.opened)
	i.created = true
}

// Number is the issue's number in its repository. For one just opened it is
// the repository's next, and reading it opens the issue.
func (i *Issue) Number() int {
	i.w.settle()
	return i.number
}

// Repo is the issue's repository, "owner/name".
func (i *Issue) Repo() string { return i.repo }

// Body sets the description the issue is opened with.
func (i *Issue) Body(body string) *Issue {
	if i.w.staged(i, "Issue.Body") {
		i.opened.Body = body
	}
	return i
}

// WithLabels opens the issue with labels that exist (the opener needs triage).
func (i *Issue) WithLabels(names ...string) *Issue {
	if i.w.staged(i, "Issue.WithLabels") {
		i.opened.Labels = append(i.opened.Labels, names...)
	}
	return i
}

// WithAssignees opens the issue with users assigned (the opener needs triage).
func (i *Issue) WithAssignees(users ...string) *Issue {
	if i.w.staged(i, "Issue.WithAssignees") {
		i.opened.Assignees = append(i.opened.Assignees, users...)
	}
	return i
}

// InMilestone opens the issue in a milestone, by number (the opener needs
// triage).
func (i *Issue) InMilestone(number int) *Issue {
	if i.w.staged(i, "Issue.InMilestone") {
		i.opened.Milestone = number
	}
	return i
}

// By says who acts for the issue's events from now on. For one that is still
// being described it sets who opens it; for one that exists it returns a
// handle acting as someone else and leaves this one as it was.
func (i *Issue) By(actor string) *Issue {
	if i.w.pending == creation(i) {
		i.actor = actor
		return i
	}
	cp := *i
	cp.actor = actor
	return &cp
}

// At sets the time of the next event, the opening if it is still waiting.
func (i *Issue) At(t time.Time) *Issue {
	i.w.setCursor(t)
	return i
}

// do emits the event ev makes, once a staged issue has its number.
func (i *Issue) do(ev func() prdomain.IssueEvent) *Issue {
	i.w.settle()
	i.w.emit(i.actor, ev())
	return i
}

// Edit changes a plain issue's title or body; each pointer that is set
// changes.
func (i *Issue) Edit(title, body *string) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueEdited{Repo: i.repo, Number: i.number, Title: title, Body: body}
	})
}

// Close closes a plain issue, with a reason ("" is completed).
func (i *Issue) Close(reason prdomain.StateReason) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueClosed{Repo: i.repo, Number: i.number, Reason: reason}
	})
}

// CloseAsDuplicate closes a plain issue as a duplicate of another.
func (i *Issue) CloseAsDuplicate(of int) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueClosed{Repo: i.repo, Number: i.number, Reason: prdomain.Duplicate, DuplicateOf: of}
	})
}

// ChangeReason changes why a closed plain issue is closed (card 091).
func (i *Issue) ChangeReason(reason prdomain.StateReason) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueReasonChanged{Repo: i.repo, Number: i.number, Reason: reason}
	})
}

// Type gives a plain issue one of its owner's issue types by name, or none
// with "" (card 091).
func (i *Issue) Type(name string) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueTypeChanged{Repo: i.repo, Number: i.number, Type: name}
	})
}

// Reopen reopens a closed plain issue.
func (i *Issue) Reopen() *Issue {
	return i.do(func() prdomain.IssueEvent { return prdomain.IssueReopened{Repo: i.repo, Number: i.number} })
}

// Label adds a label that exists.
func (i *Issue) Label(name string) *Issue {
	return i.do(func() prdomain.IssueEvent { return prdomain.IssueLabeled{Repo: i.repo, Number: i.number, Label: name} })
}

// Unlabel removes a label.
func (i *Issue) Unlabel(name string) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueUnlabeled{Repo: i.repo, Number: i.number, Label: name}
	})
}

// Milestone puts the issue in a milestone, by number.
func (i *Issue) Milestone(number int) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueMilestoned{Repo: i.repo, Number: i.number, Milestone: number}
	})
}

// Demilestone takes the issue out of its milestone.
func (i *Issue) Demilestone() *Issue {
	return i.do(func() prdomain.IssueEvent { return prdomain.IssueDemilestoned{Repo: i.repo, Number: i.number} })
}

// Assign assigns a user.
func (i *Issue) Assign(user string) *Issue {
	return i.do(func() prdomain.IssueEvent { return prdomain.IssueAssigned{Repo: i.repo, Number: i.number, User: user} })
}

// Unassign removes an assignee.
func (i *Issue) Unassign(user string) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueUnassigned{Repo: i.repo, Number: i.number, User: user}
	})
}

// Lock locks the conversation, with a reason or "".
func (i *Issue) Lock(reason prdomain.LockReason) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueLocked{Repo: i.repo, Number: i.number, Reason: reason}
	})
}

// Unlock unlocks the conversation.
func (i *Issue) Unlock() *Issue {
	return i.do(func() prdomain.IssueEvent { return prdomain.IssueUnlocked{Repo: i.repo, Number: i.number} })
}

// Subscribe makes the acting user watch the conversation (card 101).
func (i *Issue) Subscribe() *Issue { return i.subscription(orgdomain.Subscribed) }

// Ignore makes the acting user ignore the conversation.
func (i *Issue) Ignore() *Issue { return i.subscription(orgdomain.Ignored) }

// Unsubscribe removes the acting user's subscription to the conversation.
func (i *Issue) Unsubscribe() *Issue { return i.subscription(orgdomain.Unsubscribed) }

func (i *Issue) subscription(state orgdomain.Subscription) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.IssueSubscriptionSet{Repo: i.repo, Number: i.number, State: state}
	})
}

// Comment posts a comment in the conversation.
func (i *Issue) Comment(body string) *IssueComment {
	i.w.settle() // a staged issue gets its number here
	return comment(i.w, i.actor, i.repo, i.number, body)
}

// React adds a reaction to the issue itself.
func (i *Issue) React(content prdomain.Content) *Issue {
	i.w.settle()
	react(i.w, i.actor, i.repo, i.number, prdomain.OnIssue, 0, content)
	return i
}

// Unreact takes the actor's reaction back from the issue (id 0) or one of its
// comments.
func (i *Issue) Unreact(subject prdomain.Subject, id int64, content prdomain.Content) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.ReactionRemoved{Repo: i.repo, Number: i.number, Subject: subject, ID: id, Content: content}
	})
}
