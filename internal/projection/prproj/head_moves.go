package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 179: what a base branch's rule asks of a pull request's reviews beyond
// their number (docs/domain-branch-protection.md#what-a-rule-does-to-a-merge):
// an approval of the last push by someone who didn't make it, and one by an
// owner of each owned file. The domain's index keeps the same (prdomain's
// heads.go and decide.go), and prdomain.Decide judges both.

// reviewAskFeature is what the pull_git system keeps of who pushed what, and
// what the reviews system keeps beside review_decision.
func reviewAskFeature() feature {
	return feature{Name: "review asks", Tables: []string{
		// The event that last moved or made the branch, and its actor, NULL for
		// a branch that came with its repository.
		`ALTER TABLE git_branches ADD COLUMN moved_seq INTEGER`,
		`ALTER TABLE git_branches ADD COLUMN moved_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION`,
		// The commits each pull request has spanned while open, by the event
		// that brought it there (prdomain.HeadMove). same_diff says its changes
		// are those of the one before (prdomain.SameDiff).
		`CREATE TABLE pull_moves (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		pos INTEGER NOT NULL,
		seq INTEGER NOT NULL,
		pushed_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		head_sha TEXT NOT NULL,
		merge_base_sha TEXT NOT NULL,
		same_diff INTEGER NOT NULL,
		PRIMARY KEY (pull_id, pos)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX pull_moves_by_write ON pull_moves (seq)`,
		// Whether the base's rule asks for an approval, and what a decision
		// that isn't known turns on (prdomain.Unknown), '' for one that is.
		`ALTER TABLE pulls ADD COLUMN review_asked INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE pulls ADD COLUMN review_unknown TEXT NOT NULL DEFAULT ''`,
	}}
}

// moveBranch is setBranch for a branch the event moves or makes.
func moveBranch(ctx context.Context, tx projection.Tx, ev eventlog.Event, repoID int64, name, sha string) error {
	if err := setBranch(ctx, tx, repoID, name, sha); err != nil {
		return err
	}
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE git_branches SET moved_seq = ?, moved_by_id = ? WHERE repo_id = ? AND name = ?`, ev.Seq, by, repoID, name)
}

// pullMove is a prdomain.HeadMove, and whether its changes are those of the one
// before.
type pullMove struct {
	prdomain.HeadMove

	same bool
}

// movesOf are a pull request's moves, oldest first.
func movesOf(ctx context.Context, q projection.Querier, pull int64) ([]pullMove, error) {
	return queryAll(ctx, q, func(r *sql.Rows) (pullMove, error) {
		var (
			m  pullMove
			by sql.NullInt64
		)
		err := r.Scan(&m.Seq, &by, &m.Head, &m.MergeBase, &m.same)
		if by.Valid {
			m.By = reviewerKey(by.Int64)
		}
		return m, scanErr(err)
	}, `SELECT seq, pushed_by_id, head_sha, merge_base_sha, same_diff FROM pull_moves WHERE pull_id = ? ORDER BY pos`, pull)
}

// recordMoves adds what the event did to the commits an open pull request
// spans, by prdomain.NextMoves.
func recordMoves(ctx context.Context, tx projection.Tx, ev eventlog.Event, pull int64, store *gitmodel.Store, mergeBase, head string) error {
	moves, err := movesOf(ctx, tx, pull)
	if err != nil {
		return err
	}
	var last prdomain.HeadMove
	if len(moves) > 0 {
		last = moves[len(moves)-1].HeadMove
	}
	pushed := prdomain.HeadMove{}
	var by sql.NullInt64
	switch err := tx.QueryRowContext(ctx, `SELECT coalesce(g.moved_seq, 0), g.moved_by_id
		FROM pulls p LEFT JOIN git_branches g ON g.repo_id = p.head_repo_id AND g.name = p.head_branch WHERE p.id = ?`, pull).Scan(&pushed.Seq, &by); {
	case err != nil:
		return fmt.Errorf("%w: who pushed the head: %w", projection.ErrDatabase, err)
	case by.Valid:
		pushed.By = reviewerKey(by.Int64)
	}
	_, reopened := ev.Payload.(prdomain.PRReopened)
	for i, m := range prdomain.NextMoves(last, head, mergeBase, pushed, ev.Seq, reopened) {
		pos := len(moves) + i
		same := pos > 0 && prdomain.SameDiff(store, last, m)
		if err := exec(ctx, tx, `INSERT INTO pull_moves (pull_id, pos, seq, pushed_by_id, head_sha, merge_base_sha, same_diff) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			pull, pos, m.Seq, null(m.By), m.Head, m.MergeBase, b2i(same)); err != nil {
			return err
		}
		last = m
	}
	return nil
}

// askedPull is a pull request and what its base's layers ask of its reviews.
type askedPull struct {
	id, repo, org        int64
	base                 string
	approvals            int
	codeOwners, lastPush bool
}

// ownersFiles are the CODEOWNERS files read in one tick, by branch.
type ownersFiles map[ownedBranch]ownersFile

type ownedBranch struct {
	repo int64
	name string
}

type ownersFile struct {
	owners *prdomain.CodeOwners
	err    error
}

func (f ownersFiles) of(ctx context.Context, q projection.Querier, b ownedBranch) ownersFile {
	got, ok := f[b]
	if !ok {
		got.owners, got.err = codeOwnersOf(ctx, q, b.repo, b.name)
		f[b] = got
	}
	return got
}

// asks is what the layers ask, as the domain's reviewAsks works it out.
func (p askedPull) asks(ctx context.Context, q projection.Querier, files ownersFiles) (prdomain.ReviewAsks, error) {
	out := prdomain.ReviewAsks{Approvals: p.approvals, LastPush: p.lastPush}
	if p.codeOwners {
		paths, err := changedPaths(ctx, q, p.id)
		if err != nil {
			return out, err
		}
		f := files.of(ctx, q, ownedBranch{p.repo, p.base})
		if out.Owned, err = prdomain.OwnedFiles(f.owners, f.err, paths); err != nil {
			return out, fmt.Errorf("%w: %w", projection.ErrFault, err)
		}
	}
	if p.lastPush {
		moves, err := movesOf(ctx, q, p.id)
		if err != nil {
			return out, err
		}
		heads, same := make([]prdomain.HeadMove, len(moves)), map[prdomain.HeadMove]bool{}
		for i, m := range moves {
			heads[i], same[m.HeadMove] = m.HeadMove, m.same
		}
		out.Pushes = prdomain.LastPushes(heads, func(_, now prdomain.HeadMove) bool { return same[now] })
	}
	return out, nil
}
