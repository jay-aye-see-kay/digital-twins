package prdomain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// State is a pull request's state.
type State string

// States. A merged pull request is closed on REST and MERGED on GraphQL; the
// model keeps the three apart.
const (
	Open   State = "open"
	Closed State = "closed"
	Merged State = "merged"
)

// ReviewState is the verdict a review is submitted with.
type ReviewState string

// Review states, the verdicts a review is submitted with. DISMISSED is not
// one a reviewer submits: a dismissal write makes it; nor is PENDING, which a
// review_started review is until review_submitted names it (card 034).
const (
	Approved         ReviewState = "approved"
	ChangesRequested ReviewState = "changes_requested"
	Commented        ReviewState = "commented"
)

func (s ReviewState) valid() bool {
	return s == Approved || s == ChangesRequested || s == Commented
}

// Side is the side of the diff a review comment is on: the old file (left) or
// the new one (right).
type Side string

// Sides, as REST's side.
const (
	Left  Side = "LEFT"
	Right Side = "RIGHT"
)

// CommentSubject is what a new thread's first comment is on: a line (or a
// range of lines) of the diff, or the whole file (REST's subject_type).
type CommentSubject string

// Comment subjects. A comment that names none is on a line.
const (
	OnLine CommentSubject = "line"
	OnFile CommentSubject = "file"
)

// Subject is what a reaction is on.
type Subject string

// Subjects. OnIssue is the issue or pull request itself (card 089: the
// facet both share). GitHub has no REST route to react to a review, but
// GraphQL does.
const (
	OnIssue         Subject = "issue"
	OnIssueComment  Subject = "issue_comment"
	OnReview        Subject = "review"
	OnReviewComment Subject = "review_comment"
)

// Valid says whether an issue or a pull request has things of the kind.
func (s Subject) Valid() bool {
	return s == OnIssue || s == OnIssueComment || s == OnReview || s == OnReviewComment
}

// Content is a reaction's emoji, spelled as REST's content.
type Content string

// Reaction contents.
const (
	ThumbsUp   Content = "+1"
	ThumbsDown Content = "-1"
	Laugh      Content = "laugh"
	Hooray     Content = "hooray"
	Confused   Content = "confused"
	Heart      Content = "heart"
	Rocket     Content = "rocket"
	Eyes       Content = "eyes"
)

// Valid says whether an issue, or anything on it, and a commit comment take the emoji.
func (c Content) Valid() bool {
	switch c {
	case ThumbsUp, ThumbsDown, Laugh, Hooray, Confused, Heart, Rocket, Eyes:
		return true
	}
	return false
}

// LockReason is why a conversation is locked, as GraphQL's LockReason in
// lower case; empty means no reason was given.
type LockReason string

// Valid says whether a conversation can be locked for it.
func (r LockReason) Valid() bool {
	switch r {
	case "", "off-topic", "too heated", "resolved", "spam":
		return true
	}
	return false
}

// MilestoneState is a milestone's state.
type MilestoneState string

// Milestone states.
const (
	MilestoneOpen   MilestoneState = "open"
	MilestoneClosed MilestoneState = "closed"
)

var (
	colorPattern  = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)
	branchPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// DefaultLabel is one of the labels GitHub gives every new repository.
type DefaultLabel struct {
	Name, Color, Description string
}

// DefaultLabels are the ten labels GitHub gives every new repository (not a
// fork), in the order it makes them, which is their names' order (captured
// 2026-12-02, new-repos: an empty and an auto_init repository, with these
// names, colours and descriptions, each default: true). An organisation can
// change its repositories' default labels; the twin doesn't model that.
func DefaultLabels() []DefaultLabel {
	return []DefaultLabel{
		{"accessibility", "f143ab", "Barrier affecting people with disabilities"},
		{"bug", "d73a4a", "Something isn't working"},
		{"documentation", "0075ca", "Improvements or additions to documentation"},
		{"duplicate", "cfd3d7", "This issue or pull request already exists"},
		{"enhancement", "a2eeef", "New feature or request"},
		{"good first issue", "7057ff", "Good for newcomers"},
		{"help wanted", "008672", "Extra attention is needed"},
		{"invalid", "e4e669", "This doesn't seem right"},
		{"question", "d876e3", "Further information is requested"},
		{"wontfix", "ffffff", "This will not be worked on"},
	}
}

// DefaultLabelColor is a new label's colour when none is given: GitHub's
// grey, "ededed" (believed: the colour its UI proposes).
const DefaultLabelColor = "ededed"

func fold(s string) string { return strings.ToLower(s) }

// ValidLabelColor says whether c is a label's colour: six hex digits, without
// the leading "#" (captured: a colour of "nothex" is a 422 on its field).
func ValidLabelColor(c string) bool { return colorPattern.MatchString(c) }

// MaxLabelDescription is GitHub's limit on a label's description, in
// characters (from its docs: "100 characters or fewer").
const MaxLabelDescription = 100

// ValidBase refuses a name that no pull request's base has.
func ValidBase(name string) error {
	return errors.Join(validBranch(name), QueueBranchRefused(name))
}

func validBranch(name string) error {
	if !branchPattern.MatchString(name) || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.Contains(name, "//") || strings.Contains(name, "..") || strings.HasSuffix(name, ".lock") {
		return fmt.Errorf("%w: %q is not a branch name", write.ErrInvalid, name)
	}
	return nil
}

func wholeSeconds(t time.Time, what string) error {
	if t.Nanosecond() != 0 {
		return fmt.Errorf("%w: %s %s must be whole seconds", write.ErrInvalid, what, t.Format(time.RFC3339Nano))
	}
	return nil
}

// ActorIdentity is the git identity of an account that pushes without naming
// an author: its login and its noreply address, which carries its database ID
// (docs/test-org.md "Actors"). The state uses it too, so both compute the
// same commit SHAs.
func ActorIdentity(login string, accountID int64) gitmodel.Identity {
	return gitmodel.Identity{Name: login, Email: gitmodel.NoReplyEmail(accountID, login)}
}

// requireWholeSecond checks a time given in a write.
func requireWholeSecond(t *time.Time, what string) error {
	if t == nil {
		return nil
	}
	return wholeSeconds(*t, what)
}
