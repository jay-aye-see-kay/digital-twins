package prdomain

import (
	"errors"
	"fmt"
	"maps"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Event types for the conversation on a pull request.
const (
	TypeIssueCommentPosted     eventlog.Type = "issue_comment_posted"
	TypeIssueCommentEdited     eventlog.Type = "issue_comment_edited"
	TypeIssueCommentDeleted    eventlog.Type = "issue_comment_deleted"
	TypeReviewSubmitted        eventlog.Type = "review_submitted"
	TypeReviewDismissed        eventlog.Type = "review_dismissed"
	TypeReviewEdited           eventlog.Type = "review_edited"
	TypeReviewThreadResolved   eventlog.Type = "review_thread_resolved"
	TypeReviewThreadUnresolved eventlog.Type = "review_thread_unresolved"
	TypeReviewCommentEdited    eventlog.Type = "review_comment_edited"
	TypeReviewCommentDeleted   eventlog.Type = "review_comment_deleted"
	TypeReactionAdded          eventlog.Type = "reaction_added"
	TypeReactionRemoved        eventlog.Type = "reaction_removed"
)

func commentPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		IssueCommentPosted{}, IssueCommentEdited{}, IssueCommentDeleted{}, ReviewSubmitted{}, ReviewDismissed{}, ReviewEdited{},
		ReviewThreadResolved{}, ReviewThreadUnresolved{}, ReviewCommentEdited{}, ReviewCommentDeleted{}, ReactionAdded{},
		ReactionRemoved{},
	}
}

// IssueCommentPosted is someone who can see the repository commenting on a
// pull request's conversation, even a closed or merged one (observed). On a
// locked pull request only write can. The comment's database ID is the
// event's sequence.
type IssueCommentPosted struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Body   string `json:"body"`
}

// EventType implements eventlog.Payload.
func (IssueCommentPosted) EventType() eventlog.Type { return TypeIssueCommentPosted }

func (p IssueCommentPosted) check(d *Domain, ev eventlog.Event) error {
	a, is, err := d.commentAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := a.canComment(is, ev); err != nil {
		return err
	}
	if p.Body == "" {
		return fmt.Errorf("%w: a comment with no body", eventlog.ErrInvalid)
	}
	return nil
}

func (p IssueCommentPosted) apply(d *Domain, ev eventlog.Event) {
	d.state(p.Repo).issues[p.Number].issueCmts[ev.Seq] = &issueComment{author: ev.Actor}
}

// IssueCommentEdited is the comment's author, or an admin, changing its body.
type IssueCommentEdited struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
	Body    string `json:"body"`
}

// EventType implements eventlog.Payload.
func (IssueCommentEdited) EventType() eventlog.Type { return TypeIssueCommentEdited }

func (p IssueCommentEdited) check(d *Domain, ev eventlog.Event) error {
	a, is, err := d.commentAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	c := is.issueCmts[p.Comment]
	if c == nil {
		return fmt.Errorf("%w: comment %d on #%d", eventlog.ErrReference, p.Comment, p.Number)
	}
	if fold(c.author) != fold(ev.Actor) && !a.perm.AtLeast(orgdomain.Admin) {
		return fmt.Errorf("%w: %q didn't write comment %d and isn't an admin", eventlog.ErrNotAllowed, ev.Actor, p.Comment)
	}
	if p.Body == "" {
		return fmt.Errorf("%w: a comment with no body", eventlog.ErrInvalid)
	}
	return nil
}

func (IssueCommentEdited) apply(*Domain, eventlog.Event) {}

// IssueCommentDeleted is the comment's author, or someone with write,
// removing a comment.
type IssueCommentDeleted struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (IssueCommentDeleted) EventType() eventlog.Type { return TypeIssueCommentDeleted }

func (p IssueCommentDeleted) check(d *Domain, ev eventlog.Event) error {
	a, is, err := d.commentAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	c := is.issueCmts[p.Comment]
	if c == nil {
		return fmt.Errorf("%w: comment %d on #%d", eventlog.ErrReference, p.Comment, p.Number)
	}
	if fold(c.author) != fold(ev.Actor) && !a.perm.AtLeast(orgdomain.Write) {
		return fmt.Errorf("%w: %q didn't write comment %d and doesn't have write", eventlog.ErrNotAllowed, ev.Actor, p.Comment)
	}
	return nil
}

func (p IssueCommentDeleted) apply(d *Domain, _ eventlog.Event) {
	is := d.state(p.Repo).issues[p.Number]
	delete(is.issueCmts, p.Comment)
	if is.pinned == p.Comment {
		is.pinned = 0
	}
	for k := range is.reactions { // a comment's reactions go with it
		if k.subject == OnIssueComment && k.id == p.Comment {
			delete(is.reactions, k)
		}
	}
}

// ErrOwnPull is the refusal of a verdict on the reviewer's own pull request
// (an approval or a request for changes by its author), wrapped beside
// eventlog.ErrNotAllowed so an API can answer it apart from other refusals.
var ErrOwnPull = errors.New("a verdict on one's own pull request")

// InlineComment is one comment of a review: a new thread at a place in the
// diff, or a reply in an existing thread.
//
// A new thread names a Path and a Line (the last line of the range, on Side:
// RIGHT, the new file, unless it says LEFT), and optionally a StartLine for a
// range, on StartSide (Side's unless it says otherwise). A range on one side
// starts on an earlier line; one across the sides (a removed line to an
// added one, say) starts at an earlier position of the file's diff (card
// 134, believed: the description of pulls/create-review-comment's
// start_side, "the starting side of the diff that the comment applies to").
// The place must be in the pull request's diff, as GitHub requires ("Line
// could not be resolved"; believed). A file-level comment names
// SubjectType file and a Path in the diff, and no line or side (captured
// 2026-12-02, review-extras). A reply names ReplyTo, the ID of a published
// comment in the thread, and nothing about the place, which it inherits.
type InlineComment struct {
	Path        string         `json:"path,omitempty"`
	Line        int            `json:"line,omitempty"`
	StartLine   int            `json:"start_line,omitempty"`
	Side        Side           `json:"side,omitempty"`
	StartSide   Side           `json:"start_side,omitempty"`
	SubjectType CommentSubject `json:"subject_type,omitempty"`
	Body        string         `json:"body"`
	ReplyTo     int64          `json:"reply_to,omitempty"`
}

// SubjectOrDefault is what the comment's thread is on: a line unless it says
// otherwise.
func (c InlineComment) SubjectOrDefault() CommentSubject {
	if c.SubjectType == "" {
		return OnLine
	}
	return c.SubjectType
}

// SideOrDefault is the comment's side: RIGHT unless it says otherwise.
func (c InlineComment) SideOrDefault() Side {
	if c.Side == "" {
		return Right
	}
	return c.Side
}

// StartSideOrDefault is the side a range starts on: its side unless it says
// otherwise.
func (c InlineComment) StartSideOrDefault() Side {
	if c.StartSide == "" {
		return c.SideOrDefault()
	}
	return c.StartSide
}

// ReviewSubmitted is someone who can see the repository submitting a review:
// a verdict, an optional body and the inline comments that go with it. It is
// also how a reply in a thread is made: GitHub makes it a one-comment
// COMMENTED review (observed). The review's database ID is the event's
// sequence, and its comments' are ids.Child(sequence, 1), (sequence, 2), ...;
// a new thread's ID is its first comment's.
//
// With Review it submits that pending review (review_started) instead, as
// REST's POST .../reviews/{id}/events does: only its author, with no comments
// of its own (they were given when it was started), and a Body, if any,
// replaces the pending one (captured 2026-12-02, review-extras). The review
// and its comments keep their IDs and their creation times.
//
// Without Review, a reviewer with a pending review is refused, a reply in a
// thread too (believed: GitHub's 422 "User can only have one pending review
// per pull request", which REST's review and review comment creation and
// GraphQL's addPullRequestReview answer). So a reviewer's reviews are
// submitted in the order they were made, and ranking them by ID (a pending
// review's is its start's sequence) ranks them by submission, as
// reviewDecision and latestReviews need.
//
// The pull request's author can't approve or request changes on it
// (ErrOwnPull; captured for an approval, pr-bumps 319's 422, believed for a
// request for changes). Submitting ends the reviewer's own review request,
// not a team's (believed, from REST's description). A review on a closed or merged pull request
// is allowed (believed: no source forbids it). A review that says nothing (no
// body, no comments) is only valid as an approval.
//
// Commit is the commit a new review is of (its commit_id) and its new
// threads are placed on (card 134b): one of the pull request's commits,
// checked as Commit's doc says; empty for the head. A submission of a
// pending review names none (its commit was given when it was started).
type ReviewSubmitted struct {
	Repo     string          `json:"repo"`
	Number   int             `json:"number"`
	Review   int64           `json:"review,omitempty"`
	State    ReviewState     `json:"state"`
	Body     string          `json:"body,omitempty"`
	Commit   string          `json:"commit,omitempty"`
	Comments []InlineComment `json:"comments,omitempty"`
}

// EventType implements eventlog.Payload.
func (ReviewSubmitted) EventType() eventlog.Type { return TypeReviewSubmitted }

// Fits refuses a comment that isn't one, or whose place isn't in the diff of the pull request,
// files, up to the commit it is on. published says that the comment it answers is there and is one
// of a submitted review.
func (c InlineComment) Fits(number int, files []gitmodel.FileDiff, published bool) error {
	if c.Body == "" {
		return fmt.Errorf("%w: a comment with no body", eventlog.ErrInvalid)
	}
	if c.ReplyTo != 0 {
		if !published {
			return fmt.Errorf("%w: reply to comment %d, which is not a published review comment on #%d", eventlog.ErrReference, c.ReplyTo, number)
		}
		if c.Path != "" || c.Line != 0 || c.StartLine != 0 || c.Side != "" || c.StartSide != "" || c.SubjectType != "" {
			return fmt.Errorf("%w: a reply takes its place from the thread, so names no path, line, side or subject", eventlog.ErrInvalid)
		}
		return nil
	}
	switch c.SubjectOrDefault() {
	case OnFile:
		return c.checkFile(number, files)
	case OnLine:
	default:
		return fmt.Errorf("%w: subject type %q (want line or file)", eventlog.ErrInvalid, c.SubjectType)
	}
	for _, s := range []Side{c.Side, c.StartSide} {
		if s != "" && s != Left && s != Right {
			return fmt.Errorf("%w: side %q (want LEFT or RIGHT)", eventlog.ErrInvalid, s)
		}
	}
	if c.Path == "" || c.Line < 1 {
		return fmt.Errorf("%w: a comment needs a path and a line from 1, or reply_to", eventlog.ErrInvalid)
	}
	across := c.StartSideOrDefault() != c.SideOrDefault()
	switch {
	case c.StartSide != "" && c.StartLine == 0:
		return fmt.Errorf("%w: a start side with no start line", eventlog.ErrInvalid)
	case c.StartLine != 0 && c.StartLine < 1, c.StartLine != 0 && !across && c.StartLine >= c.Line:
		return fmt.Errorf("%w: start line %d must be above 0 and before line %d", eventlog.ErrInvalid, c.StartLine, c.Line)
	}
	return c.checkPlace(number, files, across)
}

// checkPlace checks a line comment's place is in its file's diff: its line
// on its side, and a range's start on its own, before the end when the
// range is across the sides.
func (c InlineComment) checkPlace(number int, files []gitmodel.FileDiff, across bool) error {
	var f *gitmodel.FileDiff
	for i := range files {
		if files[i].Path == c.Path {
			f = &files[i]
		}
	}
	if f == nil {
		return fmt.Errorf("%w: %s is not in the diff of #%d", eventlog.ErrInvalid, c.Path, number)
	}
	end, ok := f.PlaceOf(c.Line, c.SideOrDefault() == Right)
	if !ok {
		return fmt.Errorf("%w: line %d of %s (%s) is not part of the diff of #%d", eventlog.ErrInvalid, c.Line, c.Path, c.SideOrDefault(), number)
	}
	if c.StartLine == 0 {
		return nil
	}
	start, ok := f.PlaceOf(c.StartLine, c.StartSideOrDefault() == Right)
	switch {
	case !ok:
		return fmt.Errorf("%w: line %d of %s (%s) is not part of the diff of #%d", eventlog.ErrInvalid, c.StartLine, c.Path, c.StartSideOrDefault(), number)
	case across && start.Position >= end.Position:
		return fmt.Errorf("%w: a range across the sides must start at an earlier position of the diff (line %d %s is at %d, line %d %s at %d)",
			eventlog.ErrInvalid, c.StartLine, c.StartSideOrDefault(), start.Position, c.Line, c.SideOrDefault(), end.Position)
	}
	return nil
}

// checkFile checks a file-level comment: a file in the diff, and no place in
// it (believed: GitHub's REST takes a line with subject_type file and ignores
// it; the event says only what is meant).
func (c InlineComment) checkFile(number int, files []gitmodel.FileDiff) error {
	if c.Line != 0 || c.StartLine != 0 || c.Side != "" || c.StartSide != "" {
		return fmt.Errorf("%w: a file-level comment names a path and no line or side", eventlog.ErrInvalid)
	}
	for _, f := range files {
		if f.Path == c.Path {
			return nil
		}
	}
	return fmt.Errorf("%w: %q is not in the diff of #%d", eventlog.ErrInvalid, c.Path, number)
}

// Reply reports whether this is a reply in a thread published on its own.
// Whether one ends the request of a team its author is in isn't known (P24,
// docs/domain-pull-requests.md#a-teams-request), so it ends none.
func (p ReviewSubmitted) Reply() bool {
	return p.Review == 0 && p.State == Commented && p.Body == "" && len(p.Comments) == 1 && p.Comments[0].ReplyTo != 0
}

// Verdict refuses a state that no review is submitted with, and a verdict of the pull request's
// own author.
func (p ReviewSubmitted) Verdict(actor string, own bool) error {
	if !p.State.valid() {
		return fmt.Errorf("%w: review state %q (want approved, changes_requested or commented)", eventlog.ErrInvalid, p.State)
	}
	if p.State != Commented && own {
		return fmt.Errorf("%w: %w: %q wrote #%d, so can't %s it", eventlog.ErrNotAllowed, ErrOwnPull, actor, p.Number, map[ReviewState]string{Approved: "approve", ChangesRequested: "request changes on"}[p.State])
	}
	return nil
}

func (p ReviewSubmitted) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	// A requested reviewer who submits a review is no longer requested (the
	// description of GET .../requested_reviewers: "Once a requested reviewer
	// submits a review, they are no longer considered a requested
	// reviewer"; believed, not captured). So is a team they are in.
	delete(pr.requested, fold(ev.Actor))
	if !p.Reply() && !pr.isAuthor(ev.Actor) {
		maps.DeleteFunc(pr.requestedTeams, func(team int64, _ bool) bool { return d.org.ReviewsFor(team, ev.Actor) })
	}
	if p.Review != 0 {
		r := pr.reviews[p.Review]
		r.pending, r.state, r.submitted = false, p.State, ev.Seq
		if p.Body != "" {
			r.body = p.Body
		}
		return
	}
	pr.reviews[ev.Seq] = &review{author: ev.Actor, state: p.State, body: p.Body, submitted: ev.Seq, commit: d.reviewCommit(rs, pr, p.Commit)}
	pr.addComments(ev, ev.Seq, p.Comments)
}

// reviewCommit is the commit a review is of: the one it names, else the head.
func (d *Domain) reviewCommit(rs *repoState, pr *pull, named string) string {
	if named != "" {
		return named
	}
	head, _, _ := d.span(rs, pr)
	return head
}

// addComments makes the event's comments in review: each starts a thread or
// joins the thread of the comment it answers.
func (pr *pull) addComments(ev eventlog.Event, review int64, comments []InlineComment) {
	for i, c := range comments {
		id := ids.Child(ev.Seq, i+1)
		threadID := id
		if c.ReplyTo != 0 {
			threadID = pr.reviewCmts[c.ReplyTo].thread
		} else {
			pr.threads[id] = &thread{path: c.Path}
		}
		pr.reviewCmts[id] = &reviewComment{author: ev.Actor, thread: threadID, review: review}
		pr.threads[threadID].comments = append(pr.threads[threadID].comments, id)
	}
}

// ReviewDismissed is someone with write dismissing an approval or a request
// for changes, with a message, if the base branch's rule lets them
// (MayDismiss). A comment-only review can't be dismissed (as on GitHub).
// Approvals made stale by a push are dismissed without an event, when the
// review rule says so (CommitsPushed.apply marks them here, and the
// projection's reviews system there), so dismissing one again is refused.
type ReviewDismissed struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Review  int64  `json:"review"`
	Message string `json:"message"`
}

// EventType implements eventlog.Payload.
func (ReviewDismissed) EventType() eventlog.Type { return TypeReviewDismissed }

func (p ReviewDismissed) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).prs[p.Number].reviews[p.Review].dismissed = true
}

// ReviewEdited is a review's author changing its body (card 027), as REST's
// PUT /pulls/{n}/reviews/{id} does (captured 2026-11-29: the review's
// updatedAt and lastEditedAt become the edit's time, and the pull request's
// updatedAt moves late, as for a review). believed: a dismissed review can be
// edited too, and the body can't be emptied (the operation requires one).
type ReviewEdited struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Review int64  `json:"review"`
	Body   string `json:"body"`
}

// EventType implements eventlog.Payload.
func (ReviewEdited) EventType() eventlog.Type { return TypeReviewEdited }

func (p ReviewEdited) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).prs[p.Number].reviews[p.Review].body = p.Body
}

// ReviewThreadResolved is the pull request's author, or someone with write
// (believed), resolving a thread. The thread's ID is its first comment's.
type ReviewThreadResolved struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Thread int64  `json:"thread"`
}

// EventType implements eventlog.Payload.
func (ReviewThreadResolved) EventType() eventlog.Type { return TypeReviewThreadResolved }

func (p ReviewThreadResolved) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).prs[p.Number].threads[p.Thread].resolved = true
}

// ReviewThreadUnresolved reopens a resolved thread, by the same people.
type ReviewThreadUnresolved struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Thread int64  `json:"thread"`
}

// EventType implements eventlog.Payload.
func (ReviewThreadUnresolved) EventType() eventlog.Type { return TypeReviewThreadUnresolved }

func (p ReviewThreadUnresolved) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).prs[p.Number].threads[p.Thread].resolved = false
}

// ReviewCommentEdited is a review comment's author changing its body.
type ReviewCommentEdited struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
	Body    string `json:"body"`
}

// EventType implements eventlog.Payload.
func (ReviewCommentEdited) EventType() eventlog.Type { return TypeReviewCommentEdited }

func (ReviewCommentEdited) apply(*Domain, eventlog.Event) {}

// ReviewCommentDeleted is a review comment's author, or someone with write,
// removing it. A thread that loses its last comment goes. believed: the
// first comment of a thread that still has replies can't be deleted, because
// what GitHub does with the replies isn't documented.
type ReviewCommentDeleted struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Comment int64  `json:"comment"`
}

// ErrThreadReplied is deleting the first comment of a thread that has
// replies, another actor's pending one included, which the actor can't see:
// the twin's own limit, not a permission the actor lacks. It wraps
// eventlog.ErrNotAllowed.
var ErrThreadReplied = fmt.Errorf("%w: the comment starts a thread that has replies", eventlog.ErrNotAllowed)

// EventType implements eventlog.Payload.
func (ReviewCommentDeleted) EventType() eventlog.Type { return TypeReviewCommentDeleted }

func (p ReviewCommentDeleted) apply(d *Domain, _ eventlog.Event) {
	pr := d.state(p.Repo).prs[p.Number]
	c := pr.reviewCmts[p.Comment]
	t := pr.threads[c.thread]
	t.comments = removeID(t.comments, p.Comment)
	if len(t.comments) == 0 {
		delete(pr.threads, c.thread)
	}
	delete(pr.reviewCmts, p.Comment)
	for k := range pr.reactions {
		if k.subject == OnReviewComment && k.id == p.Comment {
			delete(pr.reactions, k)
		}
	}
	if r := pr.reviews[c.review]; r != nil && emptied(pr, c.review, r) {
		delete(pr.reviews, c.review)
		for k := range pr.reactions {
			if k.subject == OnReview && k.id == c.review {
				delete(pr.reactions, k)
			}
		}
	}
}

// emptied says whether a review has nothing left: a comment-only review with
// no body whose last comment is gone. GitHub deletes it with that comment
// (observed 2026-11-29: deleting a reply removes the reply's review from
// both APIs), and so does the projection.
func emptied(pr *pull, id int64, r *review) bool {
	if r.state != Commented || r.body != "" {
		return false
	}
	for _, c := range pr.reviewCmts {
		if c.review == id {
			return false
		}
	}
	return true
}

func removeID(ids []int64, id int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// ReactionAdded is someone who can see the repository adding an emoji to an
// issue or a pull request (subject issue), an issue comment, or a pull
// request's review or review comment. One reaction per actor, subject and
// content: adding it again is refused here (a REST write would answer 200 and
// change nothing). For the issue itself, ID is unused. The reaction's database ID is the event's sequence.
type ReactionAdded struct {
	Repo    string  `json:"repo"`
	Number  int     `json:"number"`
	Subject Subject `json:"subject"`
	ID      int64   `json:"id,omitempty"`
	Content Content `json:"content"`
}

// EventType implements eventlog.Payload.
func (ReactionAdded) EventType() eventlog.Type { return TypeReactionAdded }

// hasSubject says whether the issue has the thing a reaction is on: itself,
// one of its comments, or, on a pull request, a review or review comment.
func (is *issue) hasSubject(s Subject, id int64) bool {
	pr := is.pull
	switch s {
	case OnIssue:
		return id == 0
	case OnIssueComment:
		return is.issueCmts[id] != nil
	case OnReview: // believed: nothing pending can be reacted to, not even by its author
		return pr != nil && pr.reviews[id] != nil && !pr.reviews[id].pending
	case OnReviewComment:
		return pr != nil && pr.reviewCmts[id] != nil && !pr.pendingComment(id)
	case OnCommitComment, OnRelease: // on no issue: their reactions are events of their own
	}
	return false
}

// pendingComment says whether a review comment belongs to a pending review.
func (pr *pull) pendingComment(id int64) bool {
	c := pr.reviewCmts[id]
	return c != nil && pr.reviews[c.review] != nil && pr.reviews[c.review].pending
}

func checkReaction(pr *issue, s Subject, id int64, content Content) error {
	if !s.valid() {
		return fmt.Errorf("%w: reaction subject %q", eventlog.ErrInvalid, s)
	}
	if !content.Valid() {
		return fmt.Errorf("%w: reaction %q (want +1, -1, laugh, hooray, confused, heart, rocket or eyes)", eventlog.ErrInvalid, content)
	}
	if !pr.hasSubject(s, id) {
		return fmt.Errorf("%w: %s %d on #%d", eventlog.ErrReference, s, id, pr.number)
	}
	return nil
}

func (p ReactionAdded) check(d *Domain, ev eventlog.Event) error {
	pr, err := d.reactionAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := checkReaction(pr, p.Subject, p.ID, p.Content); err != nil {
		return err
	}
	if pr.reactions[reactionKey{fold(ev.Actor), p.Subject, p.ID, p.Content}] {
		return fmt.Errorf("%w: %q already reacted %s", eventlog.ErrExists, ev.Actor, p.Content)
	}
	return nil
}

func (p ReactionAdded) apply(d *Domain, ev eventlog.Event) {
	d.state(p.Repo).issues[p.Number].reactions[reactionKey{fold(ev.Actor), p.Subject, p.ID, p.Content}] = true
}

// ReactionRemoved is an actor taking back their own reaction.
type ReactionRemoved struct {
	Repo    string  `json:"repo"`
	Number  int     `json:"number"`
	Subject Subject `json:"subject"`
	ID      int64   `json:"id,omitempty"`
	Content Content `json:"content"`
}

// EventType implements eventlog.Payload.
func (ReactionRemoved) EventType() eventlog.Type { return TypeReactionRemoved }

func (p ReactionRemoved) check(d *Domain, ev eventlog.Event) error {
	pr, err := d.reactionAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := checkReaction(pr, p.Subject, p.ID, p.Content); err != nil {
		return err
	}
	if !pr.reactions[reactionKey{fold(ev.Actor), p.Subject, p.ID, p.Content}] {
		return fmt.Errorf("%w: %q has no %s reaction there", eventlog.ErrReference, ev.Actor, p.Content)
	}
	return nil
}

func (p ReactionRemoved) apply(d *Domain, ev eventlog.Event) {
	delete(d.state(p.Repo).issues[p.Number].reactions, reactionKey{fold(ev.Actor), p.Subject, p.ID, p.Content})
}
