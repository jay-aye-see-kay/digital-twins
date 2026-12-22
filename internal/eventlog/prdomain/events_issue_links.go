package prdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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

// GitHub's documented limits, believed until a capture hits one.
const (
	maxSubIssues           = 100
	maxSubIssueDepth       = 8
	maxDependenciesEachWay = 50
	maxPinnedIssues        = 3
)

// What a linked issue is, in a refusal.
const (
	linkWhatSubIssue  = "a sub-issue"
	linkWhatBlockedBy = "a blocking issue"
)

// IssueKey names an issue by its repository ("owner/name") and number.
type IssueKey struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// The limits are GitHub's documented ones (believed, until a capture hits
// them): a parent has at most 100 sub-issues and the tree is at most 8
// levels deep; an issue is blocked by, and blocks, at most 50 issues each;
// a repository pins at most 3 issues.

// linked is another plain issue an event's actor may read, in a repository
// of the same owner as the repository the event is on (believed: GitHub's
// docs say a sub-issue may be in any repository of the same owner, and
// dependencies work across an organisation's repositories the same way).
func (d *Domain) linked(ev eventlog.Event, repo string, key IssueKey, what string) (*issue, error) {
	a, err := d.repoAccess(ev, key.Repo, orgdomain.Read)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	owner, _, _ := orgdomain.SplitRepo(repo)
	other, _, _ := orgdomain.SplitRepo(key.Repo)
	if fold(owner) != fold(other) {
		return nil, fmt.Errorf("%w: %s and %s have different owners, so %s of one can't be %s of the other", eventlog.ErrInvalid, repo, key.Repo, what, what)
	}
	is, err := a.rs.plainIssue(key.Number)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	d.prune(is)
	return is, nil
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

func (p SubIssueAdded) check(d *Domain, ev eventlog.Event) error {
	_, parent, err := d.plainIssueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	sub, err := d.linked(ev, p.Repo, IssueKey{p.SubRepo, p.SubNumber}, linkWhatSubIssue)
	if err != nil {
		return err
	}
	switch {
	case sub == parent:
		return fmt.Errorf("%w: #%d can't be a sub-issue of itself", eventlog.ErrInvalid, p.Number)
	case sub.parent == parent:
		return fmt.Errorf("%w: #%d is already a sub-issue of #%d", eventlog.ErrExists, p.SubNumber, p.Number)
	case sub.parent != nil && !p.ReplaceParent:
		return fmt.Errorf("%w: #%d already has a parent", eventlog.ErrExists, p.SubNumber)
	case parent.isUnder(sub):
		return fmt.Errorf("%w: #%d is above #%d, so it can't go below it", eventlog.ErrInvalid, p.SubNumber, p.Number)
	case len(parent.subs) >= maxSubIssues:
		return fmt.Errorf("%w: #%d already has %d sub-issues", eventlog.ErrInvalid, p.Number, maxSubIssues)
	case parent.depth()+1+sub.height() > maxSubIssueDepth:
		return fmt.Errorf("%w: sub-issues go at most %d levels deep", eventlog.ErrInvalid, maxSubIssueDepth)
	}
	return nil
}

func (p SubIssueAdded) apply(d *Domain, _ eventlog.Event) {
	parent := d.state(p.Repo).issues[p.Number]
	sub := d.state(p.SubRepo).issues[p.SubNumber]
	sub.leaveParent()
	sub.parent = parent
	parent.subs = append(parent.subs, sub)
}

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

func (p SubIssueRemoved) check(d *Domain, ev eventlog.Event) error {
	_, parent, err := d.plainIssueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	sub, err := d.linked(ev, p.Repo, IssueKey{p.SubRepo, p.SubNumber}, linkWhatSubIssue)
	if err != nil {
		return err
	}
	if sub.parent != parent {
		return fmt.Errorf("%w: #%d isn't a sub-issue of #%d", eventlog.ErrReference, p.SubNumber, p.Number)
	}
	return nil
}

func (p SubIssueRemoved) apply(d *Domain, _ eventlog.Event) {
	d.state(p.SubRepo).issues[p.SubNumber].leaveParent()
}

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

func (p SubIssueReprioritized) check(d *Domain, ev eventlog.Event) error {
	_, parent, err := d.plainIssueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	sub, err := d.linked(ev, p.Repo, IssueKey{p.SubRepo, p.SubNumber}, linkWhatSubIssue)
	if err != nil {
		return err
	}
	key, _, ok := p.Anchor()
	if !ok {
		return fmt.Errorf("%w: name one sub-issue to go before or after", eventlog.ErrInvalid)
	}
	other, err := d.linked(ev, p.Repo, key, linkWhatSubIssue)
	if err != nil {
		return err
	}
	switch {
	case sub.parent != parent || other.parent != parent:
		return fmt.Errorf("%w: both issues must be sub-issues of #%d", eventlog.ErrReference, p.Number)
	case sub == other:
		return fmt.Errorf("%w: #%d can't go before or after itself", eventlog.ErrInvalid, p.SubNumber)
	}
	return nil
}

func (p SubIssueReprioritized) apply(d *Domain, _ eventlog.Event) {
	parent := d.state(p.Repo).issues[p.Number]
	sub := d.state(p.SubRepo).issues[p.SubNumber]
	key, before, _ := p.Anchor()
	other := d.state(key.Repo).issues[key.Number]
	parent.subs = slices.DeleteFunc(parent.subs, func(s *issue) bool { return s == sub })
	at := slices.Index(parent.subs, other)
	if !before {
		at++
	}
	parent.subs = slices.Insert(parent.subs, at, sub)
}

// Issue implements IssueEvent: the parent.
func (p SubIssueReprioritized) Issue() (string, int) { return p.Repo, p.Number }

// leaveParent takes the issue out of its parent's sub-issues.
func (is *issue) leaveParent() {
	if is.parent != nil {
		is.parent.subs = slices.DeleteFunc(is.parent.subs, func(s *issue) bool { return s == is })
		is.parent = nil
	}
}

// isUnder says whether other is the issue or one of its ancestors.
func (is *issue) isUnder(other *issue) bool {
	for a := is; a != nil; a = a.parent {
		if a == other {
			return true
		}
	}
	return false
}

// depth is how many levels the issue is below the top of its tree: 1 for one
// with no parent.
func (is *issue) depth() int {
	n := 1
	for a := is.parent; a != nil; a = a.parent {
		n++
	}
	return n
}

// height is how many levels the issue's own sub-issues add below it: 0 for
// one with none.
func (is *issue) height() int {
	h := 0
	for _, s := range is.subs {
		h = max(h, 1+s.height())
	}
	return h
}

// plainIssueAccess is issueAccess for a plain issue: a pull request is
// refused (ErrInvalid).
func (d *Domain) plainIssueAccess(ev eventlog.Event, repo string, number int, need orgdomain.Permission) (access, *issue, error) {
	a, err := d.repoAccess(ev, repo, need)
	if err != nil {
		return access{}, nil, err
	}
	is, err := a.rs.plainIssue(number)
	if err == nil {
		d.prune(is)
	}
	return a, is, err
}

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

func (p BlockedByAdded) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.plainIssueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	blocker, err := d.linked(ev, p.Repo, IssueKey{p.BlockerRepo, p.BlockerNumber}, linkWhatBlockedBy)
	if err != nil {
		return err
	}
	switch {
	case blocker == is:
		return fmt.Errorf("%w: #%d can't block itself", eventlog.ErrInvalid, p.Number)
	case slices.Contains(is.blockedBy, blocker):
		return fmt.Errorf("%w: #%d already blocks #%d", eventlog.ErrExists, p.BlockerNumber, p.Number)
	case blocker.isBlockedByAny(is):
		return fmt.Errorf("%w: #%d is blocked by #%d, so can't block it", eventlog.ErrInvalid, p.BlockerNumber, p.Number)
	case len(is.blockedBy) >= maxDependenciesEachWay || len(blocker.blocking) >= maxDependenciesEachWay:
		return fmt.Errorf("%w: at most %d issues block or are blocked by one", eventlog.ErrInvalid, maxDependenciesEachWay)
	}
	return nil
}

func (p BlockedByAdded) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	blocker := d.state(p.BlockerRepo).issues[p.BlockerNumber]
	is.blockedBy = append(is.blockedBy, blocker)
	blocker.blocking = append(blocker.blocking, is)
}

// Issue implements IssueEvent: the blocked issue.
func (p BlockedByAdded) Issue() (string, int) { return p.Repo, p.Number }

// isBlockedByAny says whether target blocks the issue, straight or through
// the issues that block it.
func (is *issue) isBlockedByAny(target *issue) bool {
	seen := map[*issue]bool{}
	var walk func(i *issue) bool
	walk = func(i *issue) bool {
		for _, b := range i.blockedBy {
			if b == target {
				return true
			}
			if !seen[b] {
				seen[b] = true
				if walk(b) {
					return true
				}
			}
		}
		return false
	}
	return walk(is)
}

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

func (p BlockedByRemoved) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.plainIssueAccess(ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	blocker, err := d.linked(ev, p.Repo, IssueKey{p.BlockerRepo, p.BlockerNumber}, linkWhatBlockedBy)
	if err != nil {
		return err
	}
	if !slices.Contains(is.blockedBy, blocker) {
		return fmt.Errorf("%w: #%d doesn't block #%d", eventlog.ErrReference, p.BlockerNumber, p.Number)
	}
	return nil
}

func (p BlockedByRemoved) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	blocker := d.state(p.BlockerRepo).issues[p.BlockerNumber]
	is.blockedBy = slices.DeleteFunc(is.blockedBy, func(b *issue) bool { return b == blocker })
	blocker.blocking = slices.DeleteFunc(blocker.blocking, func(b *issue) bool { return b == is })
}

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

func (p IssuePinned) check(d *Domain, ev eventlog.Event) error {
	a, is, err := d.plainIssueAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	switch {
	case slices.Contains(a.rs.pins, is):
		return fmt.Errorf("%w: #%d is already pinned", eventlog.ErrExists, p.Number)
	case len(a.rs.pins) >= maxPinnedIssues:
		return fmt.Errorf("%w: %s already has %d pinned issues", eventlog.ErrInvalid, p.Repo, maxPinnedIssues)
	}
	return nil
}

func (p IssuePinned) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	rs.pins = append(rs.pins, rs.issues[p.Number])
}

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

func (p IssueUnpinned) check(d *Domain, ev eventlog.Event) error {
	a, is, err := d.plainIssueAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if !slices.Contains(a.rs.pins, is) {
		return fmt.Errorf("%w: #%d isn't pinned", eventlog.ErrInvalid, p.Number)
	}
	return nil
}

func (p IssueUnpinned) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	is := rs.issues[p.Number]
	rs.pins = slices.DeleteFunc(rs.pins, func(i *issue) bool { return i == is })
}

// Issue implements IssueEvent.
func (p IssueUnpinned) Issue() (string, int) { return p.Repo, p.Number }

// unlink takes a plain issue out of every link and pin it has, as an issue
// that leaves its repository does (deleted, or transferred: believed for a
// transfer, as GitHub's docs don't say the links go with it).
func (d *Domain) unlink(rs *repoState, is *issue) {
	is.leaveParent()
	for _, s := range is.subs {
		s.parent = nil
	}
	is.subs = nil
	for _, b := range is.blockedBy {
		b.blocking = slices.DeleteFunc(b.blocking, func(i *issue) bool { return i == is })
	}
	for _, b := range is.blocking {
		b.blockedBy = slices.DeleteFunc(b.blockedBy, func(i *issue) bool { return i == is })
	}
	is.blockedBy, is.blocking = nil, nil
	rs.pins = slices.DeleteFunc(rs.pins, func(i *issue) bool { return i == is })
}

var (
	_ IssueEvent = SubIssueAdded{}
	_ IssueEvent = SubIssueRemoved{}
	_ IssueEvent = SubIssueReprioritized{}
	_ IssueEvent = BlockedByAdded{}
	_ IssueEvent = BlockedByRemoved{}
	_ IssueEvent = IssuePinned{}
	_ IssueEvent = IssueUnpinned{}
)

// alive says whether the issue's repository still exists as the index has it:
// a deleted repository takes its issues, and so the links to them, with it.
func (d *Domain) alive(is *issue) bool {
	return is.home != nil && d.current(is.home.fullName) == is.home
}

// prune drops the links to issues whose repository has been deleted. It
// changes nothing a rule can see, so a check may call it.
func (d *Domain) prune(is *issue) {
	keep := func(i *issue) bool { return d.alive(i) }
	if is.parent != nil && !d.alive(is.parent) {
		is.parent = nil
	}
	is.subs = slices.DeleteFunc(is.subs, func(i *issue) bool { return !keep(i) })
	is.blockedBy = slices.DeleteFunc(is.blockedBy, func(i *issue) bool { return !keep(i) })
	is.blocking = slices.DeleteFunc(is.blocking, func(i *issue) bool { return !keep(i) })
}
