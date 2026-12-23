package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Event types for pending reviews (card 034).
const (
	TypeReviewStarted eventlog.Type = "review_started"
	TypeReviewDeleted eventlog.Type = "review_deleted"
	// TypeReviewCommentDrafted is card 122b's.
	TypeReviewCommentDrafted eventlog.Type = "review_comment_drafted"
)

func pendingPayloads() []eventlog.Payload {
	return []eventlog.Payload{ReviewStarted{}, ReviewDeleted{}, ReviewCommentDrafted{}}
}

// ReviewStarted is someone who can see the repository starting a review
// without submitting it, as REST's POST .../reviews with no event does: a
// PENDING review with an optional body and its inline comments, which only its
// author can see until review_submitted names it (captured 2026-12-02,
// review-extras: alpha got 404 for it and saw neither it nor its comment).
// IDs are as for a submitted review: the review's is the event's sequence,
// its comments' ids.Child of it.
//
// One pending review per reviewer per pull request (believed: GitHub's 422
// "User can only have one pending review per pull request"). believed: an
// empty pending review (no body, no comments) is allowed, as GraphQL's
// addPullRequestReview makes one.
//
// Commit is the commit the review is of and its comments are placed on, as
// ReviewSubmitted's (card 134b); empty for the head.
type ReviewStarted struct {
	Repo     string          `json:"repo"`
	Number   int             `json:"number"`
	Body     string          `json:"body,omitempty"`
	Commit   string          `json:"commit,omitempty"`
	Comments []InlineComment `json:"comments,omitempty"`
}

// EventType implements eventlog.Payload.
func (ReviewStarted) EventType() eventlog.Type { return TypeReviewStarted }

func (p ReviewStarted) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.reviewAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := a.canComment(pr.issue, ev); err != nil {
		return err
	}
	if id, ok := pr.pendingOf(ev.Actor); ok {
		return fmt.Errorf("%w: %q already has pending review %d on #%d", eventlog.ErrExists, ev.Actor, id, p.Number)
	}
	return d.checkComments(a, pr, p.Commit, p.Comments)
}

func (p ReviewStarted) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	pr.reviews[ev.Seq] = &review{author: ev.Actor, body: p.Body, pending: true, commit: d.reviewCommit(rs, pr, p.Commit)}
	pr.addComments(ev, ev.Seq, p.Comments)
}

// pendingOf is the actor's pending review on the pull request, if any.
func (pr *pull) pendingOf(actor string) (int64, bool) {
	for id, r := range pr.reviews {
		if r.pending && fold(r.author) == fold(actor) {
			return id, true
		}
	}
	return 0, false
}

// ReviewCommentDrafted is a pending review's author adding one comment to it
// after it started (card 122b): a new thread, or a reply in a published
// thread, as GraphQL's addPullRequestReviewThread and
// addPullRequestReviewThreadReply do for a viewer with a pending review
// (believed: the schema's "Adds a new thread to a pending Pull Request
// Review" and "the pending review to which the reply will belong"; no
// capture sends either). The comment is as a started review's: pending,
// seen only by its author, published when the review is submitted and
// removed when it is deleted. Its ID is ids.Child(sequence, 1), and a new
// thread's ID is its comment's, as for any review comment.
//
// A reply to a pending comment, the author's own included, is refused as
// for any review (InlineComment.check): GitHub's UI lets a reviewer answer
// their own pending thread, which the twin doesn't model.
//
// Commit is the commit a new thread is placed on, as ReviewSubmitted's
// (card 134b), whatever the review's; empty for the head.
type ReviewCommentDrafted struct {
	Repo    string        `json:"repo"`
	Number  int           `json:"number"`
	Review  int64         `json:"review"`
	Commit  string        `json:"commit,omitempty"`
	Comment InlineComment `json:"comment"`
}

// EventType implements eventlog.Payload.
func (ReviewCommentDrafted) EventType() eventlog.Type { return TypeReviewCommentDrafted }

func (p ReviewCommentDrafted) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.reviewAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := a.canComment(pr.issue, ev); err != nil {
		return err
	}
	r := pr.reviews[p.Review]
	switch {
	case r == nil || (r.pending && fold(r.author) != fold(ev.Actor)): // someone else's pending review is hidden
		return fmt.Errorf("%w: review %d on #%d", eventlog.ErrReference, p.Review, p.Number)
	case !r.pending:
		return fmt.Errorf("%w: review %d is submitted, and only a pending review takes a drafted comment", eventlog.ErrInvalid, p.Review)
	}
	return d.checkComments(a, pr, p.Commit, []InlineComment{p.Comment})
}

func (p ReviewCommentDrafted) apply(d *Domain, ev eventlog.Event) {
	d.state(p.Repo).prs[p.Number].addComments(ev, p.Review, []InlineComment{p.Comment})
}

// ReviewDeleted is a pending review's author deleting it, with its comments,
// as REST's DELETE .../reviews/{id} does (captured 2026-12-02: 200 with the
// review, still PENDING; nobody else had seen it). A submitted review can't be
// deleted (documented: "Delete a pending review").
type ReviewDeleted struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Review int64  `json:"review"`
}

// EventType implements eventlog.Payload.
func (ReviewDeleted) EventType() eventlog.Type { return TypeReviewDeleted }

func (p ReviewDeleted) check(d *Domain, ev eventlog.Event) error {
	_, pr, err := d.reviewAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	r := pr.reviews[p.Review]
	switch {
	case r == nil || (r.pending && fold(r.author) != fold(ev.Actor)):
		return fmt.Errorf("%w: review %d on #%d", eventlog.ErrReference, p.Review, p.Number)
	case !r.pending:
		return fmt.Errorf("%w: review %d is submitted, and only a pending review can be deleted", eventlog.ErrNotAllowed, p.Review)
	}
	return nil
}

// apply removes the review, its comments and the threads they started. Its
// comments can only start threads or answer published ones (a pending comment
// can't be answered), so a thread one started holds only its comments, and a
// reply it drafted in a published thread leaves that thread's other comments.
func (p ReviewDeleted) apply(d *Domain, _ eventlog.Event) {
	pr := d.state(p.Repo).prs[p.Number]
	for id, c := range pr.reviewCmts {
		if c.review != p.Review {
			continue
		}
		t := pr.threads[c.thread]
		t.comments = removeID(t.comments, id)
		if len(t.comments) == 0 {
			delete(pr.threads, c.thread)
		}
		delete(pr.reviewCmts, id)
	}
	delete(pr.reviews, p.Review)
}
