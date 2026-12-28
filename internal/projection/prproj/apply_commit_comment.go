package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
	}
}

// commitCommentFeature is card 354's: commit comments.
func commitCommentFeature() feature {
	return feature{
		Name:   "commit comments",
		Tables: commitCommentTables(),
		Handlers: map[eventlog.Type]handler{
			prdomain.TypeCommitCommentPosted:  handle(applyCommitCommentPosted),
			prdomain.TypeCommitCommentEdited:  handle(applyCommitCommentEdited),
			prdomain.TypeCommitCommentDeleted: handle(applyCommitCommentDeleted),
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
	}
}

func applyCommitCommentPosted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.CommitCommentPosted) error {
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

func applyCommitCommentEdited(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.CommitCommentEdited) error {
	editor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE commit_comments SET body = ?, updated_at = ?, last_edited_at = ?, editor_id = ? WHERE id = ?`,
		p.Body, ts(ev), ts(ev), editor, p.Comment)
}

func applyCommitCommentDeleted(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.CommitCommentDeleted) error {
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
