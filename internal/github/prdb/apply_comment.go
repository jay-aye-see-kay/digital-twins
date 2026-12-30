package prdb

import (
	"database/sql"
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
		tables: slices.Concat(conversationTables(), reviewTables(), reactionTables()),
		// commentBumpRules are the rules for comments, reviews, threads and
		// reactions.
		writes: []change{
			{statedb.Checked(checkIssueCommentPosted, applyIssueCommentPosted), pull(false, "issue_comment_posted, on an open, closed or merged pull request")},
			{statedb.Checked(checkIssueCommentEdited, applyIssueCommentEdited), rule{
				Bumps: "the pull request and the comment", Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: issue_comment_edited; the comment's own is its last edit",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.IssueCommentEdited) []bump {
					return []bump{pullBump(p.Repo, p.Number), {query: bumpIssueComment, args: []any{p.Comment}}}
				}),
			}},
			{statedb.Checked(checkIssueCommentDeleted, applyIssueCommentDeleted), pull(false, "issue_comment_deleted")},
			{statedb.Checked(checkReviewSubmitted, applyReviewSubmitted), pull(true, "review_submitted, any state, and a reply in a thread")},
			{statedb.Checked(checkReviewStarted, applyReviewStarted), none(statedb.Captured, "domain-pull-requests.md updatedAt: review_started (a pending review, 12 s)")},
			{statedb.Checked(checkReviewDeleted, applyReviewDeleted), none(statedb.Captured, "domain-pull-requests.md updatedAt: review_deleted (a pending review, 13 s)")},
			// Card 122b. Believed: a comment added to a pending review bumps
			// nothing, as starting one doesn't (captured); no capture adds one.
			{statedb.Checked(checkReviewCommentDrafted, applyReviewCommentDrafted), none(statedb.Believed, "domain-pull-requests.md updatedAt: review_comment_drafted (believed, as review_started)")},
			{statedb.Checked(checkReviewDismissed, applyReviewDismissed), rule{
				Bumps: "the pull request (delayed) and the review", Delayed: true, Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: review_dismissed; the review's updatedAt becomes the dismissal's time",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.ReviewDismissed) []bump {
					return []bump{pullBump(p.Repo, p.Number), {query: bumpReview, args: []any{p.Review}}}
				}),
			}},
			{statedb.Checked(checkReviewEdited, applyReviewEdited), rule{
				Bumps: "the pull request (delayed) and the review", Delayed: true, Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: review_edited (03:52:04, read at 03:52:10: the review's updatedAt was the edit's; the pull request's moved to it by 03:52:17)",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.ReviewEdited) []bump {
					return []bump{pullBump(p.Repo, p.Number), {query: bumpReview, args: []any{p.Review}}}
				}),
			}},
			{statedb.Checked(checkThreadResolved, applyThreadResolved), none(statedb.Captured, "domain-pull-requests.md updatedAt: review_thread_resolved (30 s)")},
			{statedb.Checked(checkThreadUnresolved, applyThreadUnresolved), none(statedb.Captured, "domain-pull-requests.md updatedAt: review_thread_unresolved (14 s)")},
			{statedb.Checked(checkReviewCommentEdited, applyReviewCommentEdited), rule{
				Bumps: "the comment, not the pull request", Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: review_comment_edited (no bump, 30 s); the comment's own is its last edit",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.ReviewCommentEdited) []bump {
					return []bump{{query: bumpReviewComment, args: []any{p.Comment}}}
				}),
			}},
			{statedb.Checked(checkReviewCommentDeleted, applyReviewCommentDeleted), pull(true, "review_comment_deleted")},
			{statedb.Checked(checkReactionAdded, applyReactionAdded), none(statedb.Captured, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own")},
			{statedb.Checked(checkReactionRemoved, applyReactionRemoved), none(statedb.Captured, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own")},
		},
	}
}

func applyIssueCommentPosted(tx statedb.Tx, w write.Write, p prdomain.IssueCommentPosted) {
	issue := issueIDOf(tx, p.Repo, p.Number)
	author := actorIDOf(tx, w.Actor)
	tx.Exec(`INSERT INTO issue_comments (id, issue_id, author_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		w.Seq, issue, author, p.Body, ts(w), ts(w))
	subscribeCause(tx, w, issue, author)
}

// applyIssueCommentEdited changes the body; the comment's updated_at is
// its bump rule's.
func applyIssueCommentEdited(tx statedb.Tx, w write.Write, p prdomain.IssueCommentEdited) {
	editor := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE issue_comments SET body = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`, p.Body, ts(w), editor, p.Comment)
	recordEdit(tx, w, nil, p.Comment)
}

func applyIssueCommentDeleted(tx statedb.Tx, _ write.Write, p prdomain.IssueCommentDeleted) {
	tx.ExecAll(`DELETE FROM reactions WHERE subject = 'issue_comment' AND subject_id = ?`, p.Comment)
	tx.Exec(`DELETE FROM issue_comments WHERE id = ?`, p.Comment)
}

// applyReviewSubmitted makes the review, and for each comment either a new
// thread (whose ID is the comment's) or a reply in the thread of the comment
// it answers, on the head the pull request has now, and ends the reviewer's
// own review request (endOwnReviewRequest). A pending review's
// submission gives it its state, its body if one is given, and its submission
// time, which its comments take as their updated and published times while
// keeping their creation (captured 2026-12-02, review-extras).
func applyReviewSubmitted(tx statedb.Tx, w write.Write, p prdomain.ReviewSubmitted) {
	endOwnReviewRequest(tx, w, p.Repo, p.Number)
	subscribeLogin(tx, w, p.Repo, p.Number, w.Actor)
	if p.Review != 0 {
		tx.Exec(`UPDATE reviews SET state = ?, body = coalesce(?, body), submitted_at = ?, submitted_seq = ?, updated_at = ? WHERE id = ?`,
			string(p.State), null(p.Body), ts(w), w.Seq, ts(w), p.Review)
		tx.ExecAll(`UPDATE review_comments SET updated_at = ?, published_at = ? WHERE review_id = ?`, ts(w), ts(w), p.Review)
		return
	}
	insertReview(tx, w, p.Repo, p.Number, string(p.State), p.Body, p.Commit, p.Comments)
}

// endOwnReviewRequest removes the submitting reviewer's review request, if
// any: "Once a requested reviewer submits a review, they are no longer
// considered a requested reviewer" (the description of GET
// .../requested_reviewers; believed). A team's request is runOnBehalf's.
func endOwnReviewRequest(tx statedb.Tx, w write.Write, repo string, number int) {
	pull := pullIDOf(tx, repo, number)
	user := actorIDOf(tx, w.Actor)
	tx.ExecAll(`DELETE FROM pull_review_requests WHERE pull_id = ? AND user_id = ?`, pull, user)
}

// applyReviewStarted makes a pending review and its comments, as
// applyReviewSubmitted does a submitted one, with no submission time.
func applyReviewStarted(tx statedb.Tx, w write.Write, p prdomain.ReviewStarted) {
	insertReview(tx, w, p.Repo, p.Number, pendingState, p.Body, p.Commit, p.Comments)
}

// applyReviewCommentDrafted adds one pending comment to the actor's pending
// review, on the commit it names or the head the pull request has now (card
// 122b, 134b): created now,
// published when the review is submitted (applyReviewSubmitted publishes
// every comment of the review).
func applyReviewCommentDrafted(tx statedb.Tx, w write.Write, p prdomain.ReviewCommentDrafted) {
	pull := pullIDOf(tx, p.Repo, p.Number)
	author := actorIDOf(tx, w.Actor)
	head := statedb.One[string](tx.DB, `SELECT head_sha FROM pulls WHERE id = ?`, pull)
	insertComments(tx, w, reviewRow{id: p.Review, pull: pull, author: author, head: head, commit: orHead(p.Commit, head)}, []prdomain.InlineComment{p.Comment})
}

// pendingState is reviews.state for a review not yet submitted.
const pendingState = "pending"

// applyReviewDeleted removes a pending review, its comments and the threads
// they started (its comments' reactions too, though there can be none).
func applyReviewDeleted(tx statedb.Tx, _ write.Write, p prdomain.ReviewDeleted) {
	started := statedb.All(tx.DB, func(r *sql.Rows) (int64, error) {
		var id int64
		return id, r.Scan(&id)
	}, `SELECT id FROM review_comments WHERE review_id = ? AND reply_to_id IS NULL ORDER BY id`, p.Review)
	for _, q := range []string{
		`DELETE FROM reactions WHERE subject = 'review_comment' AND subject_id IN (SELECT id FROM review_comments WHERE review_id = ?)`,
		`DELETE FROM reactions WHERE subject = 'review' AND subject_id = ?`,
		`DELETE FROM review_comments WHERE review_id = ?`,
	} {
		tx.ExecAll(q, p.Review)
	}
	for _, id := range started {
		tx.Exec(`DELETE FROM review_threads WHERE id = ?`, id)
	}
	tx.Exec(`DELETE FROM reviews WHERE id = ? AND state = 'pending'`, p.Review)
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
func insertReview(tx statedb.Tx, w write.Write, repo string, number int, state, body, commit string, comments []prdomain.InlineComment) {
	pull := pullIDOf(tx, repo, number)
	author := actorIDOf(tx, w.Actor)
	head := statedb.One[string](tx.DB, `SELECT head_sha FROM pulls WHERE id = ?`, pull)
	var submitted, submittedSeq any = ts(w), w.Seq
	if state == pendingState {
		submitted, submittedSeq = nil, nil
	}
	tx.Exec(`INSERT INTO reviews (id, pull_id, author_id, state, body, commit_sha, created_at, submitted_at, submitted_seq, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.Seq, pull, author, state, null(body), orHead(commit, head), ts(w), submitted, submittedSeq, ts(w))
	insertComments(tx, w, reviewRow{id: w.Seq, pull: pull, author: author, head: head, commit: orHead(commit, head), submitted: submitted}, comments)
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
func insertComments(tx statedb.Tx, w write.Write, r reviewRow, comments []prdomain.InlineComment) {
	pull, head := r.pull, r.head
	if r.commit == "" {
		r.commit = head
	}
	for i, c := range comments {
		id := ids.Child(w.Seq, i+1)
		var thread int64
		var replyTo any
		if c.ReplyTo != 0 {
			thread = statedb.One[int64](tx.DB, `SELECT thread_id FROM review_comments WHERE id = ? AND pull_id = ?`, c.ReplyTo, pull)
			replyTo = thread
		} else {
			thread = id
			startThread(tx, id, r, c)
		}
		tx.Exec(`INSERT INTO review_comments (id, thread_id, pull_id, review_id, author_id, reply_to_id, body, commit_sha, created_at, updated_at, published_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, thread, pull, r.id, r.author, replyTo, c.Body, head, ts(w), ts(w), r.submitted)
	}
}

// startThread makes the thread comment c of review r starts, with id. On
// an earlier commit than the head (card 134b) it is placed at the head
// now, as a push places one (the threads system).
func startThread(tx statedb.Tx, id int64, r reviewRow, c prdomain.InlineComment) {
	insertThread(tx, id, r.pull, r.commit, c)
	if r.commit == r.head {
		return
	}
	refreshThreads(tx, `t.id = ?`, []any{id})
}

// fileThreadLine is the line GitHub reads for a file-level thread, and for its
// comment over REST: 1 (captured 2026-12-02, review-extras; GraphQL's comment
// reads null, which the read side says).
const fileThreadLine = 1

// insertThread makes the thread a comment starts, at its place in the diff
// of commit (the head, or an earlier commit, card 134b).
func insertThread(tx statedb.Tx, id, pull int64, commit string, c prdomain.InlineComment) {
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
	tx.Exec(`INSERT INTO review_threads (id, pull_id, path, subject_type, side, line, start_line, start_side, original_commit_sha, original_merge_base_sha, current_line, current_start_line)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT merge_base_sha FROM pulls WHERE id = ?), ?, ?)`,
		id, pull, c.Path, string(c.SubjectOrDefault()), side, line, startLine, startSide, commit, pull, line, startLine)
}

func applyReviewDismissed(tx statedb.Tx, w write.Write, p prdomain.ReviewDismissed) {
	by := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE reviews SET dismissed = 1, dismissal_message = ?, dismissed_by_id = ?, dismissed_at = ? WHERE id = ?`,
		p.Message, by, ts(w), p.Review)
}

func applyThreadResolved(tx statedb.Tx, w write.Write, p prdomain.ReviewThreadResolved) {
	by := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE review_threads SET is_resolved = 1, resolved_by_id = ? WHERE id = ?`, by, p.Thread)
}

func applyThreadUnresolved(tx statedb.Tx, _ write.Write, p prdomain.ReviewThreadUnresolved) {
	tx.Exec(`UPDATE review_threads SET is_resolved = 0, resolved_by_id = NULL WHERE id = ?`, p.Thread)
}

// applyReviewCommentEdited changes the body; the comment's updated_at is
// its bump rule's.
func applyReviewCommentEdited(tx statedb.Tx, w write.Write, p prdomain.ReviewCommentEdited) {
	editor := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE review_comments SET body = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`, p.Body, ts(w), editor, p.Comment)
	recordEditOf(tx, w, editOfReviewComment, p.Comment)
}

// applyReviewEdited changes a review's body; its updated_at is its bump rule's.
func applyReviewEdited(tx statedb.Tx, w write.Write, p prdomain.ReviewEdited) {
	editor := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE reviews SET body = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`, p.Body, ts(w), editor, p.Review)
	recordEditOf(tx, w, editOfReview, p.Review)
}

// applyReviewCommentDeleted removes the comment and its reactions, the
// thread if it was the last comment, and the review if that leaves it empty
// (a comment-only review with no body and no comments: a deleted reply's).
func applyReviewCommentDeleted(tx statedb.Tx, _ write.Write, p prdomain.ReviewCommentDeleted) {
	thread := statedb.One[int64](tx.DB, `SELECT thread_id FROM review_comments WHERE id = ?`, p.Comment)
	review := statedb.One[int64](tx.DB, `SELECT review_id FROM review_comments WHERE id = ?`, p.Comment)
	tx.ExecAll(`DELETE FROM reactions WHERE subject = 'review_comment' AND subject_id = ?`, p.Comment)
	tx.Exec(`DELETE FROM review_comments WHERE id = ?`, p.Comment)
	if !tx.Has(`SELECT 1 FROM review_comments WHERE thread_id = ?`, thread) {
		tx.Exec(`DELETE FROM review_threads WHERE id = ?`, thread)
	}
	deleteEmptiedReview(tx, review)
}

// deleteEmptiedReview deletes a review left with nothing: comment-only, no
// body, no comments. GitHub does (observed 2026-11-29, a deleted reply's
// review gone from REST and GraphQL).
func deleteEmptiedReview(tx statedb.Tx, review int64) {
	if !statedb.One[bool](tx.DB, `SELECT state = 'commented' AND coalesce(body, '') = ''
		AND NOT EXISTS (SELECT 1 FROM review_comments WHERE review_id = reviews.id) FROM reviews WHERE id = ?`, review) {
		return
	}
	tx.ExecAll(`DELETE FROM reactions WHERE subject = 'review' AND subject_id = ?`, review)
	tx.Exec(`DELETE FROM reviews WHERE id = ?`, review)
}

func applyReactionAdded(tx statedb.Tx, w write.Write, p prdomain.ReactionAdded) {
	issue := issueIDOf(tx, p.Repo, p.Number)
	user := actorIDOf(tx, w.Actor)
	tx.Exec(`INSERT INTO reactions (id, issue_id, subject, subject_id, user_id, content, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		w.Seq, issue, string(p.Subject), p.ID, user, string(p.Content), ts(w))
}

func applyReactionRemoved(tx statedb.Tx, w write.Write, p prdomain.ReactionRemoved) {
	issue := issueIDOf(tx, p.Repo, p.Number)
	user := actorIDOf(tx, w.Actor)
	tx.Exec(`DELETE FROM reactions WHERE issue_id = ? AND subject = ? AND subject_id = ? AND user_id = ? AND content = ?`,
		issue, string(p.Subject), p.ID, user, string(p.Content))
}
