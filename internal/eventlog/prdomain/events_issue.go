package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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

func (r StateReason) closes() bool { return r == Completed || r == NotPlanned || r == Duplicate }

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

func (p IssueOpened) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := d.blockedFromOpening(a.info, ev.Actor); err != nil {
		return err
	}
	if p.Title == "" {
		return fmt.Errorf("%w: an issue needs a title", eventlog.ErrInvalid)
	}
	if (len(p.Labels) > 0 || len(p.Assignees) > 0 || p.Milestone != 0 || p.Type != "") && !a.perm.AtLeast(orgdomain.Triage) {
		return fmt.Errorf("%w: %q doesn't have triage, so can't set labels, assignees, a milestone or a type", eventlog.ErrNotAllowed, ev.Actor)
	}
	seen := map[string]bool{}
	for _, l := range p.Labels {
		if a.rs.labels[fold(l)] == nil {
			return fmt.Errorf("%w: label %q in %s", eventlog.ErrReference, l, p.Repo)
		}
		if seen[fold(l)] {
			return fmt.Errorf("%w: label %q twice", eventlog.ErrInvalid, l)
		}
		seen[fold(l)] = true
	}
	people := map[string]bool{}
	for _, u := range p.Assignees {
		if err := d.checkAssignable(u, p.Repo); err != nil {
			return err
		}
		if people[fold(u)] {
			return fmt.Errorf("%w: %q assigned twice", eventlog.ErrInvalid, u)
		}
		people[fold(u)] = true
	}
	if p.Milestone != 0 && a.rs.milestones[p.Milestone] == nil {
		return fmt.Errorf("%w: milestone %d in %s", eventlog.ErrReference, p.Milestone, p.Repo)
	}
	if p.Type != "" {
		if _, err := d.issueType(p.Repo, p.Type); err != nil {
			return err
		}
	}
	return nil
}

// blockedFromOpening is a block's rule for opening an issue (review fixes
// for 091; believed, from GitHub's docs on blocking a user from an
// organisation and from a personal account: "In repositories you own,
// blocked users also cannot: Open issues"): refused if the repository's
// owner, an organisation or a user, has blocked the actor. The docs list no
// other issue write a block prevents on the blocked user's own issue (an
// edit, a close, a reopen, a lock stay as they were: an edit of the
// blocker's issue already needs write, which the block took), so only the
// open is refused. GraphQL's viewerCanCreateIssues reads the same rule.
func (d *Domain) blockedFromOpening(info orgdomain.RepoInfo, actor string) error {
	owner, _, _ := orgdomain.SplitRepo(info.FullName)
	if d.org.Blocked(owner, actor) {
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, orgdomain.ErrBlocked, owner, actor)
	}
	return nil
}

func (p IssueOpened) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	is := newIssue(rs.nextNumber, ev.Actor, p.Title, p.Body)
	is.home = rs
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

func (p IssueEdited) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	is, err := a.rs.plainIssue(p.Number)
	if err != nil {
		return err
	}
	if err := a.authorOrWrite(is, ev, "edit it"); err != nil {
		return err
	}
	if p.Title == nil && p.Body == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.Title != nil && *p.Title == "" {
		return fmt.Errorf("%w: an issue needs a title", eventlog.ErrInvalid)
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

func (p IssueClosed) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	is, err := a.rs.plainIssue(p.Number)
	if err != nil {
		return err
	}
	if err := a.authorOrTriage(is, ev, "close it"); err != nil {
		return err
	}
	if is.state != Open {
		return fmt.Errorf("%w: #%d is already %s", eventlog.ErrInvalid, p.Number, is.state)
	}
	if !p.ReasonOrDefault().closes() {
		return fmt.Errorf("%w: close reason %q (want completed, not_planned or duplicate)", eventlog.ErrInvalid, p.Reason)
	}
	return checkDuplicate(a, p.Number, p.ReasonOrDefault(), p.DuplicateOf, p.Repo)
}

func (p IssueClosed) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	is.state, is.reason, is.duplicateOf = Closed, p.ReasonOrDefault(), p.DuplicateOf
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

func (p IssueReopened) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	is, err := a.rs.plainIssue(p.Number)
	if err != nil {
		return err
	}
	if err := a.authorOrTriage(is, ev, "reopen it"); err != nil {
		return err
	}
	if is.state != Closed {
		return fmt.Errorf("%w: #%d is already open", eventlog.ErrInvalid, p.Number)
	}
	return nil
}

func (p IssueReopened) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	is.state, is.reason, is.duplicateOf = Open, Reopened, 0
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

func (p IssueLabeled) check(d *Domain, ev eventlog.Event) error {
	a, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if a.rs.labels[fold(p.Label)] == nil {
		return fmt.Errorf("%w: label %q in %s", eventlog.ErrReference, p.Label, p.Repo)
	}
	if is.labels[fold(p.Label)] {
		return fmt.Errorf("%w: #%d already has label %q", eventlog.ErrExists, p.Number, p.Label)
	}
	return nil
}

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

func (p IssueUnlabeled) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if !is.labels[fold(p.Label)] {
		return fmt.Errorf("%w: #%d doesn't have label %q", eventlog.ErrReference, p.Number, p.Label)
	}
	return nil
}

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

func (p IssueMilestoned) check(d *Domain, ev eventlog.Event) error {
	a, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if a.rs.milestones[p.Milestone] == nil {
		return fmt.Errorf("%w: milestone %d in %s", eventlog.ErrReference, p.Milestone, p.Repo)
	}
	if is.milestone == p.Milestone {
		return fmt.Errorf("%w: #%d is already in milestone %d", eventlog.ErrExists, p.Number, p.Milestone)
	}
	return nil
}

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

func (p IssueDemilestoned) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if is.milestone == 0 {
		return fmt.Errorf("%w: #%d is in no milestone", eventlog.ErrInvalid, p.Number)
	}
	return nil
}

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

func (p IssueAssigned) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if err := d.checkAssignable(p.User, p.Repo); err != nil {
		return err
	}
	if is.assignees[fold(p.User)] {
		return fmt.Errorf("%w: %q is already assigned to #%d", eventlog.ErrExists, p.User, p.Number)
	}
	return nil
}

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

func (p IssueUnassigned) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if !is.assignees[fold(p.User)] {
		return fmt.Errorf("%w: %q is not assigned to #%d", eventlog.ErrReference, p.User, p.Number)
	}
	return nil
}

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

func (p IssueLocked) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if !p.Reason.valid() {
		return fmt.Errorf("%w: lock reason %q (want off-topic, too heated, resolved or spam)", eventlog.ErrInvalid, p.Reason)
	}
	if is.locked {
		return fmt.Errorf("%w: #%d is already locked", eventlog.ErrInvalid, p.Number)
	}
	return nil
}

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

func (p IssueUnlocked) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if !is.locked {
		return fmt.Errorf("%w: #%d is not locked", eventlog.ErrInvalid, p.Number)
	}
	return nil
}

func (p IssueUnlocked) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].locked = false
}
