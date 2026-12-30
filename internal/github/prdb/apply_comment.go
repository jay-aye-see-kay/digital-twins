package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// commentFeature is what is said on an issue or a pull request: comments,
// reviews, their threads and reactions.
func commentFeature() feature {
	return feature{
		Name:   "comments and reviews",
		Tables: slices.Concat(conversationTables(), reviewTables(), reactionTables()),
		Writes: map[write.Type]statedb.Change{
			prdomain.TypeIssueCommentPosted:     statedb.Checked(checkIssueCommentPosted, applyIssueCommentPosted),
			prdomain.TypeIssueCommentEdited:     statedb.Checked(checkIssueCommentEdited, applyIssueCommentEdited),
			prdomain.TypeIssueCommentDeleted:    statedb.Checked(checkIssueCommentDeleted, applyIssueCommentDeleted),
			prdomain.TypeReviewSubmitted:        statedb.Checked(checkReviewSubmitted, applyReviewSubmitted),
			prdomain.TypeReviewStarted:          statedb.Checked(checkReviewStarted, applyReviewStarted),
			prdomain.TypeReviewDeleted:          statedb.Checked(checkReviewDeleted, applyReviewDeleted),
			prdomain.TypeReviewCommentDrafted:   statedb.Checked(checkReviewCommentDrafted, applyReviewCommentDrafted),
			prdomain.TypeReviewDismissed:        statedb.Checked(checkReviewDismissed, applyReviewDismissed),
			prdomain.TypeReviewEdited:           statedb.Checked(checkReviewEdited, applyReviewEdited),
			prdomain.TypeReviewThreadResolved:   statedb.Checked(checkThreadResolved, applyThreadResolved),
			prdomain.TypeReviewThreadUnresolved: statedb.Checked(checkThreadUnresolved, applyThreadUnresolved),
			prdomain.TypeReviewCommentEdited:    statedb.Checked(checkReviewCommentEdited, applyReviewCommentEdited),
			prdomain.TypeReviewCommentDeleted:   statedb.Checked(checkReviewCommentDeleted, applyReviewCommentDeleted),
			prdomain.TypeReactionAdded:          statedb.Checked(checkReactionAdded, applyReactionAdded),
			prdomain.TypeReactionRemoved:        statedb.Checked(checkReactionRemoved, applyReactionRemoved),
		},
		Bumps: commentBumpRules(),
	}
}

// commentBumpRules are the rules for comments, reviews, threads and
// reactions.
func commentBumpRules() map[write.Type]rule {
	return map[write.Type]rule{
		prdomain.TypeIssueCommentPosted: pull(false, "issue_comment_posted, on an open, closed or merged pull request"),
		prdomain.TypeIssueCommentEdited: {
			Bumps: "the pull request and the comment", Status: statedb.Captured,
			Source: "domain-pull-requests.md updatedAt: issue_comment_edited; the comment's own is its last edit",
			rows: rowsOf(func(p prdomain.IssueCommentEdited) []bump {
				return []bump{pullBump(p.Repo, p.Number), {query: bumpIssueComment, args: []any{p.Comment}}}
			}),
		},
		prdomain.TypeIssueCommentDeleted: pull(false, "issue_comment_deleted"),
		prdomain.TypeReviewSubmitted:     pull(true, "review_submitted, any state, and a reply in a thread"),
		prdomain.TypeReviewStarted:       none(statedb.Captured, "domain-pull-requests.md updatedAt: review_started (a pending review, 12 s)"),
		prdomain.TypeReviewDeleted:       none(statedb.Captured, "domain-pull-requests.md updatedAt: review_deleted (a pending review, 13 s)"),
		// Card 122b. Believed: a comment added to a pending review bumps
		// nothing, as starting one doesn't (captured); no capture adds one.
		prdomain.TypeReviewCommentDrafted: none(statedb.Believed, "domain-pull-requests.md updatedAt: review_comment_drafted (believed, as review_started)"),
		prdomain.TypeReviewDismissed: {
			Bumps: "the pull request (delayed) and the review", Delayed: true, Status: statedb.Captured,
			Source: "domain-pull-requests.md updatedAt: review_dismissed; the review's updatedAt becomes the dismissal's time",
			rows: rowsOf(func(p prdomain.ReviewDismissed) []bump {
				return []bump{pullBump(p.Repo, p.Number), {query: bumpReview, args: []any{p.Review}}}
			}),
		},
		prdomain.TypeReviewEdited: {
			Bumps: "the pull request (delayed) and the review", Delayed: true, Status: statedb.Captured,
			Source: "domain-pull-requests.md updatedAt: review_edited (03:52:04, read at 03:52:10: the review's updatedAt was the edit's; the pull request's moved to it by 03:52:17)",
			rows: rowsOf(func(p prdomain.ReviewEdited) []bump {
				return []bump{pullBump(p.Repo, p.Number), {query: bumpReview, args: []any{p.Review}}}
			}),
		},
		prdomain.TypeReviewThreadResolved:   none(statedb.Captured, "domain-pull-requests.md updatedAt: review_thread_resolved (30 s)"),
		prdomain.TypeReviewThreadUnresolved: none(statedb.Captured, "domain-pull-requests.md updatedAt: review_thread_unresolved (14 s)"),
		prdomain.TypeReviewCommentEdited: {
			Bumps: "the comment, not the pull request", Status: statedb.Captured,
			Source: "domain-pull-requests.md updatedAt: review_comment_edited (no bump, 30 s); the comment's own is its last edit",
			rows: rowsOf(func(p prdomain.ReviewCommentEdited) []bump {
				return []bump{{query: bumpReviewComment, args: []any{p.Comment}}}
			}),
		},
		prdomain.TypeReviewCommentDeleted: pull(true, "review_comment_deleted"),
		prdomain.TypeReactionAdded:        none(statedb.Captured, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own"),
		prdomain.TypeReactionRemoved:      none(statedb.Captured, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own"),
	}
}

func applyIssueCommentPosted(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.IssueCommentPosted) error {
	issue, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	author, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO issue_comments (id, issue_id, author_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		w.Seq, issue, author, p.Body, ts(w), ts(w)); err != nil {
		return err
	}
	return subscribeCause(ctx, tx, w, issue, author)
}

// applyIssueCommentEdited changes the body; the comment's updated_at is
// its bump rule's.
func applyIssueCommentEdited(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.IssueCommentEdited) error {
	editor, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE issue_comments SET body = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`, p.Body, ts(w), editor, p.Comment); err != nil {
		return err
	}
	return recordEdit(ctx, tx, w, nil, p.Comment)
}

func applyIssueCommentDeleted(ctx context.Context, tx statedb.Tx, _ write.Write, p prdomain.IssueCommentDeleted) error {
	if err := exec(ctx, tx, `DELETE FROM reactions WHERE subject = 'issue_comment' AND subject_id = ?`, p.Comment); err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM issue_comments WHERE id = ?`, p.Comment)
}

// applyReviewSubmitted makes the review, and for each comment either a new
// thread (whose ID is the comment's) or a reply in the thread of the comment
// it answers, on the head the pull request has now, and ends the reviewer's
// own review request (endOwnReviewRequest). A pending review's
// submission gives it its state, its body if one is given, and its submission
// time, which its comments take as their updated and published times while
// keeping their creation (captured 2026-12-02, review-extras).
func applyReviewSubmitted(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReviewSubmitted) error {
	if err := endOwnReviewRequest(ctx, tx, w, p.Repo, p.Number); err != nil {
		return err
	}
	if err := subscribeLogin(ctx, tx, w, p.Repo, p.Number, w.Actor); err != nil {
		return err
	}
	if p.Review != 0 {
		if err := execOne(ctx, tx, `UPDATE reviews SET state = ?, body = coalesce(?, body), submitted_at = ?, submitted_seq = ?, updated_at = ? WHERE id = ?`,
			string(p.State), null(p.Body), ts(w), w.Seq, ts(w), p.Review); err != nil {
			return err
		}
		return exec(ctx, tx, `UPDATE review_comments SET updated_at = ?, published_at = ? WHERE review_id = ?`, ts(w), ts(w), p.Review)
	}
	return insertReview(ctx, tx, w, p.Repo, p.Number, string(p.State), p.Body, p.Commit, p.Comments)
}

// endOwnReviewRequest removes the submitting reviewer's review request, if
// any: "Once a requested reviewer submits a review, they are no longer
// considered a requested reviewer" (the description of GET
// .../requested_reviewers; believed). A team's request is runOnBehalf's.
func endOwnReviewRequest(ctx context.Context, tx statedb.Tx, w write.Write, repo string, number int) error {
	pull, err := pullIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	return exec(ctx, tx, `DELETE FROM pull_review_requests WHERE pull_id = ? AND user_id = ?`, pull, user)
}

// applyReviewStarted makes a pending review and its comments, as
// applyReviewSubmitted does a submitted one, with no submission time.
func applyReviewStarted(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReviewStarted) error {
	return insertReview(ctx, tx, w, p.Repo, p.Number, pendingState, p.Body, p.Commit, p.Comments)
}

// applyReviewCommentDrafted adds one pending comment to the actor's pending
// review, on the commit it names or the head the pull request has now (card
// 122b, 134b): created now,
// published when the review is submitted (applyReviewSubmitted publishes
// every comment of the review).
func applyReviewCommentDrafted(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReviewCommentDrafted) error {
	pull, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	author, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	head, err := one[string](ctx, tx, `SELECT head_sha FROM pulls WHERE id = ?`, pull)
	if err != nil {
		return err
	}
	return insertComments(ctx, tx, w, reviewRow{id: p.Review, pull: pull, author: author, head: head, commit: orHead(p.Commit, head)}, []prdomain.InlineComment{p.Comment})
}

// pendingState is reviews.state for a review not yet submitted.
const pendingState = "pending"

// applyReviewDeleted removes a pending review, its comments and the threads
// they started (its comments' reactions too, though there can be none).
func applyReviewDeleted(ctx context.Context, tx statedb.Tx, _ write.Write, p prdomain.ReviewDeleted) error {
	started, err := queryAll(ctx, tx, func(r *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(r.Scan(&id))
	}, `SELECT id FROM review_comments WHERE review_id = ? AND reply_to_id IS NULL ORDER BY id`, p.Review)
	if err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM reactions WHERE subject = 'review_comment' AND subject_id IN (SELECT id FROM review_comments WHERE review_id = ?)`,
		`DELETE FROM reactions WHERE subject = 'review' AND subject_id = ?`,
		`DELETE FROM review_comments WHERE review_id = ?`,
	} {
		if err := exec(ctx, tx, q, p.Review); err != nil {
			return err
		}
	}
	for _, id := range started {
		if err := execOne(ctx, tx, `DELETE FROM review_threads WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return execOne(ctx, tx, `DELETE FROM reviews WHERE id = ? AND state = 'pending'`, p.Review)
}

// orHead is the commit an event names, or the head if it names none.
func orHead(commit, head string) string {
	if commit == "" {
		return head
	}
	return commit
}

// insertReview makes a review in state (pending or a verdict) and its
// comments, of commit (the head if ""; card 134b: the review's commit_id
// is the commit sent, believed).
func insertReview(ctx context.Context, tx statedb.Tx, w write.Write, repo string, number int, state, body, commit string, comments []prdomain.InlineComment) error {
	pull, err := pullIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	author, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	head, err := one[string](ctx, tx, `SELECT head_sha FROM pulls WHERE id = ?`, pull)
	if err != nil {
		return err
	}
	var submitted, submittedSeq any = ts(w), w.Seq
	if state == pendingState {
		submitted, submittedSeq = nil, nil
	}
	if err := execOne(ctx, tx, `INSERT INTO reviews (id, pull_id, author_id, state, body, commit_sha, created_at, submitted_at, submitted_seq, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.Seq, pull, author, state, null(body), orHead(commit, head), ts(w), submitted, submittedSeq, ts(w)); err != nil {
		return err
	}
	return insertComments(ctx, tx, w, reviewRow{id: w.Seq, pull: pull, author: author, head: head, commit: orHead(commit, head), submitted: submitted}, comments)
}

// reviewRow is what a review's new comments take from it and the pull
// request: the review, the pull request, the author, the head now, the
// commit new threads are on (the head, or an earlier commit, card 134b),
// and the publication time (nil while pending).
type reviewRow struct {
	id, pull, author int64
	head, commit     string
	submitted        any
}

// insertComments makes the write's comments in review r: each starts a
// thread (whose ID is the comment's) or replies in the thread of the comment
// it answers. Their IDs are ids.Child(the write's sequence, 1), (.., 2), ...
func insertComments(ctx context.Context, tx statedb.Tx, w write.Write, r reviewRow, comments []prdomain.InlineComment) error {
	pull, head := r.pull, r.head
	if r.commit == "" {
		r.commit = head
	}
	for i, c := range comments {
		id := ids.Child(w.Seq, i+1)
		var thread int64
		var replyTo any
		if c.ReplyTo != 0 {
			var err error
			if thread, err = one[int64](ctx, tx, `SELECT thread_id FROM review_comments WHERE id = ? AND pull_id = ?`, c.ReplyTo, pull); err != nil {
				return err
			}
			replyTo = thread
		} else {
			thread = id
			if err := startThread(ctx, tx, id, r, c); err != nil {
				return err
			}
		}
		if err := execOne(ctx, tx, `INSERT INTO review_comments (id, thread_id, pull_id, review_id, author_id, reply_to_id, body, commit_sha, created_at, updated_at, published_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, thread, pull, r.id, r.author, replyTo, c.Body, head, ts(w), ts(w), r.submitted); err != nil {
			return err
		}
	}
	return nil
}

// startThread makes the thread comment c of review r starts, with id. On
// an earlier commit than the head (card 134b) it is placed at the head
// now, as a push places one (the threads system).
func startThread(ctx context.Context, tx statedb.Tx, id int64, r reviewRow, c prdomain.InlineComment) error {
	if err := insertThread(ctx, tx, id, r.pull, r.commit, c); err != nil {
		return err
	}
	if r.commit == r.head {
		return nil
	}
	return refreshThreads(ctx, tx, `t.id = ?`, []any{id})
}

// fileThreadLine is the line GitHub reads for a file-level thread, and for its
// comment over REST: 1 (captured 2026-12-02, review-extras; GraphQL's comment
// reads null, which the read side says).
const fileThreadLine = 1

// insertThread makes the thread a comment starts, at its place in the diff
// of commit (the head, or an earlier commit, card 134b).
func insertThread(ctx context.Context, tx statedb.Tx, id, pull int64, commit string, c prdomain.InlineComment) error {
	line, side := c.Line, string(c.SideOrDefault())
	if c.SubjectOrDefault() == prdomain.OnFile {
		line, side = fileThreadLine, string(prdomain.Right)
	}
	var startLine, startSide any
	if c.StartLine != 0 {
		startLine, startSide = c.StartLine, string(c.StartSideOrDefault())
	}
	// The merge base its original diff is against: the pull request's now,
	// which a later base change (card 132) or a merge of the base into the
	// head moves.
	return execOne(ctx, tx, `INSERT INTO review_threads (id, pull_id, path, subject_type, side, line, start_line, start_side, original_commit_sha, original_merge_base_sha, current_line, current_start_line)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT merge_base_sha FROM pulls WHERE id = ?), ?, ?)`,
		id, pull, c.Path, string(c.SubjectOrDefault()), side, line, startLine, startSide, commit, pull, line, startLine)
}

func applyReviewDismissed(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReviewDismissed) error {
	by, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE reviews SET dismissed = 1, dismissal_message = ?, dismissed_by_id = ?, dismissed_at = ? WHERE id = ?`,
		p.Message, by, ts(w), p.Review)
}

func applyThreadResolved(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReviewThreadResolved) error {
	by, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE review_threads SET is_resolved = 1, resolved_by_id = ? WHERE id = ?`, by, p.Thread)
}

func applyThreadUnresolved(ctx context.Context, tx statedb.Tx, _ write.Write, p prdomain.ReviewThreadUnresolved) error {
	return execOne(ctx, tx, `UPDATE review_threads SET is_resolved = 0, resolved_by_id = NULL WHERE id = ?`, p.Thread)
}

// applyReviewCommentEdited changes the body; the comment's updated_at is
// its bump rule's.
func applyReviewCommentEdited(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReviewCommentEdited) error {
	editor, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE review_comments SET body = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`, p.Body, ts(w), editor, p.Comment); err != nil {
		return err
	}
	return recordEditOf(ctx, tx, w, editOfReviewComment, p.Comment)
}

// applyReviewEdited changes a review's body; its updated_at is its bump rule's.
func applyReviewEdited(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReviewEdited) error {
	editor, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE reviews SET body = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`, p.Body, ts(w), editor, p.Review); err != nil {
		return err
	}
	return recordEditOf(ctx, tx, w, editOfReview, p.Review)
}

// applyReviewCommentDeleted removes the comment and its reactions, the
// thread if it was the last comment, and the review if that leaves it empty
// (a comment-only review with no body and no comments: a deleted reply's).
func applyReviewCommentDeleted(ctx context.Context, tx statedb.Tx, _ write.Write, p prdomain.ReviewCommentDeleted) error {
	thread, err := one[int64](ctx, tx, `SELECT thread_id FROM review_comments WHERE id = ?`, p.Comment)
	if err != nil {
		return err
	}
	review, err := one[int64](ctx, tx, `SELECT review_id FROM review_comments WHERE id = ?`, p.Comment)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM reactions WHERE subject = 'review_comment' AND subject_id = ?`, p.Comment); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `DELETE FROM review_comments WHERE id = ?`, p.Comment); err != nil {
		return err
	}
	var left int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM review_comments WHERE thread_id = ?`, thread).Scan(&left); err != nil {
		return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
	}
	if left == 0 {
		if err := execOne(ctx, tx, `DELETE FROM review_threads WHERE id = ?`, thread); err != nil {
			return err
		}
	}
	return deleteEmptiedReview(ctx, tx, review)
}

// deleteEmptiedReview deletes a review left with nothing: comment-only, no
// body, no comments. GitHub does (observed 2026-11-29, a deleted reply's
// review gone from REST and GraphQL).
func deleteEmptiedReview(ctx context.Context, tx statedb.Tx, review int64) error {
	var empty bool
	err := tx.QueryRowContext(ctx, `SELECT state = 'commented' AND coalesce(body, '') = ''
		AND NOT EXISTS (SELECT 1 FROM review_comments WHERE review_id = reviews.id) FROM reviews WHERE id = ?`, review).Scan(&empty)
	if err != nil {
		return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
	}
	if !empty {
		return nil
	}
	if err := exec(ctx, tx, `DELETE FROM reactions WHERE subject = 'review' AND subject_id = ?`, review); err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM reviews WHERE id = ?`, review)
}

func applyReactionAdded(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReactionAdded) error {
	issue, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO reactions (id, issue_id, subject, subject_id, user_id, content, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		w.Seq, issue, string(p.Subject), p.ID, user, string(p.Content), ts(w))
}

func applyReactionRemoved(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.ReactionRemoved) error {
	issue, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM reactions WHERE issue_id = ? AND subject = ? AND subject_id = ? AND user_id = ? AND content = ?`,
		issue, string(p.Subject), p.ID, user, string(p.Content))
}
