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

func (p IssueReasonChanged) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].reason = p.Reason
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

func (p IssueTypeChanged) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	is.typeID = 0
	if t, err := d.issueType(p.Repo, p.Type); err == nil {
		is.typeID = t.ID
	}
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

// Issue implements IssueEvent.
func (p IssueReasonChanged) Issue() (string, int) { return p.Repo, p.Number }

// Issue implements IssueEvent.
func (p IssueTypeChanged) Issue() (string, int) { return p.Repo, p.Number }

var (
	_ IssueEvent = IssueReasonChanged{}
	_ IssueEvent = IssueTypeChanged{}
)
