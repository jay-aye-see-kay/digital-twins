package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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

func (p IssueTransferred) apply(d *Domain, _ eventlog.Event) { d.state(p.To).nextNumber++ }

// Issue implements IssueEvent: the issue where it was.
func (p IssueTransferred) Issue() (string, int) { return p.Repo, p.Number }
