package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 354: commit comments (docs/domain-git.md#commit-comments). A row is a
// comment on a commit of a repository, as a whole.

func commitCommentTables() []string {
	return []string{
		`CREATE TABLE commit_comments (
		-- id is the sequence of the commit_comment_posted
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		author_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		body TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		-- the last edit, NULL if never edited
		last_edited_at TEXT,
		editor_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION
	) STRICT`,
		`CREATE INDEX commit_comments_by_commit ON commit_comments (repo_id, sha, id)`,
		// Card 355: the reactions to one, which go with it.
		`CREATE TABLE commit_comment_reactions (
		-- id is the sequence of the commit_comment_reaction_added
		id INTEGER PRIMARY KEY,
		comment_id INTEGER NOT NULL REFERENCES commit_comments (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		content TEXT NOT NULL,
		created_at TEXT NOT NULL,
		UNIQUE (comment_id, user_id, content)
	) STRICT`,
	}
}

// commitCommentFeature is card 354's: commit comments.
func commitCommentFeature() feature {
	return feature{
		Name:   "commit comments",
		Tables: commitCommentTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeCommitCommentPosted:  projection.Checked(checkCommitCommentPosted, applyCommitCommentPosted),
			prdomain.TypeCommitCommentEdited:  projection.Checked(checkCommitCommentEdited, applyCommitCommentEdited),
			prdomain.TypeCommitCommentDeleted: projection.Checked(checkCommitCommentDeleted, applyCommitCommentDeleted),
			prdomain.TypeCommitCommentReactionAdded: projection.Checked(func(db projection.DB, ev eventlog.Event, p prdomain.CommitCommentReactionAdded) error {
				return checkCommitCommentReaction(db, ev, p.Repo, p.Comment, p.Content, true)
			}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CommitCommentReactionAdded) error {
				user, err := actorIDOf(ctx, tx, ev.Actor)
				if err != nil {
					return err
				}
				return execOne(ctx, tx, `INSERT INTO commit_comment_reactions (id, comment_id, user_id, content, created_at) VALUES (?, ?, ?, ?, ?)`,
					ev.Seq, p.Comment, user, string(p.Content), ts(ev))
			}),
			prdomain.TypeCommitCommentReactionRemoved: projection.Checked(func(db projection.DB, ev eventlog.Event, p prdomain.CommitCommentReactionRemoved) error {
				return checkCommitCommentReaction(db, ev, p.Repo, p.Comment, p.Content, false)
			}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CommitCommentReactionRemoved) error {
				user, err := actorIDOf(ctx, tx, ev.Actor)
				if err != nil {
					return err
				}
				return execOne(ctx, tx, `DELETE FROM commit_comment_reactions WHERE comment_id = ? AND user_id = ? AND content = ?`, p.Comment, user, string(p.Content))
			}),
		},
		Bumps: commitCommentBumpRules(),
	}
}

// commitCommentBumpRules: a commit comment is the commit's, on no issue or
// pull request, and moves none (believed); an edit moves the comment's own
// updated_at, which its handler sets.
func commitCommentBumpRules() map[eventlog.Type]rule {
	const why = "domain-git.md commit comments: a commit comment is on a commit, not on a pull request"
	return map[eventlog.Type]rule{
		prdomain.TypeCommitCommentPosted:  none(projection.Believed, why),
		prdomain.TypeCommitCommentEdited:  none(projection.Believed, why),
		prdomain.TypeCommitCommentDeleted: none(projection.Believed, why),
		// A reaction moves nothing, on any subject (captured for an issue's; believed here).
		prdomain.TypeCommitCommentReactionAdded:   none(projection.Believed, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own"),
		prdomain.TypeCommitCommentReactionRemoved: none(projection.Believed, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own"),
	}
}

func checkCommitCommentPosted(db projection.DB, ev eventlog.Event, p prdomain.CommitCommentPosted) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Read)
	switch {
	case err != nil:
		return err
	case p.Body == "":
		return errNoCommentBody
	case !db.Has(`SELECT 1 FROM git_commits WHERE repo_id = ? AND sha = ?`, a.ID, p.SHA):
		return fmt.Errorf("%w: commit %s in %s (a commit's full SHA)", eventlog.ErrReference, p.SHA, p.Repo)
	}
	return nil
}

var errNoCommentBody = fmt.Errorf("%w: a commit comment with no body", eventlog.ErrInvalid)

// commitCommentAccess is repoAccess for a write to a commit comment that is
// there: its author passes, and anyone else with at least need (believed, as
// an issue comment's rules: an admin edits another's, write deletes it).
func commitCommentAccess(db projection.DB, ev eventlog.Event, repo string, id int64, need orgdomain.Permission) error {
	a, err := repoAccess(db, ev, repo, orgdomain.Read)
	if err != nil {
		return err
	}
	var author int64
	if !db.Get(`SELECT author_id FROM commit_comments WHERE repo_id = ? AND id = ?`, []any{a.ID, id}, &author) {
		return fmt.Errorf("%w: commit comment %d in %s", eventlog.ErrReference, id, repo)
	}
	if author != a.By.ID && !a.Role.AtLeast(need) {
		return fmt.Errorf("%w: %q didn't write commit comment %d and has less than %s", eventlog.ErrNotAllowed, ev.Actor, id, need)
	}
	return nil
}

func checkCommitCommentEdited(db projection.DB, ev eventlog.Event, p prdomain.CommitCommentEdited) error {
	if err := commitCommentAccess(db, ev, p.Repo, p.Comment, orgdomain.Admin); err != nil {
		return err
	}
	if p.Body == "" {
		return errNoCommentBody
	}
	return nil
}

func checkCommitCommentDeleted(db projection.DB, ev eventlog.Event, p prdomain.CommitCommentDeleted) error {
	return commitCommentAccess(db, ev, p.Repo, p.Comment, orgdomain.Write)
}

// checkCommitCommentReaction refuses a reaction to a commit comment that the actor adds a second
// time, or that they take back and never made.
func checkCommitCommentReaction(db projection.DB, ev eventlog.Event, repo string, id int64, content prdomain.Content, adds bool) error {
	a, err := repoAccess(db, ev, repo, orgdomain.Read)
	switch {
	case err != nil:
		return err
	case !content.Valid():
		return fmt.Errorf("%w: reaction %q (want +1, -1, laugh, hooray, confused, heart, rocket or eyes)", eventlog.ErrInvalid, content)
	case !db.Has(`SELECT 1 FROM commit_comments WHERE repo_id = ? AND id = ?`, a.ID, id):
		return fmt.Errorf("%w: commit comment %d in %s", eventlog.ErrReference, id, repo)
	}
	return reactsOnce(ev, content, adds, db.Has(`SELECT 1 FROM commit_comment_reactions WHERE comment_id = ? AND user_id = ? AND content = ?`, id, a.By.ID, string(content)))
}

// reactsOnce refuses a reaction added by someone who has it, or taken back by someone who hasn't.
func reactsOnce(ev eventlog.Event, content prdomain.Content, adds, has bool) error {
	switch {
	case adds && has:
		return fmt.Errorf("%w: %q already reacted %s", eventlog.ErrExists, ev.Actor, content)
	case !adds && !has:
		return fmt.Errorf("%w: %q has no %s reaction there", eventlog.ErrReference, ev.Actor, content)
	}
	return nil
}

func applyCommitCommentPosted(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CommitCommentPosted) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	author, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO commit_comments (id, repo_id, sha, author_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ev.Seq, repo, p.SHA, author, p.Body, ts(ev), ts(ev))
}

func applyCommitCommentEdited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CommitCommentEdited) error {
	editor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE commit_comments SET body = ?, updated_at = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`,
		p.Body, ts(ev), ts(ev), editor, p.Comment)
}

func applyCommitCommentDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.CommitCommentDeleted) error {
	return execOne(ctx, tx, `DELETE FROM commit_comments WHERE id = ?`, p.Comment)
}

// CommitComment is a comment on a commit: GraphQL's CommitComment, REST's
// commit-comment.
type CommitComment struct {
	ID     int64
	RepoID int64
	// Repo is the repository's full name.
	Repo                 string
	SHA                  string
	Author               orgproj.Account
	AuthorAssociation    Association
	Body                 string
	CreatedAt, UpdatedAt time.Time
	// LastEditedAt is the last edit's time, nil if never edited, and Editor
	// who made it.
	LastEditedAt *time.Time
	Editor       *orgproj.Account
}

// NodeID is the comment's node ID (ids.CommitComment).
func (c CommitComment) NodeID() string { return ids.NodeInRepo(ids.CommitComment, c.RepoID, c.ID) }

// CommitComments lists the commit comments of a repository the viewer can
// see, on one commit or, with no sha, on all of them, by ID (documented:
// "Comments are ordered by ascending ID").
func (r *Reader) CommitComments(ctx context.Context, v Viewer, repoID int64, sha string, page projection.PageArgs) (projection.Paged[CommitComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[CommitComment]{}, err
	}
	conds, args := []string{`c.repo_id = ?`}, []any{repoID}
	if sha != "" {
		conds, args = append(conds, `c.sha = ?`), append(args, sha)
	}
	return e.commitComments(ctx, repoID, conds, args, page)
}

// CommitCommentByID returns one commit comment by database ID, or
// ErrNotFound: for one that isn't there, and one of a repository the viewer
// can't see.
func (r *Reader) CommitCommentByID(ctx context.Context, v Viewer, id int64) (CommitComment, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return CommitComment{}, err
	}
	repos, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var n int64
		return n, scanErr(rows.Scan(&n))
	}, `SELECT repo_id FROM commit_comments WHERE id = ?`, id)
	if err != nil {
		return CommitComment{}, err
	}
	if len(repos) == 0 {
		return CommitComment{}, fmt.Errorf("%w: commit comment %d", ErrNotFound, id)
	}
	page, err := e.commitComments(ctx, repos[0], []string{`c.id = ?`}, []any{id}, projection.PageArgs{Size: 1})
	if err != nil {
		return CommitComment{}, err
	}
	if len(page.Items) != 1 {
		return CommitComment{}, fmt.Errorf("%w: commit comment %d is in repository %d but wasn't found there", ErrInconsistent, id, repos[0])
	}
	return page.Items[0], nil
}

func (e *env) commitComments(ctx context.Context, repoID int64, conds []string, args []any, page projection.PageArgs) (projection.Paged[CommitComment], error) {
	repo, err := e.repo(ctx, repoID)
	if err != nil {
		return projection.Paged[CommitComment]{}, err
	}
	type row struct {
		c                CommitComment
		author           int64
		created, updated string
		edited           sql.NullString
		editor           sql.NullInt64
	}
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[row]{
		Select: `c.id, c.sha, c.author_id, c.body, c.created_at, c.updated_at, c.last_edited_at, c.editor_id`,
		From:   `FROM commit_comments c`, Where: conds, Args: args, ID: `c.id`, Page: page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			x := row{c: CommitComment{RepoID: repoID, Repo: repo.FullName()}}
			return x, scanErr(scan(&x.c.ID, &x.c.SHA, &x.author, &x.c.Body, &x.created, &x.updated, &x.edited, &x.editor))
		},
	})
	if err != nil {
		return projection.Paged[CommitComment]{}, fmt.Errorf("list commit comments: %w", err)
	}
	assoc, err := e.associations(ctx, repoID, authorsOf(paged.Items, func(x row) int64 { return x.author }))
	if err != nil {
		return projection.Paged[CommitComment]{}, err
	}
	return mapPaged(paged, func(x row) (CommitComment, error) {
		c := x.c
		var err error
		if c.Author, err = e.account(ctx, x.author); err != nil {
			return CommitComment{}, err
		}
		c.AuthorAssociation = assoc[x.author]
		if c.CreatedAt, c.UpdatedAt, c.LastEditedAt, err = commentTimes(x.created, x.updated, x.edited, c.ID); err != nil {
			return CommitComment{}, err
		}
		if x.editor.Valid {
			a, err := e.account(ctx, x.editor.Int64)
			if err != nil {
				return CommitComment{}, err
			}
			c.Editor = &a
		}
		return c, nil
	})
}

// reacted is where the reactions to one thing are kept, for the readers that
// list, count and find them (Reactions, ReactionGroups, ViewerReacted): an
// issue's, or with prdomain.OnCommitComment a commit comment's (card 355).
type reacted struct {
	// ref is the issue the thing is on; for a commit comment, which is on
	// none, only its repository.
	ref   IssueRef
	table string
	cols  []string
	args  []any
}

// where are the conditions that select the thing's reactions, each column
// with the prefix.
func (on reacted) where(prefix string) []string {
	out := make([]string, len(on.cols))
	for i, c := range on.cols {
		out[i] = prefix + c + ` = ?`
	}
	return out
}

// reactedTo finds the thing as the viewer sees it: ErrNotFound for an issue,
// or a commit comment's repository, that they can't read.
func (e *env) reactedTo(ctx context.Context, issueID int64, subject prdomain.Subject, subjectID int64) (reacted, error) {
	if subject != prdomain.OnCommitComment && subject != prdomain.OnRelease {
		ref, err := e.requireIssue(ctx, issueID)
		return reacted{ref: ref, table: `reactions`, cols: []string{`issue_id`, `subject`, `subject_id`}, args: []any{issueID, string(subject), subjectID}}, err
	}
	if subject == prdomain.OnRelease { // card 356
		ref, err := e.releaseRepo(ctx, subjectID)
		return reacted{ref: ref, table: `release_reactions`, cols: []string{`release_id`}, args: []any{subjectID}}, err
	}
	ref, err := e.commitCommentRepo(ctx, subjectID)
	return reacted{ref: ref, table: `commit_comment_reactions`, cols: []string{`comment_id`}, args: []any{subjectID}}, err
}

// commitCommentRepo is the repository of a commit comment, as an IssueRef
// that names no issue: ErrNotFound if the comment isn't there or the viewer
// can't read its repository.
func (e *env) commitCommentRepo(ctx context.Context, id int64) (IssueRef, error) {
	repos, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var n int64
		return n, scanErr(rows.Scan(&n))
	}, `SELECT repo_id FROM commit_comments WHERE id = ?`, id)
	if err != nil {
		return IssueRef{}, err
	}
	if len(repos) == 0 {
		return IssueRef{}, fmt.Errorf("%w: commit comment %d", ErrNotFound, id)
	}
	repo, err := e.repo(ctx, repos[0])
	if err != nil {
		return IssueRef{}, err
	}
	return IssueRef{RepoID: repo.ID, Repo: repo.FullName()}, nil
}

// commitCommentReaction is ReactionByID for a reaction to a commit comment.
func (e *env) commitCommentReaction(ctx context.Context, id int64) (Reaction, error) {
	type row struct {
		comment, user    int64
		content, created string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.comment, &x.user, &x.content, &x.created))
	}, `SELECT comment_id, user_id, content, created_at FROM commit_comment_reactions WHERE id = ?`, id)
	if err != nil {
		return Reaction{}, err
	}
	if len(rows) == 0 {
		return e.releaseReaction(ctx, id)
	}
	x := rows[0]
	ref, err := e.commitCommentRepo(ctx, x.comment)
	if err != nil {
		return Reaction{}, err
	}
	rc := Reaction{IssueRef: ref, ID: id, Subject: prdomain.OnCommitComment, SubjectID: x.comment, Content: prdomain.Content(x.content)}
	if rc.User, err = e.account(ctx, x.user); err != nil {
		return Reaction{}, err
	}
	rc.CreatedAt, err = parseTime(x.created, "created_at", id)
	return rc, err
}
