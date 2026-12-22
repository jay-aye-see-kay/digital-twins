package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// The causes card 091 adds to a plain issue's life (docs/domain-issues.md):
// a closed issue's reason changed, and an issue type set or cleared. REST's
// issues/update and the GraphQL mutations (card 092) append them.
const (
	TypeIssueReasonChanged eventlog.Type = "issue_reason_changed"
	TypeIssueTypeChanged   eventlog.Type = "issue_type_changed"
)

func issueLifecyclePayloads() []eventlog.Payload {
	return []eventlog.Payload{IssueReasonChanged{}, IssueTypeChanged{}}
}

// IssueReasonChanged is the author, or someone with triage, changing why a
// closed plain issue is closed (captured 2026-12-03, issues-rest 063: a PATCH
// with state closed and another state_reason on a closed issue changes the
// reason and bumps updated_at, but leaves closed_at and closed_by). The
// reason is one a close takes, other than the one it has; duplicate_of as
// for IssueClosed.
type IssueReasonChanged struct {
	Repo        string      `json:"repo"`
	Number      int         `json:"number"`
	Reason      StateReason `json:"reason"`
	DuplicateOf int         `json:"duplicate_of,omitempty"`
}

// EventType implements eventlog.Payload.
func (IssueReasonChanged) EventType() eventlog.Type { return TypeIssueReasonChanged }

func (p IssueReasonChanged) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	is, err := a.rs.plainIssue(p.Number)
	if err != nil {
		return err
	}
	if err := a.authorOrTriage(is, ev, "change why it is closed"); err != nil {
		return err
	}
	if is.state != Closed {
		return fmt.Errorf("%w: #%d is open", eventlog.ErrInvalid, p.Number)
	}
	if !p.Reason.closes() {
		return fmt.Errorf("%w: close reason %q (want completed, not_planned or duplicate)", eventlog.ErrInvalid, p.Reason)
	}
	if p.Reason == is.reason && p.DuplicateOf == is.duplicateOf {
		return fmt.Errorf("%w: #%d is already closed as %s", eventlog.ErrInvalid, p.Number, p.Reason)
	}
	return checkDuplicate(a, p.Number, p.Reason, p.DuplicateOf, p.Repo)
}

func (p IssueReasonChanged) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	is.reason, is.duplicateOf = p.Reason, p.DuplicateOf
}

// checkDuplicate is the duplicate_of rule a close and a reason change share.
func checkDuplicate(a access, number int, reason StateReason, duplicateOf int, repo string) error {
	switch {
	case duplicateOf != 0 && reason != Duplicate:
		return fmt.Errorf("%w: duplicate_of is for a duplicate", eventlog.ErrInvalid)
	case duplicateOf == number:
		return fmt.Errorf("%w: #%d can't duplicate itself", eventlog.ErrInvalid, number)
	case duplicateOf != 0 && a.rs.issues[duplicateOf] == nil:
		return fmt.Errorf("%w: issue #%d in %s", eventlog.ErrReference, duplicateOf, repo)
	}
	return nil
}

// IssueTypeChanged is someone with triage giving a plain issue one of its
// repository owner's enabled issue types, by name, or clearing it with ""
// (captured 2026-12-03, issues-rest 259 and 263: admin set and cleared a
// type with PATCH, each bumping updated_at; triage is believed, as for the
// other facets, where GitHub's docs say push). A user's repository has no
// types, and neither has a pull request (believed).
type IssueTypeChanged struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Type   string `json:"type,omitempty"`
}

// EventType implements eventlog.Payload.
func (IssueTypeChanged) EventType() eventlog.Type { return TypeIssueTypeChanged }

func (p IssueTypeChanged) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	is, err := a.rs.plainIssue(p.Number)
	if err != nil {
		return err
	}
	if p.Type == "" {
		if d.typeOf(is) == 0 {
			return fmt.Errorf("%w: #%d has no type", eventlog.ErrInvalid, p.Number)
		}
		return nil
	}
	t, err := d.issueType(p.Repo, p.Type)
	if err != nil {
		return err
	}
	if t.ID == d.typeOf(is) {
		return fmt.Errorf("%w: #%d is already a %s", eventlog.ErrInvalid, p.Number, t.Name)
	}
	return nil
}

func (p IssueTypeChanged) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	is.typeID = 0
	if t, err := d.issueType(p.Repo, p.Type); err == nil {
		is.typeID = t.ID
	}
}

// typeOf is the issue's type's ID, 0 for none. A type the organisation has
// since deleted is none (review fixes for 091): the projection clears
// issues.type_id on issue_type_deleted, which this domain doesn't see, so
// it reads the type's existence from the organisation domain instead of
// keeping the deleted ID.
func (d *Domain) typeOf(is *issue) int64 {
	if is.typeID != 0 && !d.org.HasIssueType(is.typeID) {
		return 0
	}
	return is.typeID
}

// issueType is the repository owner's enabled issue type of that name: a
// name it doesn't have (a user has none) is ErrReference, a disabled type
// ErrInvalid (card 090's handover).
func (d *Domain) issueType(repo, name string) (orgdomain.IssueTypeInfo, error) {
	owner, _, err := orgdomain.SplitRepo(repo)
	if err != nil {
		return orgdomain.IssueTypeInfo{}, fmt.Errorf("repository: %w", err)
	}
	t, ok := d.org.IssueType(owner, name)
	if !ok {
		return orgdomain.IssueTypeInfo{}, fmt.Errorf("%w: issue type %q of %s", eventlog.ErrReference, name, owner)
	}
	if !t.Enabled {
		return orgdomain.IssueTypeInfo{}, fmt.Errorf("%w: issue type %q is disabled", eventlog.ErrInvalid, t.Name)
	}
	return t, nil
}

// checkAssignable requires login to be someone who can be assigned to the
// repository's issues: a user who can see it (checkPerson) and has
// orgdomain.AssignableAtLeast on it or is an active member of the
// organisation that owns it (orgdomain.CanBeAssigned, the one rule; captured
// 2026-12-03, issues-rest 015: charlie, a non-member with read on a public
// repository, "cannot be assigned"; the rest of the rule is believed, from
// GitHub's docs: collaborators with write, and organisation members).
func (d *Domain) checkAssignable(login, repo string) error {
	if err := d.checkPerson(login, repo); err != nil {
		return err
	}
	owner, _, _ := orgdomain.SplitRepo(repo)
	if p, _ := d.org.Permission(login, repo); orgdomain.CanBeAssigned(p, d.org.IsActiveMember(owner, login)) {
		return nil
	}
	return fmt.Errorf("%w: %q can't be assigned in %s", eventlog.ErrNotAllowed, login, repo)
}

// Issue implements IssueEvent.
func (p IssueReasonChanged) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueTypeChanged) Issue() (string, int) { return p.Repo, p.Number }

var (
	_ IssueEvent = IssueReasonChanged{}
	_ IssueEvent = IssueTypeChanged{}
)
