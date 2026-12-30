package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for an issue (card 089, docs/domain-issues.md): a plain issue's
// own life, and the facets an issue and a pull request share. A facet event
// names a number, which may be a plain issue or a pull request, so each
// facet is written once.
const (
	TypeIssueOpened       eventlog.Type = "issue_opened"
	TypeIssueEdited       eventlog.Type = "issue_edited"
	TypeIssueClosed       eventlog.Type = "issue_closed"
	TypeIssueReopened     eventlog.Type = "issue_reopened"
	TypeIssueLabeled      eventlog.Type = "issue_labeled"
	TypeIssueUnlabeled    eventlog.Type = "issue_unlabeled"
	TypeIssueMilestoned   eventlog.Type = "issue_milestoned"
	TypeIssueDemilestoned eventlog.Type = "issue_demilestoned"
	TypeIssueAssigned     eventlog.Type = "issue_assigned"
	TypeIssueUnassigned   eventlog.Type = "issue_unassigned"
	TypeIssueLocked       eventlog.Type = "issue_locked"
	TypeIssueUnlocked     eventlog.Type = "issue_unlocked"
)

func issuePayloads() []eventlog.Payload {
	return []eventlog.Payload{
		IssueOpened{}, IssueEdited{}, IssueClosed{}, IssueReopened{}, IssueLabeled{}, IssueUnlabeled{}, IssueMilestoned{},
		IssueDemilestoned{}, IssueAssigned{}, IssueUnassigned{}, IssueLocked{}, IssueUnlocked{},
	}
}

// StateReason is why a plain issue is closed, or that it was reopened, as
// REST's state_reason (captured 2026-12-03, issues-rest: completed, by
// default, not_planned and duplicate on a close; reopened on a reopen).
type StateReason string

// State reasons.
const (
	Completed  StateReason = "completed"
	NotPlanned StateReason = "not_planned"
	Duplicate  StateReason = "duplicate"
	Reopened   StateReason = "reopened"
)

// Closes refuses a reason that no close has.
func (r StateReason) Closes() error {
	if r != Completed && r != NotPlanned && r != Duplicate {
		return fmt.Errorf("%w: close reason %q (want completed, not_planned or duplicate)", eventlog.ErrInvalid, r)
	}
	return nil
}

// IssueOpened is someone who can see the repository opening a plain issue.
// It takes the repository's next number, the counter pull requests share.
// The labels, assignees and milestone are the ones GitHub's create applied:
// only someone with triage can set them (GitHub drops them for anyone else,
// so a handler leaves them out of the event; captured 2026-12-03, issues-rest:
// bravo's set all three, charlie's had none). The labels go on in the order
// given, and the issue's database ID is ids.Child of the event's sequence, as
// a pull request's issue facet's.
type IssueOpened struct {
	Repo      string   `json:"repo"`
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	Assignees []string `json:"assignees,omitempty"`
	Milestone int      `json:"milestone,omitempty"`
	// Type is the name of one of the repository owner's enabled issue types
	// (card 091), "" for none. Like the other facets it needs triage.
	Type string `json:"type,omitempty"`
}

// EventType implements eventlog.Payload.
func (IssueOpened) EventType() eventlog.Type { return TypeIssueOpened }

func (p IssueOpened) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	is := newIssue(rs.nextNumber, ev.Actor, p.Title, p.Body)
	for _, l := range p.Labels {
		is.labels[fold(l)] = true
	}
	for _, u := range p.Assignees {
		is.assignees[fold(u)] = true
	}
	is.milestone = p.Milestone
	if t, err := d.issueType(p.Repo, p.Type); err == nil {
		is.typeID = t.ID
	}
	rs.issues[rs.nextNumber] = is
	rs.nextNumber++
}

// IssueEdited is the author, or someone with write, changing a plain issue's
// title or body (captured 2026-12-03, issues-rest: charlie retitled its own
// issue and was refused another's; write's is believed, as a pull
// request's). Only set fields change.
type IssueEdited struct {
	Repo   string  `json:"repo"`
	Number int     `json:"number"`
	Title  *string `json:"title,omitempty"`
	Body   *string `json:"body,omitempty"`
}

// EventType implements eventlog.Payload.
func (IssueEdited) EventType() eventlog.Type { return TypeIssueEdited }

// ErrNoIssueTitle is an issue opened with no title, or edited to have none.
var ErrNoIssueTitle = fmt.Errorf("%w: an issue needs a title", eventlog.ErrInvalid)

// Valid is what is wrong with the edit itself.
func (p IssueEdited) Valid() error {
	if p.Title == nil && p.Body == nil {
		return errChangesNothing
	}
	if p.Title != nil && *p.Title == "" {
		return ErrNoIssueTitle
	}
	return nil
}

func (p IssueEdited) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	if p.Title != nil {
		is.title = *p.Title
	}
	if p.Body != nil {
		is.body = *p.Body
	}
}

// IssueClosed is the author, or someone with triage, closing an open plain
// issue, with a reason (completed when none is given, captured) and, for a
// duplicate, the issue it duplicates (another of the repository's numbers:
// believed). Changing the reason of a closed issue is issue_reason_changed
// (card 091).
type IssueClosed struct {
	Repo        string      `json:"repo"`
	Number      int         `json:"number"`
	Reason      StateReason `json:"reason,omitempty"`
	DuplicateOf int         `json:"duplicate_of,omitempty"`
}

// EventType implements eventlog.Payload.
func (IssueClosed) EventType() eventlog.Type { return TypeIssueClosed }

// ReasonOrDefault is the reason, completed if none is given.
func (p IssueClosed) ReasonOrDefault() StateReason {
	if p.Reason == "" {
		return Completed
	}
	return p.Reason
}

func (p IssueClosed) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	is.state, is.reason = Closed, p.ReasonOrDefault()
}

// IssueReopened is the author, or someone with triage, reopening a closed
// plain issue (captured 2026-12-03: charlie reopened its own); its
// state_reason becomes reopened.
type IssueReopened struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (IssueReopened) EventType() eventlog.Type { return TypeIssueReopened }

func (p IssueReopened) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	is.state, is.reason = Open, Reopened
}

// IssueLabeled is someone with triage adding a label to an issue or a pull
// request. The label must exist (label_created).
type IssueLabeled struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Label  string `json:"label"`
}

// EventType implements eventlog.Payload.
func (IssueLabeled) EventType() eventlog.Type { return TypeIssueLabeled }

func (p IssueLabeled) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].labels[fold(p.Label)] = true
}

// IssueUnlabeled is someone with triage taking a label off an issue or a
// pull request.
type IssueUnlabeled struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Label  string `json:"label"`
}

// EventType implements eventlog.Payload.
func (IssueUnlabeled) EventType() eventlog.Type { return TypeIssueUnlabeled }

func (p IssueUnlabeled) apply(d *Domain, _ eventlog.Event) {
	delete(d.state(p.Repo).issues[p.Number].labels, fold(p.Label))
}

// IssueMilestoned is someone with triage putting an issue or a pull request
// in a milestone (by its number), replacing any milestone it was in.
type IssueMilestoned struct {
	Repo      string `json:"repo"`
	Number    int    `json:"number"`
	Milestone int    `json:"milestone"`
}

// EventType implements eventlog.Payload.
func (IssueMilestoned) EventType() eventlog.Type { return TypeIssueMilestoned }

func (p IssueMilestoned) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].milestone = p.Milestone
}

// IssueDemilestoned is someone with triage taking an issue or a pull request
// out of its milestone.
type IssueDemilestoned struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (IssueDemilestoned) EventType() eventlog.Type { return TypeIssueDemilestoned }

func (p IssueDemilestoned) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].milestone = 0
}

// IssueAssigned is someone with triage assigning a user to an issue or a
// pull request.
type IssueAssigned struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	User   string `json:"user"`
}

// EventType implements eventlog.Payload.
func (IssueAssigned) EventType() eventlog.Type { return TypeIssueAssigned }

func (p IssueAssigned) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].assignees[fold(p.User)] = true
}

// IssueUnassigned is someone with triage removing an assignee.
type IssueUnassigned struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	User   string `json:"user"`
}

// EventType implements eventlog.Payload.
func (IssueUnassigned) EventType() eventlog.Type { return TypeIssueUnassigned }

func (p IssueUnassigned) apply(d *Domain, _ eventlog.Event) {
	delete(d.state(p.Repo).issues[p.Number].assignees, fold(p.User))
}

// IssueLocked is someone with write locking an issue's or a pull request's
// conversation: from then on only write can comment (captured 2026-12-03,
// issues-rest: charlie refused on a locked issue, bravo not).
type IssueLocked struct {
	Repo   string     `json:"repo"`
	Number int        `json:"number"`
	Reason LockReason `json:"reason,omitempty"`
}

// EventType implements eventlog.Payload.
func (IssueLocked) EventType() eventlog.Type { return TypeIssueLocked }

func (p IssueLocked) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].locked = true
}

// IssueUnlocked is someone with write unlocking an issue or a pull request.
type IssueUnlocked struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (IssueUnlocked) EventType() eventlog.Type { return TypeIssueUnlocked }

func (p IssueUnlocked) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].locked = false
}
