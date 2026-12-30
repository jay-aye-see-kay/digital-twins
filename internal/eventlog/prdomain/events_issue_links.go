package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What ties plain issues to each other and to their repository (card 097,
// docs/domain-issues.md#sub-issues-dependencies-and-pins): sub-issues under
// a parent, "blocked by" dependencies, and pinning to a repository.
const (
	TypeSubIssueAdded         eventlog.Type = "sub_issue_added"
	TypeSubIssueRemoved       eventlog.Type = "sub_issue_removed"
	TypeSubIssueReprioritized eventlog.Type = "sub_issue_reprioritized"
	TypeBlockedByAdded        eventlog.Type = "blocked_by_added"
	TypeBlockedByRemoved      eventlog.Type = "blocked_by_removed"
	TypeIssuePinned           eventlog.Type = "issue_pinned"
	TypeIssueUnpinned         eventlog.Type = "issue_unpinned"
)

func issueLinksPayloads() []eventlog.Payload {
	return []eventlog.Payload{SubIssueAdded{}, SubIssueRemoved{}, SubIssueReprioritized{}, BlockedByAdded{}, BlockedByRemoved{}, IssuePinned{}, IssueUnpinned{}}
}

// IssueKey names an issue by its repository ("owner/name") and number.
type IssueKey struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// SubIssueAdded is someone with triage on the parent's repository making an
// issue a sub-issue of it, last in the parent's priority order. Captured
// (issues-rest 222 to 225 and 558 to 561, issues-graphql 100 to 102): a
// closed one is counted completed, adding the same one again, or one that has
// another parent, is refused ("Issue may not contain duplicate sub-issues
// and Sub issue may only have one parent"), an issue can't be its own
// sub-issue, and charlie, who can't change the parent, was refused. With
// ReplaceParent a sub-issue that has another parent moves to this one. Not
// captured, believed from GitHub's docs: triage on the parent (the sub-issue
// only has to be readable), a sub-issue in another repository of the same
// owner, at most 100 sub-issues under a parent, at most 8 levels, no cycles,
// and neither side a pull request. The sub-issue's own repository isn't
// written to, and neither issue is bumped (captured).
type SubIssueAdded struct {
	Repo          string `json:"repo"`
	Number        int    `json:"number"`
	SubRepo       string `json:"sub_repo"`
	SubNumber     int    `json:"sub_number"`
	ReplaceParent bool   `json:"replace_parent,omitempty"`
}

// EventType implements eventlog.Payload.
func (SubIssueAdded) EventType() eventlog.Type { return TypeSubIssueAdded }

// Issue implements IssueEvent: the parent.
func (p SubIssueAdded) Issue() (string, int) { return p.Repo, p.Number }

// SubIssueRemoved is someone with triage on the parent's repository taking a
// sub-issue out of it (captured: issues-rest 234 to 236, issues-graphql 105
// and 106). It leaves no parent. Removing one that isn't a sub-issue of it is
// refused (ErrReference: GitHub's REST answer is 404, which the handler
// gives without appending this).
type SubIssueRemoved struct {
	Repo      string `json:"repo"`
	Number    int    `json:"number"`
	SubRepo   string `json:"sub_repo"`
	SubNumber int    `json:"sub_number"`
}

// EventType implements eventlog.Payload.
func (SubIssueRemoved) EventType() eventlog.Type { return TypeSubIssueRemoved }

// Issue implements IssueEvent: the parent.
func (p SubIssueRemoved) Issue() (string, int) { return p.Repo, p.Number }

// SubIssueReprioritized is someone with triage on the parent's repository
// moving one of its sub-issues to just before or just after another of them
// (captured: issues-rest 231 and 566 with before_id, and the REST list
// shows the result in the new order). Exactly one of Before and After is
// set, and each issue named is a sub-issue of the parent; a sub-issue can't
// be placed relative to itself.
type SubIssueReprioritized struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	SubRepo   string    `json:"sub_repo"`
	SubNumber int       `json:"sub_number"`
	Before    *IssueKey `json:"before,omitempty"`
	After     *IssueKey `json:"after,omitempty"`
}

// EventType implements eventlog.Payload.
func (SubIssueReprioritized) EventType() eventlog.Type { return TypeSubIssueReprioritized }

// Anchor is the sub-issue the move is relative to, and whether it goes
// before it.
func (p SubIssueReprioritized) Anchor() (key IssueKey, before bool, ok bool) {
	switch {
	case p.Before != nil && p.After == nil:
		return *p.Before, true, true
	case p.After != nil && p.Before == nil:
		return *p.After, false, true
	}
	return IssueKey{}, false, false
}

// Issue implements IssueEvent: the parent.
func (p SubIssueReprioritized) Issue() (string, int) { return p.Repo, p.Number }

// BlockedByAdded is someone with triage on an issue's repository recording
// that another issue blocks it (captured: issues-rest 237 and 572 and
// issues-graphql 107). The same one twice is refused ("Validation failed:
// Target issue has already been taken", 241 and 108), and charlie, who can't
// change the issue, was refused. Not captured, believed: triage on the
// blocked issue (the blocker only has to be readable), the two in
// repositories of one owner, neither a pull request, at most 50 blockers and
// 50 issues blocked, no issue blocking itself or, through others, closing a
// cycle. Nothing is bumped (captured).
type BlockedByAdded struct {
	Repo          string `json:"repo"`
	Number        int    `json:"number"`
	BlockerRepo   string `json:"blocker_repo"`
	BlockerNumber int    `json:"blocker_number"`
}

// EventType implements eventlog.Payload.
func (BlockedByAdded) EventType() eventlog.Type { return TypeBlockedByAdded }

// Issue implements IssueEvent: the blocked issue.
func (p BlockedByAdded) Issue() (string, int) { return p.Repo, p.Number }

// BlockedByRemoved is someone with triage taking a blocking issue off an
// issue (captured: issues-rest 243 and 577, issues-graphql 109). Taking off
// one that doesn't block it is refused (ErrReference): GitHub's REST answer
// is an unchanged 200 (244, 578), which the handler gives without appending
// this.
type BlockedByRemoved struct {
	Repo          string `json:"repo"`
	Number        int    `json:"number"`
	BlockerRepo   string `json:"blocker_repo"`
	BlockerNumber int    `json:"blocker_number"`
}

// EventType implements eventlog.Payload.
func (BlockedByRemoved) EventType() eventlog.Type { return TypeBlockedByRemoved }

// Issue implements IssueEvent: the blocked issue.
func (p BlockedByRemoved) Issue() (string, int) { return p.Repo, p.Number }

// IssuePinned is someone with write pinning a plain issue to its repository
// (captured: issues-graphql 110, and charlie was refused, 112), last among
// the pinned. Believed: write (GitHub's docs: "people with write access can
// pin issues"), at most 3 pinned issues, plain issues only. Pinning one
// that is pinned is refused (ErrExists).
type IssuePinned struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (IssuePinned) EventType() eventlog.Type { return TypeIssuePinned }

func (IssuePinned) apply(*Domain, eventlog.Event) {}

// Issue implements IssueEvent.
func (p IssuePinned) Issue() (string, int) { return p.Repo, p.Number }

// IssueUnpinned is someone with write unpinning a pinned issue (captured:
// issues-graphql 111). One that isn't pinned is refused (ErrInvalid).
type IssueUnpinned struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (IssueUnpinned) EventType() eventlog.Type { return TypeIssueUnpinned }

func (IssueUnpinned) apply(*Domain, eventlog.Event) {}

// Issue implements IssueEvent.
func (p IssueUnpinned) Issue() (string, int) { return p.Repo, p.Number }

var (
	_ IssueEvent = SubIssueAdded{}
	_ IssueEvent = SubIssueRemoved{}
	_ IssueEvent = SubIssueReprioritized{}
	_ IssueEvent = BlockedByAdded{}
	_ IssueEvent = BlockedByRemoved{}
	_ IssueEvent = IssuePinned{}
	_ IssueEvent = IssueUnpinned{}
)
