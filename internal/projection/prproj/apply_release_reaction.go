package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 356: reactions to a release (docs/domain-releases.md#reactions), which
// go with it. The readers of every reaction read them (reactedTo).

// releaseReactionFeature is card 356's.
func releaseReactionFeature() feature {
	const why = "domain-releases.md reactions: a reaction moves nothing, on any subject"
	return feature{
		Name: "release reactions",
		Tables: []string{`CREATE TABLE release_reactions (
		-- id is the sequence of the release_reaction_added
		id INTEGER PRIMARY KEY,
		release_id INTEGER NOT NULL REFERENCES releases (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		content TEXT NOT NULL,
		created_at TEXT NOT NULL,
		UNIQUE (release_id, user_id, content)
	) STRICT`},
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeReleaseReactionAdded: projection.Checked(func(db projection.DB, ev eventlog.Event, p prdomain.ReleaseReactionAdded) error {
				return checkReleaseReaction(db, ev, p.Repo, p.Release, p.Content, true)
			}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ReleaseReactionAdded) error {
				user, err := actorIDOf(ctx, tx, ev.Actor)
				if err != nil {
					return err
				}
				return execOne(ctx, tx, `INSERT INTO release_reactions (id, release_id, user_id, content, created_at) VALUES (?, ?, ?, ?, ?)`,
					ev.Seq, p.Release, user, string(p.Content), ts(ev))
			}),
			prdomain.TypeReleaseReactionRemoved: projection.Checked(func(db projection.DB, ev eventlog.Event, p prdomain.ReleaseReactionRemoved) error {
				return checkReleaseReaction(db, ev, p.Repo, p.Release, p.Content, false)
			}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ReleaseReactionRemoved) error {
				user, err := actorIDOf(ctx, tx, ev.Actor)
				if err != nil {
					return err
				}
				return execOne(ctx, tx, `DELETE FROM release_reactions WHERE release_id = ? AND user_id = ? AND content = ?`, p.Release, user, string(p.Content))
			}),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeReleaseReactionAdded:   none(projection.Believed, why),
			prdomain.TypeReleaseReactionRemoved: none(projection.Believed, why),
		},
	}
}

// releaseRepo is the repository of a release, as an IssueRef that names no
// issue: ErrNotFound if the release isn't there, the viewer can't read its
// repository, or it is a draft and they can't push.
func (e *env) releaseRepo(ctx context.Context, id int64) (IssueRef, error) {
	type row struct {
		repo  int64
		draft bool
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.repo, &x.draft))
	}, `SELECT repo_id, draft FROM releases WHERE id = ?`, id)
	if err != nil {
		return IssueRef{}, err
	}
	if len(rows) == 0 {
		return IssueRef{}, fmt.Errorf("%w: release %d", ErrNotFound, id)
	}
	repo, err := e.repo(ctx, rows[0].repo)
	if err != nil {
		return IssueRef{}, err
	}
	if rows[0].draft && !repo.Permission.AtLeast(orgdomain.Write) {
		return IssueRef{}, fmt.Errorf("%w: release %d", ErrNotFound, id)
	}
	return IssueRef{RepoID: repo.ID, Repo: repo.FullName()}, nil
}

// releaseReaction is ReactionByID for a reaction to a release.
func (e *env) releaseReaction(ctx context.Context, id int64) (Reaction, error) {
	type row struct {
		release, user    int64
		content, created string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.release, &x.user, &x.content, &x.created))
	}, `SELECT release_id, user_id, content, created_at FROM release_reactions WHERE id = ?`, id)
	if err != nil {
		return Reaction{}, err
	}
	if len(rows) == 0 {
		return Reaction{}, fmt.Errorf("%w: reaction %d", ErrNotFound, id)
	}
	x := rows[0]
	ref, err := e.releaseRepo(ctx, x.release)
	if err != nil {
		return Reaction{}, err
	}
	rc := Reaction{IssueRef: ref, ID: id, Subject: prdomain.OnRelease, SubjectID: x.release, Content: prdomain.Content(x.content)}
	if rc.User, err = e.account(ctx, x.user); err != nil {
		return Reaction{}, err
	}
	rc.CreatedAt, err = parseTime(x.created, "created_at", id)
	return rc, err
}
