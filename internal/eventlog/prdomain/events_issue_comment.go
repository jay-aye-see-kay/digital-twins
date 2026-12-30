package prdomain

import (
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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

// Valid says whether it is one of them.
func (c Classifier) Valid() bool { return slices.Contains(Classifiers(), c) }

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

// Issue implements IssueEvent.
func (p CommentUnminimized) Issue() (string, int) { return p.Repo, p.Number }
