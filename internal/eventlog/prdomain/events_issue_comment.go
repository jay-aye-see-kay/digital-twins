package prdomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// The causes card 094 adds to an issue comment (docs/domain-issues.md): a
// comment pinned to the top of its issue and unpinned, and a comment
// minimised (hidden, with a classifier) and shown again. REST's
// issues/pin-comment and issues/unpin-comment, and GraphQL's
// pinIssueComment, unpinIssueComment, minimizeComment and
// unminimizeComment, append them. None bumps the issue's or the comment's
// updated_at (captured for a pin, issues-rest 125 and 126; believed for a
// minimise).
const (
	TypeIssueCommentPinned   eventlog.Type = "issue_comment_pinned"
	TypeIssueCommentUnpinned eventlog.Type = "issue_comment_unpinned"
	TypeCommentMinimized     eventlog.Type = "comment_minimized"
	TypeCommentUnminimized   eventlog.Type = "comment_unminimized"
)

// MinimizeReason is the classifier a comment is minimised with, GraphQL's
// ReportedContentClassifiers as GitHub's input spells them.
type MinimizeReason string

// The classifiers (GitHub's schema, ReportedContentClassifiers).
const (
	MinimizeSpam       MinimizeReason = "SPAM"
	MinimizeAbuse      MinimizeReason = "ABUSE"
	MinimizeOffTopic   MinimizeReason = "OFF_TOPIC"
	MinimizeOutdated   MinimizeReason = "OUTDATED"
	MinimizeDuplicate  MinimizeReason = "DUPLICATE"
	MinimizeResolved   MinimizeReason = "RESOLVED"
	MinimizeLowQuality MinimizeReason = "LOW_QUALITY"
)

// MinimizedReasonOf is how GitHub's reads spell a classifier: in lower case
// with hyphens, "off-topic" for OFF_TOPIC (believed: GraphQL's
// minimizedReason, "One of abuse, off-topic, outdated, resolved, duplicate
// and spam", and REST's example "low-quality"; no capture minimised a
// comment).
func MinimizedReasonOf(r MinimizeReason) string {
	return strings.ReplaceAll(strings.ToLower(string(r)), "_", "-")
}

func (r MinimizeReason) valid() bool {
	switch r {
	case MinimizeSpam, MinimizeAbuse, MinimizeOffTopic, MinimizeOutdated, MinimizeDuplicate, MinimizeResolved, MinimizeLowQuality:
		return true
	}
	return false
}

// comment finds an issue comment for one of card 094's events.
func (d *Domain) comment(ev eventlog.Event, repo string, number int, id int64) (access, *issue, *issueComment, error) {
	a, is, err := d.issueAccess(ev, repo, number, orgdomain.Read)
	if err != nil {
		return access{}, nil, nil, err
	}
	c := is.issueCmts[id]
	if c == nil {
		return access{}, nil, nil, fmt.Errorf("%w: comment %d on #%d", eventlog.ErrReference, id, number)
	}
	return a, is, c, nil
}

// IssueCommentPinned is someone with write pinning a comment to the top of
// its issue or pull request (captured 2026-12-03: admin's pin answered 200,
// issues-rest 125 and issues-graphql 065; charlie, who can only read, got
// 403 "Must have admin rights to Repository.", 128, and FORBIDDEN, 067;
// write rather than admin or triage is believed, from GitHub's docs on
// pinning a comment). An issue has one pinned comment (GraphQL's
// Issue.pinnedIssueComment): pinning another while one is pinned, or the
// pinned one again, is refused as invalid (believed: what GitHub does
// wasn't recorded, so both APIs answer it not implemented).
type IssueCommentPinned struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (IssueCommentPinned) EventType() eventlog.Type { return TypeIssueCommentPinned }

// Issue implements IssueEvent.
func (p IssueCommentPinned) Issue() (string, int) { return p.Repo, p.Number }

func (p IssueCommentPinned) check(d *Domain, ev eventlog.Event) error {
	a, is, _, err := d.comment(ev, p.Repo, p.Number, p.Comment)
	if err != nil {
		return err
	}
	if !a.perm.AtLeast(orgdomain.Write) {
		return fmt.Errorf("%w: %q needs write to pin a comment on #%d", eventlog.ErrNotAllowed, ev.Actor, p.Number)
	}
	if is.pinned != 0 {
		return fmt.Errorf("%w: #%d already has comment %d pinned", eventlog.ErrInvalid, p.Number, is.pinned)
	}
	return nil
}

func (p IssueCommentPinned) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].pinned = p.Comment
}

// IssueCommentUnpinned is someone with write unpinning an issue's pinned
// comment (captured: admin's unpin answered 204, issues-rest 127, and
// unpinIssueComment, issues-graphql 066). A comment that isn't pinned is
// refused as invalid (believed, not recorded).
type IssueCommentUnpinned struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (IssueCommentUnpinned) EventType() eventlog.Type { return TypeIssueCommentUnpinned }

// Issue implements IssueEvent.
func (p IssueCommentUnpinned) Issue() (string, int) { return p.Repo, p.Number }

func (p IssueCommentUnpinned) check(d *Domain, ev eventlog.Event) error {
	a, is, _, err := d.comment(ev, p.Repo, p.Number, p.Comment)
	if err != nil {
		return err
	}
	if !a.perm.AtLeast(orgdomain.Write) {
		return fmt.Errorf("%w: %q needs write to unpin a comment on #%d", eventlog.ErrNotAllowed, ev.Actor, p.Number)
	}
	if is.pinned != p.Comment {
		return fmt.Errorf("%w: comment %d isn't pinned on #%d", eventlog.ErrInvalid, p.Comment, p.Number)
	}
	return nil
}

func (p IssueCommentUnpinned) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].pinned = 0
}

// CanMinimize is the rule for minimising a comment and showing it again:
// its author, or someone with write (believed, from GitHub's docs on
// managing disruptive comments, "Anyone with write access to a repository
// can hide ... comments"; captured: charlie, who can only read, was refused
// minimising bravo's comment, issues-graphql 064, and GitHub said charlie
// could minimise its own, viewerCanMinimize at 057). GraphQL's
// viewerCanMinimize and viewerCanUnminimize read it.
func CanMinimize(perm orgdomain.Permission, author, actor string) bool {
	return fold(author) == fold(actor) || perm.AtLeast(orgdomain.Write)
}

// CommentMinimized is a comment on an issue's conversation hidden with a
// classifier (GraphQL's minimizeComment; REST has no write for it). Only an
// issue comment: a review comment's is milestone 4's. A comment already
// minimised is refused as invalid (believed, not recorded).
type CommentMinimized struct {
	Repo    string         `json:"repo"`
	Number  int            `json:"number"`
	Comment int64          `json:"comment"`
	Reason  MinimizeReason `json:"reason"`
}

// EventType implements eventlog.Payload.
func (CommentMinimized) EventType() eventlog.Type { return TypeCommentMinimized }

// Issue implements IssueEvent.
func (p CommentMinimized) Issue() (string, int) { return p.Repo, p.Number }

func (p CommentMinimized) check(d *Domain, ev eventlog.Event) error {
	a, _, c, err := d.comment(ev, p.Repo, p.Number, p.Comment)
	if err != nil {
		return err
	}
	if !CanMinimize(a.perm, c.author, ev.Actor) {
		return fmt.Errorf("%w: %q didn't write comment %d and doesn't have write", eventlog.ErrNotAllowed, ev.Actor, p.Comment)
	}
	if !p.Reason.valid() {
		return fmt.Errorf("%w: minimize classifier %q", eventlog.ErrInvalid, p.Reason)
	}
	if c.minimized != "" {
		return fmt.Errorf("%w: comment %d is already minimized", eventlog.ErrInvalid, p.Comment)
	}
	return nil
}

func (p CommentMinimized) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].issueCmts[p.Comment].minimized = p.Reason
}

// CommentUnminimized is a minimised comment shown again, by its author or
// someone with write (as CanMinimize). One that isn't minimised is refused
// as invalid (believed).
type CommentUnminimized struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (CommentUnminimized) EventType() eventlog.Type { return TypeCommentUnminimized }

// Issue implements IssueEvent.
func (p CommentUnminimized) Issue() (string, int) { return p.Repo, p.Number }

func (p CommentUnminimized) check(d *Domain, ev eventlog.Event) error {
	a, _, c, err := d.comment(ev, p.Repo, p.Number, p.Comment)
	if err != nil {
		return err
	}
	if !CanMinimize(a.perm, c.author, ev.Actor) {
		return fmt.Errorf("%w: %q didn't write comment %d and doesn't have write", eventlog.ErrNotAllowed, ev.Actor, p.Comment)
	}
	if c.minimized == "" {
		return fmt.Errorf("%w: comment %d isn't minimized", eventlog.ErrInvalid, p.Comment)
	}
	return nil
}

func (p CommentUnminimized) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].issueCmts[p.Comment].minimized = ""
}

var (
	_ IssueEvent = IssueCommentPinned{}
	_ IssueEvent = IssueCommentUnpinned{}
	_ IssueEvent = CommentMinimized{}
	_ IssueEvent = CommentUnminimized{}
)
