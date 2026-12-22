package prdomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// What can be done to an issue comment beyond posting, editing and deleting
// it (card 094, docs/domain-issues.md#issue-comments): pinned to its issue
// or pull request, and minimized (hidden behind a reason).
const (
	TypeIssueCommentPinned   eventlog.Type = "issue_comment_pinned"
	TypeIssueCommentUnpinned eventlog.Type = "issue_comment_unpinned"
	TypeCommentMinimized     eventlog.Type = "comment_minimized"
	TypeCommentUnminimized   eventlog.Type = "comment_unminimized"
)

func issueCommentPayloads() []eventlog.Payload {
	return []eventlog.Payload{IssueCommentPinned{}, IssueCommentUnpinned{}, CommentMinimized{}, CommentUnminimized{}}
}

// Classifier is why a comment was minimized: GraphQL's
// ReportedContentClassifiers, in lower case with underscores.
type Classifier string

// The classifiers.
const (
	ClassifierSpam      Classifier = "spam"
	ClassifierAbuse     Classifier = "abuse"
	ClassifierOffTopic  Classifier = "off_topic"
	ClassifierOutdated  Classifier = "outdated"
	ClassifierDuplicate Classifier = "duplicate"
	ClassifierResolved  Classifier = "resolved"
	// ClassifierLowQuality is GraphQL's LOW_QUALITY, which the schema's
	// description of minimizedReason lists too.
	ClassifierLowQuality Classifier = "low_quality"
)

// Reason is the string GitHub shows for a minimized comment, in REST's
// minimized.reason and GraphQL's minimizedReason: the classifier with a
// hyphen for an underscore ("off-topic"). GraphQL's schema says so ("One of
// abuse, off-topic, outdated, resolved, duplicate, spam, and low-quality.
// Note that the case and formatting of these values differs from the inputs
// to the MinimizeComment mutation"); REST's shares it, believed. No capture
// minimized a comment a viewer could read.
func (c Classifier) Reason() string { return strings.ReplaceAll(string(c), "_", "-") }

// Classifiers are every classifier, in GraphQL's enum order.
func Classifiers() []Classifier {
	return []Classifier{ClassifierSpam, ClassifierAbuse, ClassifierOffTopic, ClassifierOutdated, ClassifierDuplicate, ClassifierResolved, ClassifierLowQuality}
}

// IssueCommentPinned is someone with write pinning a comment to its issue or
// pull request. Captured (issues-rest 125 and 128): admin pinned bravo's
// comment, and charlie, who can't write, was refused. An issue has one
// pinned comment (REST's pinned_comment and GraphQL's pinnedIssueComment
// are single), so pinning another while one is pinned is refused
// (ErrInvalid: GitHub's answer isn't known, and a handler says so). Write
// rather than admin is believed.
type IssueCommentPinned struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (IssueCommentPinned) EventType() eventlog.Type { return TypeIssueCommentPinned }

func (p IssueCommentPinned) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if is.issueCmts[p.Comment] == nil {
		return fmt.Errorf("%w: comment %d on #%d", eventlog.ErrReference, p.Comment, p.Number)
	}
	switch is.pinned {
	case p.Comment:
		return fmt.Errorf("%w: comment %d is already pinned", eventlog.ErrExists, p.Comment)
	case 0:
		return nil
	}
	return fmt.Errorf("%w: #%d already has comment %d pinned", eventlog.ErrInvalid, p.Number, is.pinned)
}

func (p IssueCommentPinned) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].pinned = p.Comment
}

// Issue implements IssueEvent.
func (p IssueCommentPinned) Issue() (string, int) { return p.Repo, p.Number }

// IssueCommentUnpinned is someone with write unpinning the comment pinned to
// an issue (captured: admin, issues-rest 127). Unpinning one that isn't
// pinned is refused (ErrInvalid).
type IssueCommentUnpinned struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (IssueCommentUnpinned) EventType() eventlog.Type { return TypeIssueCommentUnpinned }

func (p IssueCommentUnpinned) check(d *Domain, ev eventlog.Event) error {
	_, is, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if is.issueCmts[p.Comment] == nil {
		return fmt.Errorf("%w: comment %d on #%d", eventlog.ErrReference, p.Comment, p.Number)
	}
	if is.pinned != p.Comment {
		return fmt.Errorf("%w: comment %d isn't pinned", eventlog.ErrInvalid, p.Comment)
	}
	return nil
}

func (p IssueCommentUnpinned) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].pinned = 0
}

// Issue implements IssueEvent.
func (p IssueCommentUnpinned) Issue() (string, int) { return p.Repo, p.Number }

// CommentMinimized is a comment's author, or someone with write, hiding it
// behind a classifier. Captured (issues-graphql 56, 57, 64): the author's
// viewerCanMinimize is true for their own comment, and charlie was refused
// bravo's; write (and its being refused to a triager) is believed. An issue
// comment only: review comments are milestone 4's.
type CommentMinimized struct {
	Repo       string     `json:"repo"`
	Number     int        `json:"number"`
	Comment    int64      `json:"comment"`
	Classifier Classifier `json:"classifier"`
}

// EventType implements eventlog.Payload.
func (CommentMinimized) EventType() eventlog.Type { return TypeCommentMinimized }

func (p CommentMinimized) check(d *Domain, ev eventlog.Event) error {
	c, err := d.commentVisibilityAccess(ev, p.Repo, p.Number, p.Comment)
	if err != nil {
		return err
	}
	if !slices.Contains(Classifiers(), p.Classifier) {
		return fmt.Errorf("%w: classifier %q", eventlog.ErrInvalid, p.Classifier)
	}
	if c.minimized {
		return fmt.Errorf("%w: comment %d is already minimized", eventlog.ErrExists, p.Comment)
	}
	return nil
}

func (p CommentMinimized) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].issueCmts[p.Comment].minimized = true
}

// Issue implements IssueEvent.
func (p CommentMinimized) Issue() (string, int) { return p.Repo, p.Number }

// CommentUnminimized undoes CommentMinimized, for the same people. A comment
// that isn't minimized is refused (ErrInvalid).
type CommentUnminimized struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (CommentUnminimized) EventType() eventlog.Type { return TypeCommentUnminimized }

func (p CommentUnminimized) check(d *Domain, ev eventlog.Event) error {
	c, err := d.commentVisibilityAccess(ev, p.Repo, p.Number, p.Comment)
	if err != nil {
		return err
	}
	if !c.minimized {
		return fmt.Errorf("%w: comment %d isn't minimized", eventlog.ErrInvalid, p.Comment)
	}
	return nil
}

func (p CommentUnminimized) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).issues[p.Number].issueCmts[p.Comment].minimized = false
}

// Issue implements IssueEvent.
func (p CommentUnminimized) Issue() (string, int) { return p.Repo, p.Number }

// commentVisibilityAccess finds the comment a minimize or unminimize names,
// for its author or someone with write.
func (d *Domain) commentVisibilityAccess(ev eventlog.Event, repo string, number int, comment int64) (*issueComment, error) {
	a, is, err := d.issueAccess(ev, repo, number, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	c := is.issueCmts[comment]
	if c == nil {
		return nil, fmt.Errorf("%w: comment %d on #%d", eventlog.ErrReference, comment, number)
	}
	if fold(c.author) != fold(ev.Actor) && !a.perm.AtLeast(orgdomain.Write) {
		return nil, fmt.Errorf("%w: %q didn't write comment %d and doesn't have write", eventlog.ErrNotAllowed, ev.Actor, comment)
	}
	return c, nil
}
