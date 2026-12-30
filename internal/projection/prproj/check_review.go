package prproj

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Who may review a pull request, and change a review, its comments and their threads
// (docs/domain-pull-requests.md). A pending review is its author's alone: to anybody else there is
// no such review.

// reviewAccess is pullAccess for a write to a pull request's reviews, their comments and their
// threads, which an App needs pull_requests for.
func reviewAccess(db projection.DB, ev eventlog.Event, repo string, number int, need orgdomain.Permission) (orgproj.RepoAccess, mergingPull, error) {
	a, pr, err := pullAccess(db, ev, repo, number, need)
	if err == nil {
		err = a.RequireGrant(db, "pull_requests")
	}
	return a, pr, err
}

// reviewing is reviewAccess for who makes a review or adds to one, which a lock keeps from.
func reviewing(db projection.DB, ev eventlog.Event, repo string, number int) (orgproj.RepoAccess, mergingPull, error) {
	a, pr, err := reviewAccess(db, ev, repo, number, orgdomain.Read)
	if err == nil {
		err = canComment(a, number, pr.locked)
	}
	return a, pr, err
}

// reviewNow is a review as it is.
type reviewNow struct {
	author    int64
	state     string // pendingState, or a prdomain.ReviewState
	body      string
	dismissed bool
}

// reviewIn is a pull request's review, or a refusal.
func reviewIn(db projection.DB, pr mergingPull, id int64) (r reviewNow, err error) {
	if !db.Get(`SELECT author_id, state, COALESCE(body, ''), dismissed FROM reviews WHERE id = ? AND pull_id = ?`, []any{id, pr.id}, &r.author, &r.state, &r.body, &r.dismissed) {
		return r, fmt.Errorf("%w: review %d on #%d", eventlog.ErrReference, id, pr.number)
	}
	return r, nil
}

// reviewSeen is reviewIn for somebody, to whom another's pending one isn't there.
func reviewSeen(db projection.DB, a orgproj.RepoAccess, pr mergingPull, id int64) (reviewNow, error) {
	r, err := reviewIn(db, pr, id)
	if err == nil && r.state == pendingState && r.author != a.By.ID {
		err = fmt.Errorf("%w: review %d on #%d", eventlog.ErrReference, id, pr.number)
	}
	return r, err
}

func checkReviewSubmitted(db projection.DB, ev eventlog.Event, p prdomain.ReviewSubmitted) error {
	a, pr, err := reviewing(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := p.Verdict(ev.Actor, pr.author == a.By.ID); err != nil {
		return err
	}
	saysNothing := func(also bool) error {
		if p.State != prdomain.Approved && p.Body == "" && !also {
			return fmt.Errorf("%w: a %s review needs a body or a comment", eventlog.ErrInvalid, p.State)
		}
		return nil
	}
	if p.Review == 0 {
		if id, ok := pendingOf(db, a, pr); ok {
			return fmt.Errorf("%w: %q has pending review %d on #%d, so can't review it again until that is submitted or deleted", eventlog.ErrExists, ev.Actor, id, p.Number)
		}
		if err := saysNothing(len(p.Comments) > 0); err != nil {
			return err
		}
		return checkComments(db, a, pr, p.Commit, p.Comments)
	}
	r, err := reviewSeen(db, a, pr, p.Review)
	switch {
	case err != nil:
		return err
	case r.state != pendingState:
		return fmt.Errorf("%w: review %d is already submitted", eventlog.ErrInvalid, p.Review)
	case p.Commit != "":
		return fmt.Errorf("%w: a pending review's commit is given when it is started", eventlog.ErrInvalid)
	case len(p.Comments) > 0:
		return fmt.Errorf("%w: a pending review's comments are given when it is started", eventlog.ErrInvalid)
	}
	return saysNothing(r.body != "" || db.Has(`SELECT 1 FROM review_comments WHERE pull_id = ? AND review_id = ?`, pr.id, p.Review))
}

// pendingOf is the writer's pending review of the pull request, if any.
func pendingOf(db projection.DB, a orgproj.RepoAccess, pr mergingPull) (id int64, ok bool) {
	ok = db.Get(`SELECT id FROM reviews WHERE pull_id = ? AND author_id = ? AND state = ?`, []any{pr.id, a.By.ID, pendingState}, &id)
	return id, ok
}

func checkReviewStarted(db projection.DB, ev eventlog.Event, p prdomain.ReviewStarted) error {
	a, pr, err := reviewing(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if id, ok := pendingOf(db, a, pr); ok {
		return fmt.Errorf("%w: %q already has pending review %d on #%d", eventlog.ErrExists, ev.Actor, id, p.Number)
	}
	return checkComments(db, a, pr, p.Commit, p.Comments)
}

func checkReviewCommentDrafted(db projection.DB, ev eventlog.Event, p prdomain.ReviewCommentDrafted) error {
	a, pr, err := reviewing(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	r, err := reviewSeen(db, a, pr, p.Review)
	switch {
	case err != nil:
		return err
	case r.state != pendingState:
		return fmt.Errorf("%w: review %d is submitted, and only a pending review takes a drafted comment", eventlog.ErrInvalid, p.Review)
	}
	return checkComments(db, a, pr, p.Commit, []prdomain.InlineComment{p.Comment})
}

// checkComments refuses the comments of a new review on a commit of the pull request, "" for its
// head, that aren't replies to what is there or on the diff up to that commit.
func checkComments(db projection.DB, a orgproj.RepoAccess, pr mergingPull, commit string, comments []prdomain.InlineComment) error {
	if len(comments) >= ids.ChildrenPerSequence {
		return fmt.Errorf("%w: %d comments in one review (the most is %d)", eventlog.ErrInvalid, len(comments), ids.ChildrenPerSequence-1)
	}
	var files []gitmodel.FileDiff
	if commit != "" || slices.ContainsFunc(comments, func(c prdomain.InlineComment) bool { return c.ReplyTo == 0 }) {
		store, err := loadStore(db.Context(), db, a.ID)
		if err != nil {
			return err
		}
		// By its full SHA in lower case (card 134b; believed: GitHub's description of
		// commit_id, "the SHA of the commit needing a comment", and its 422 for a
		// commit outside the pull request, not captured).
		if commit != "" && (!store.IsAncestor(commit, pr.headSHA) || pr.mergeBase != "" && store.IsAncestor(commit, pr.mergeBase)) {
			return fmt.Errorf("%w: commit %q is not one of the commits of #%d", eventlog.ErrInvalid, commit, pr.number)
		}
		files = store.DiffRange(pr.mergeBase, orHead(commit, pr.headSHA))
	}
	for i, c := range comments {
		if commit != "" && c.ReplyTo != 0 {
			return fmt.Errorf("comment %d: %w: a reply is on its thread's commit, so its review names none", i+1, eventlog.ErrInvalid)
		}
		// believed: a pending comment can't be answered from another review
		// (only its author can see it, and GitHub's replies to one go into the
		// same pending review, which the twin doesn't model).
		published := c.ReplyTo != 0 && db.Has(`SELECT 1 FROM review_comments WHERE id = ? AND pull_id = ? AND published_at IS NOT NULL`, c.ReplyTo, pr.id)
		if err := c.Fits(pr.number, files, published); err != nil {
			return fmt.Errorf("comment %d: %w", i+1, err)
		}
	}
	return nil
}

func checkReviewDeleted(db projection.DB, ev eventlog.Event, p prdomain.ReviewDeleted) error {
	a, pr, err := reviewAccess(db, ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	r, err := reviewSeen(db, a, pr, p.Review)
	if err == nil && r.state != pendingState {
		return fmt.Errorf("%w: review %d is submitted, and only a pending review can be deleted", eventlog.ErrNotAllowed, p.Review)
	}
	return err
}

func checkReviewDismissed(db projection.DB, ev eventlog.Event, p prdomain.ReviewDismissed) error {
	a, pr, err := reviewAccess(db, ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	r, err := reviewIn(db, pr, p.Review)
	switch {
	case err != nil:
		return err
	case r.state == pendingState: // its author's alone, and with no verdict to dismiss
		return fmt.Errorf("%w: review %d on #%d", eventlog.ErrReference, p.Review, p.Number)
	case r.state == string(prdomain.Commented):
		return fmt.Errorf("%w: review %d only commented, and a comment review can't be dismissed", eventlog.ErrNotAllowed, p.Review)
	case r.dismissed:
		return fmt.Errorf("%w: review %d is already dismissed", eventlog.ErrInvalid, p.Review)
	case p.Message == "":
		return fmt.Errorf("%w: a dismissal needs a message", eventlog.ErrInvalid)
	}
	layers, err := layersIn(db, a, pr.base)
	if err != nil {
		return err
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	may, err := prdomain.MayDismiss(by, layers)
	if err == nil && !may { // no document gives GitHub's answer (B24)
		err = prdomain.UnmodelledRule("GitHub's answer to dismissing a review without being one of those the rule lets")
	}
	return err
}

func checkReviewEdited(db projection.DB, ev eventlog.Event, p prdomain.ReviewEdited) error {
	a, pr, err := reviewAccess(db, ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	r, err := reviewIn(db, pr, p.Review)
	switch {
	case err != nil:
		return err
	case r.author != a.By.ID:
		return fmt.Errorf("%w: %q didn't write review %d", eventlog.ErrNotAllowed, ev.Actor, p.Review)
	case r.state == pendingState: // believed: not modelled; review_submitted gives a pending review its final body
		return fmt.Errorf("%w: review %d is pending: submit it with the body instead", eventlog.ErrInvalid, p.Review)
	case p.Body == "":
		return fmt.Errorf("%w: a review edit needs a body", eventlog.ErrInvalid)
	}
	return nil
}

// threadIn says whether a thread is resolved, for somebody to change that: the pull request's
// author, or who has write (believed).
func threadIn(db projection.DB, ev eventlog.Event, repo string, number int, thread int64) (resolved bool, err error) {
	a, pr, err := reviewAccess(db, ev, repo, number, orgdomain.Read)
	if err != nil {
		return false, err
	}
	// Resolving asks more of an App than replying (believed, from public
	// reports: docs/app-writers.md#inline-comments-and-threads).
	if err := a.RequireGrant(db, permContents); err != nil {
		return false, err
	}
	first, err := commentIn(db, pr, thread)
	if err != nil || first.thread != thread || first.pending { // a pending thread is its author's alone (believed)
		return false, fmt.Errorf("%w: review thread %d on #%d", eventlog.ErrReference, thread, number)
	}
	db.Get(`SELECT is_resolved FROM review_threads WHERE id = ?`, []any{thread}, &resolved)
	return resolved, authorOrWrite(a, pr.author, number, "resolve its threads")
}

func checkThreadResolved(db projection.DB, ev eventlog.Event, p prdomain.ReviewThreadResolved) error {
	resolved, err := threadIn(db, ev, p.Repo, p.Number, p.Thread)
	if err == nil && resolved {
		return fmt.Errorf("%w: thread %d is already resolved", eventlog.ErrInvalid, p.Thread)
	}
	return err
}

func checkThreadUnresolved(db projection.DB, ev eventlog.Event, p prdomain.ReviewThreadUnresolved) error {
	resolved, err := threadIn(db, ev, p.Repo, p.Number, p.Thread)
	if err == nil && !resolved {
		return fmt.Errorf("%w: thread %d is not resolved", eventlog.ErrInvalid, p.Thread)
	}
	return err
}

// commentNow is a review comment as it is. A thread's ID is its first comment's.
type commentNow struct {
	author, thread int64
	pending        bool // its review is
}

// commentIn is a pull request's review comment, or a refusal.
func commentIn(db projection.DB, pr mergingPull, id int64) (c commentNow, err error) {
	if !db.Get(`SELECT author_id, thread_id, published_at IS NULL FROM review_comments WHERE id = ? AND pull_id = ?`, []any{id, pr.id}, &c.author, &c.thread, &c.pending) {
		return c, fmt.Errorf("%w: review comment %d on #%d", eventlog.ErrReference, id, pr.number)
	}
	return c, nil
}

func checkReviewCommentEdited(db projection.DB, ev eventlog.Event, p prdomain.ReviewCommentEdited) error {
	a, pr, err := reviewAccess(db, ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	c, err := commentIn(db, pr, p.Comment)
	switch {
	case err != nil:
		return err
	case c.author != a.By.ID:
		return fmt.Errorf("%w: %q didn't write review comment %d", eventlog.ErrNotAllowed, ev.Actor, p.Comment)
	case p.Body == "":
		return fmt.Errorf("%w: a comment with no body", eventlog.ErrInvalid)
	}
	return nil
}

func checkReviewCommentDeleted(db projection.DB, ev eventlog.Event, p prdomain.ReviewCommentDeleted) error {
	a, pr, err := reviewAccess(db, ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	c, err := commentIn(db, pr, p.Comment)
	switch {
	case err != nil:
		return err
	case c.pending: // believed: not modelled; review_deleted removes a pending review whole
		return fmt.Errorf("%w: review comment %d is in a pending review: delete the review instead", eventlog.ErrInvalid, p.Comment)
	case c.author != a.By.ID && !a.Role.AtLeast(orgdomain.Write):
		return fmt.Errorf("%w: %q didn't write review comment %d and doesn't have write", eventlog.ErrNotAllowed, ev.Actor, p.Comment)
	case c.thread == p.Comment && db.Has(`SELECT 1 FROM review_comments WHERE pull_id = ? AND thread_id = ? AND id <> thread_id`, pr.id, c.thread):
		return fmt.Errorf("%w: review comment %d", prdomain.ErrThreadReplied, p.Comment)
	}
	return nil
}

func checkPRFileViewed(db projection.DB, ev eventlog.Event, p prdomain.PRFileViewed) error {
	return checkChangedFile(db, ev, p.Repo, p.Number, p.Path)
}

func checkPRFileUnviewed(db projection.DB, ev eventlog.Event, p prdomain.PRFileUnviewed) error {
	return checkChangedFile(db, ev, p.Repo, p.Number, p.Path)
}

// checkChangedFile is the rule both share: the actor can read the pull request, and path is one of
// its changed files now, by its path at the head: a renamed file's new one.
func checkChangedFile(db projection.DB, ev eventlog.Event, repo string, number int, path string) error {
	_, pr, err := pullAccess(db, ev, repo, number, orgdomain.Read)
	if err == nil && !db.Has(`SELECT 1 FROM pull_files WHERE pull_id = ? AND path = ?`, pr.id, path) {
		return fmt.Errorf("%w: %q is not a changed file of #%d", eventlog.ErrReference, path, number)
	}
	return err
}
