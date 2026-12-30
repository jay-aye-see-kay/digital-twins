package prproj

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What a write to the conversation of an issue or a pull request is held to: its comments, and
// the reactions to anything on it (docs/domain-issues.md#issue-comments).

// conversationIn is issueIn for a comment's writes. An App may comment on a pull request with
// issues or pull_requests, and on a plain issue with issues alone (believed).
func conversationIn(db projection.DB, ev eventlog.Event, repo string, number int) (orgproj.RepoAccess, checkedIssue, error) {
	a, is, err := issueIn(db, ev, repo, number, orgdomain.Read)
	if err != nil {
		return a, is, err
	}
	anyOf := []string{permIssues}
	if is.pull != 0 {
		anyOf = append(anyOf, permPulls)
	}
	return a, is, a.RequireGrant(db, anyOf...)
}

// issueCommentNow is a comment of an issue or a pull request as a check finds it.
type issueCommentNow struct {
	author            int64
	pinned, minimized bool
}

func commentOn(db projection.DB, is checkedIssue, id int64) (c issueCommentNow, err error) {
	if !db.Get(`SELECT author_id, pinned_at IS NOT NULL, minimized IS NOT NULL FROM issue_comments WHERE issue_id = ? AND id = ?`,
		[]any{is.id, id}, &c.author, &c.pinned, &c.minimized) {
		err = fmt.Errorf("%w: comment %d on #%d", eventlog.ErrReference, id, is.number)
	}
	return c, err
}

func checkIssueCommentPosted(db projection.DB, ev eventlog.Event, p prdomain.IssueCommentPosted) error {
	a, is, err := conversationIn(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := canComment(a, p.Number, is.locked); err != nil {
		return err
	}
	return commentBody(p.Body)
}

func commentBody(body string) error {
	if body == "" {
		return fmt.Errorf("%w: a comment with no body", eventlog.ErrInvalid)
	}
	return nil
}

func checkIssueCommentEdited(db projection.DB, ev eventlog.Event, p prdomain.IssueCommentEdited) error {
	a, is, err := conversationIn(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	c, err := commentOn(db, is, p.Comment)
	if err != nil {
		return err
	}
	if c.author != a.By.ID && !a.Role.AtLeast(orgdomain.Admin) {
		return fmt.Errorf("%w: %q didn't write comment %d and isn't an admin", eventlog.ErrNotAllowed, ev.Actor, p.Comment)
	}
	return commentBody(p.Body)
}

// wroteOrWrites refuses who neither wrote a comment nor has write, for its deletion, and to
// minimize it or show it again.
func wroteOrWrites(a orgproj.RepoAccess, c issueCommentNow, id int64) error {
	if c.author != a.By.ID && !a.Role.AtLeast(orgdomain.Write) {
		return fmt.Errorf("%w: %q didn't write comment %d and doesn't have write", eventlog.ErrNotAllowed, a.By.Login, id)
	}
	return nil
}

func checkIssueCommentDeleted(db projection.DB, ev eventlog.Event, p prdomain.IssueCommentDeleted) error {
	a, is, err := conversationIn(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	c, err := commentOn(db, is, p.Comment)
	if err != nil {
		return err
	}
	return wroteOrWrites(a, c, p.Comment)
}

// shownComment is the comment that a minimize or its undoing names, for who may do either.
func shownComment(db projection.DB, ev eventlog.Event, repo string, number int, id int64) (issueCommentNow, error) {
	a, is, err := issueIn(db, ev, repo, number, orgdomain.Read)
	if err != nil {
		return issueCommentNow{}, err
	}
	c, err := commentOn(db, is, id)
	if err != nil {
		return c, err
	}
	return c, wroteOrWrites(a, c, id)
}

func checkCommentMinimized(db projection.DB, ev eventlog.Event, p prdomain.CommentMinimized) error {
	c, err := shownComment(db, ev, p.Repo, p.Number, p.Comment)
	switch {
	case err != nil:
		return err
	case !p.Classifier.Valid():
		return fmt.Errorf("%w: classifier %q", eventlog.ErrInvalid, p.Classifier)
	case c.minimized:
		return fmt.Errorf("%w: comment %d is already minimized", eventlog.ErrExists, p.Comment)
	}
	return nil
}

func checkCommentUnminimized(db projection.DB, ev eventlog.Event, p prdomain.CommentUnminimized) error {
	c, err := shownComment(db, ev, p.Repo, p.Number, p.Comment)
	if err == nil && !c.minimized {
		err = fmt.Errorf("%w: comment %d isn't minimized", eventlog.ErrInvalid, p.Comment)
	}
	return err
}

// pinnedComment is the comment that a pin or an unpin names, and the issue that it is on.
func pinnedComment(db projection.DB, ev eventlog.Event, repo string, number int, id int64) (checkedIssue, issueCommentNow, error) {
	_, is, err := issueIn(db, ev, repo, number, orgdomain.Write)
	if err != nil {
		return is, issueCommentNow{}, err
	}
	c, err := commentOn(db, is, id)
	return is, c, err
}

func checkIssueCommentPinned(db projection.DB, ev eventlog.Event, p prdomain.IssueCommentPinned) error {
	is, c, err := pinnedComment(db, ev, p.Repo, p.Number, p.Comment)
	if err != nil {
		return err
	}
	if c.pinned {
		return fmt.Errorf("%w: comment %d is already pinned", eventlog.ErrExists, p.Comment)
	}
	var other int64
	if db.Get(`SELECT id FROM issue_comments WHERE issue_id = ? AND pinned_at IS NOT NULL`, []any{is.id}, &other) {
		return fmt.Errorf("%w: #%d already has comment %d pinned", eventlog.ErrInvalid, p.Number, other)
	}
	return nil
}

func checkIssueCommentUnpinned(db projection.DB, ev eventlog.Event, p prdomain.IssueCommentUnpinned) error {
	_, c, err := pinnedComment(db, ev, p.Repo, p.Number, p.Comment)
	if err == nil && !c.pinned {
		err = fmt.Errorf("%w: comment %d isn't pinned", eventlog.ErrInvalid, p.Comment)
	}
	return err
}

func checkReactionAdded(db projection.DB, ev eventlog.Event, p prdomain.ReactionAdded) error {
	return checkReaction(db, ev, p, true)
}

func checkReactionRemoved(db projection.DB, ev eventlog.Event, p prdomain.ReactionRemoved) error {
	return checkReaction(db, ev, prdomain.ReactionAdded(p), false)
}

// checkReaction refuses a reaction that the actor adds a second time, or takes back and never
// made. Anyone who reads may react, and an App's grant isn't asked, as a comment's is: the worlds
// people saved before an App's token could react (card 353), the base world among them, tell of a
// bot's reaction made with pull_requests alone, and must still load. Each API checks the token
// instead (docs/app-writers.md#reactions).
func checkReaction(db projection.DB, ev eventlog.Event, p prdomain.ReactionAdded, adds bool) error {
	a, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Read)
	switch {
	case err != nil:
		return err
	case !p.Subject.Valid():
		return fmt.Errorf("%w: reaction subject %q", eventlog.ErrInvalid, p.Subject)
	case !p.Content.Valid():
		return errReaction(p.Content)
	case !hasSubject(db, is, p.Subject, p.ID):
		return fmt.Errorf("%w: %s %d on #%d", eventlog.ErrReference, p.Subject, p.ID, p.Number)
	}
	return reactsOnce(ev, p.Content, adds, db.Has(`SELECT 1 FROM reactions WHERE subject = ? AND subject_id = ? AND user_id = ? AND content = ? AND issue_id = ?`,
		string(p.Subject), p.ID, a.By.ID, string(p.Content), is.id))
}

func errReaction(c prdomain.Content) error {
	return fmt.Errorf("%w: reaction %q (want +1, -1, laugh, hooray, confused, heart, rocket or eyes)", eventlog.ErrInvalid, c)
}

// hasSubject says whether an issue has the thing a reaction is on: itself, one of its comments,
// or, on a pull request, a review or a review comment. Nothing pending can be reacted to, not even
// by its author (believed).
func hasSubject(db projection.DB, is checkedIssue, s prdomain.Subject, id int64) bool {
	switch s {
	case prdomain.OnIssue:
		return id == 0
	case prdomain.OnIssueComment:
		return db.Has(`SELECT 1 FROM issue_comments WHERE issue_id = ? AND id = ?`, is.id, id)
	case prdomain.OnReview:
		return db.Has(`SELECT 1 FROM reviews WHERE pull_id = ? AND id = ? AND state <> 'pending'`, is.pull, id)
	case prdomain.OnReviewComment:
		return db.Has(`SELECT 1 FROM review_comments c JOIN reviews r ON r.id = c.review_id WHERE c.pull_id = ? AND c.id = ? AND r.state <> 'pending'`, is.pull, id)
	case prdomain.OnCommitComment, prdomain.OnRelease: // on no issue: their reactions are writes of their own
	}
	return false
}
