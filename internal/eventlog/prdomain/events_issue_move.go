package prdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// An issue leaving its repository (card 092): deleted, or transferred to
// another. Its number stays used in the repository it leaves: nothing
// frees a number (docs/domain-issues.md).
const (
	TypeIssueDeleted     eventlog.Type = "issue_deleted"
	TypeIssueTransferred eventlog.Type = "issue_transferred"
)

func issueMovePayloads() []eventlog.Payload {
	return []eventlog.Payload{IssueDeleted{}, IssueTransferred{}}
}

// IssueDeleted is a repository admin deleting a plain issue, with its
// comments and reactions. Captured (issues-graphql 166 to 170): bravo, with
// write, and charlie got NOT_FOUND, admin deleted it, and then the number
// and the node were not found. Admin is believed from GitHub's docs; a pull
// request can't be deleted (believed).
type IssueDeleted struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (IssueDeleted) EventType() eventlog.Type { return TypeIssueDeleted }

func (p IssueDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Admin)
	if err != nil {
		return err
	}
	_, err = a.rs.plainIssue(p.Number)
	return err
}

func (p IssueDeleted) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	d.unlink(rs, rs.issues[p.Number])
	delete(rs.issues, p.Number)
}

// Issue implements IssueEvent.
func (p IssueDeleted) Issue() (string, int) { return p.Repo, p.Number }

// IssueTransferred is someone with write on both repositories moving a plain
// issue to another repository of the same owner (captured: admin's
// transferIssue, issues-graphql 164, gave it the target's next number).
// Believed, from GitHub's docs: write on both, and the same owner; the
// issue keeps its comments, reactions, assignees, lock, state and type; a
// label is kept where the target has one of the same name, and the
// milestone where it has one of the same title; the rest are dropped. A
// private repository's issue can't go to a public one (a handler refuses
// it: the domain doesn't know visibility). Its database ID stays, so its
// node ID, which holds the repository's, changes (believed).
type IssueTransferred struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	To     string `json:"to"`
}

// EventType implements eventlog.Payload.
func (IssueTransferred) EventType() eventlog.Type { return TypeIssueTransferred }

func (p IssueTransferred) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if _, err := a.rs.plainIssue(p.Number); err != nil {
		return err
	}
	if _, err := d.repoAccess(ev, p.To, orgdomain.Write); err != nil {
		return fmt.Errorf("the repository transferred to: %w", err)
	}
	from, _, _ := orgdomain.SplitRepo(p.Repo)
	to, _, _ := orgdomain.SplitRepo(p.To)
	switch {
	case fold(p.Repo) == fold(p.To):
		return fmt.Errorf("%w: #%d is already in %s", eventlog.ErrInvalid, p.Number, p.Repo)
	case fold(from) != fold(to):
		return fmt.Errorf("%w: %s and %s have different owners", eventlog.ErrInvalid, p.Repo, p.To)
	}
	return nil
}

func (p IssueTransferred) apply(d *Domain, _ eventlog.Event) {
	rs, target := d.state(p.Repo), d.state(p.To)
	is := rs.issues[p.Number]
	d.unlink(rs, is)
	delete(rs.issues, p.Number)
	is.number = target.nextNumber
	is.home = target
	for l := range is.labels {
		if target.labels[l] == nil {
			delete(is.labels, l)
		}
	}
	is.milestone = target.milestoneTitled(milestoneTitle(rs, is.milestone))
	target.issues[is.number] = is
	target.nextNumber++
}

// Issue implements IssueEvent: the issue where it was.
func (p IssueTransferred) Issue() (string, int) { return p.Repo, p.Number }

// milestoneTitle is the title of milestone number n, "" for none.
func milestoneTitle(rs *repoState, n int) string {
	if m := rs.milestones[n]; m != nil {
		return m.title
	}
	return ""
}

// milestoneTitled is the number of the repository's first milestone with the
// title, 0 for none (or for the title "").
func (rs *repoState) milestoneTitled(title string) int {
	if title == "" {
		return 0
	}
	numbers := make([]int, 0, len(rs.milestones))
	for n := range rs.milestones {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	for _, n := range numbers {
		if rs.milestones[n].title == title {
			return n
		}
	}
	return 0
}
