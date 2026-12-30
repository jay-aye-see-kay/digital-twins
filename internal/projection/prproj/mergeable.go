package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
)

// mergeMove is why a pull request's test merge is made again, which decides
// how long mergeable reads null after it.
type mergeMove int

const (
	// moveOpened: opened, reopened, or given a new base (mergeable_delay).
	moveOpened mergeMove = iota
	// moveHead: its head branch moved, by a push or a merge into it
	// (mergeable_push_delay).
	moveHead
	// moveBase: its base branch moved (mergeable_push_delay).
	moveBase
)

// runMergeability is the mergeable system (cards 023 and 031). When an event
// changes what a pull request's test merge is made of, it makes the test merge
// again, as GitHub does in the background: head merged into the base branch's
// tip by git's three-way merge (gitmodel.Store.TestMergeCommit), which
// conflicts or makes a merge commit (test_merges, REST's merge_commit_sha,
// GraphQL's potentialMergeCommit). It runs in the tick; what GitHub's
// background job looks like is the read side's: mergeable reads null (UNKNOWN)
// until the event's time plus a consistency setting (docs/consistency.md).
//
// The causes, all captured (docs/domain-pull-requests.md "Mergeability"):
//
//   - opened or reopened: hidden for mergeable_delay (believed: a new base
//     the same);
//   - a push to its head branch: hidden for mergeable_push_delay from when
//     the push reaches it (the push lag, lag.go), a known conflict too
//     (merge-gate 124: UNKNOWN once, then the conflict again);
//   - a push to its base branch: the same (merge-gate 049 to 052 and 080 to
//     084: the old value, about a second of null, and the new test merge);
//   - a merge into its head or base branch: the same, at once (believed: no
//     capture reads a pull request whose branch a merge moved).
//
// While hidden, REST's merge_commit_sha is shown_merge_sha (captured): null
// after an open or a reopen (pr-bumps 376; believed for a new base), the test
// merge readable before after a head move (push-lag 039), the new one at once
// after a base move that merges cleanly (merge-gate 049 and 051: before the
// push reaches the pull request too), and the old one after a base move into
// a conflict (080 and 082). With a delay of 0 nothing is hidden at any time a
// read can be.
//
// movedAt is the one place a move's time is taken.
func runMergeability(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	moved, err := mergeMoves(ctx, tx, ev)
	if err != nil || len(moved) == 0 {
		return err
	}
	s, err := consistproj.Load(ctx, tx)
	if err != nil {
		return fmt.Errorf("mergeable: %w", err)
	}
	lag, err := pushLag(ctx, tx, ev)
	if err != nil {
		return err
	}
	stores := map[int64]*gitmodel.Store{}
	for _, m := range moved {
		store := stores[m.repoID]
		if store == nil {
			if store, err = loadStore(ctx, tx, m.repoID); err != nil {
				return err
			}
			stores[m.repoID] = store
		}
		delay := s.MergeableDelay
		if m.move != moveOpened {
			delay = s.MergeablePushDelay
		}
		if err := testMerge(ctx, tx, store, m, ev, lag, time.Duration(delay)*time.Second); err != nil {
			return err
		}
	}
	return nil
}

// movedAt is when the pull request sees the event's move: the event's time,
// plus the push lag for a push (lag.go).
func movedAt(ev eventlog.Event, lag time.Duration) time.Time { return ev.At.Add(lag) }

// movedPull is an open pull request whose test merge an event changed.
type movedPull struct {
	id, repoID int64
	move       mergeMove
}

// mergeMoves are the open pull requests whose test merge the event changes,
// and why.
func mergeMoves(ctx context.Context, tx projection.Tx, ev eventlog.Event) ([]movedPull, error) {
	var (
		repo, branch string
		number       int
		move         = moveOpened
	)
	switch p := ev.Payload.(type) {
	case prdomain.PROpened:
		return pullsWhere(ctx, tx, moveOpened, `id = ?`, ev.Seq)
	case prdomain.HeadRefDeleted:
		// The pull requests it retargeted, as a base change (card 133c).
		return pullsWhere(ctx, tx, moveOpened, retargetedWhere, ev.Seq)
	case prdomain.PRReopened:
		repo, number = p.Repo, p.Number
	case prdomain.PREdited:
		if p.Base == nil {
			return nil, nil
		}
		repo, number = p.Repo, p.Number
	case prdomain.BranchMove:
		var ok bool
		if repo, branch, ok = prdomain.MovedBranchOf(p); !ok {
			return nil, nil
		}
	case prdomain.MergeGroupMerged:
		repo, branch = p.Repo, p.Branch
	case prdomain.PRMerged:
		base, err := one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, p.Number, key(p.Repo))
		if err != nil {
			return nil, err
		}
		repo, branch = p.Repo, base
	default:
		return nil, nil
	}
	if branch == "" {
		return pullsWhere(ctx, tx, move, pullIsOpen+` AND number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, number, key(repo))
	}
	heads, err := pullsWhere(ctx, tx, moveHead, headPullsWhere, branch, key(repo))
	if err != nil {
		return nil, err
	}
	bases, err := pullsWhere(ctx, tx, moveBase, pullIsOpen+` AND base_branch = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, branch, key(repo))
	if err != nil {
		return nil, err
	}
	return append(heads, bases...), nil
}

func pullsWhere(ctx context.Context, tx projection.Tx, move mergeMove, where string, args ...any) ([]movedPull, error) {
	return queryAll(ctx, tx, func(r *sql.Rows) (movedPull, error) {
		x := movedPull{move: move}
		return x, scanErr(r.Scan(&x.id, &x.repoID))
	}, `SELECT id, repo_id FROM pulls WHERE `+where+` ORDER BY id`, args...)
}

// testMerge makes one pull request's test merge again at the time the event's
// move reaches it.
func testMerge(ctx context.Context, tx projection.Tx, store *gitmodel.Store, m movedPull, ev eventlog.Event, lag, delay time.Duration) error {
	at := movedAt(ev, lag)
	var (
		base, head, login        string
		frozenMB                 sql.NullString
		authorID                 int64
		testSHA, shown, hiddenTo sql.NullString
	)
	if err := tx.QueryRowContext(ctx, `SELECT p.base_branch, p.head_branch, p.frozen_merge_base_sha, i.author_id, a.login,
			p.test_merge_sha, p.shown_merge_sha, p.mergeable_hidden_until
		FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN actors a ON a.id = i.author_id WHERE p.id = ?`, m.id).Scan(
		&base, &head, &frozenMB, &authorID, &login, &testSHA, &shown, &hiddenTo); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	frozenHead, err := crossHead(ctx, tx, m.id)
	if err != nil {
		return err
	}
	tip, ok := store.Tip(base)
	headSHA, _, okHead := store.PullRange(base, head, frozenHead, frozenMB.String)
	if !ok || !okHead {
		return fmt.Errorf("%w: pull request %d has no head or base commit", projection.ErrFault, m.id)
	}
	c, conflicts, err := store.TestMergeCommit(tip.SHA, headSHA, prdomain.ActorIdentity(login, authorID), prdomain.GitHubIdentity(), at)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	now := projection.FormatTime(at)
	visible := !hiddenTo.Valid || hiddenTo.String <= now
	if visible {
		shown = testSHA // null for a conflict, or before the first test merge
	}
	switch {
	case m.move == moveOpened:
		shown = sql.NullString{} // captured: null after a reopen (pr-bumps 376)
	case m.move == moveBase && c != nil:
		shown = sql.NullString{String: c.SHA, Valid: true} // captured: merge-gate 049 and 051
	}
	until := projection.FormatTime(at.Add(delay))
	var sha any
	if c != nil {
		sha = c.SHA
		if m.move == moveBase {
			// The new SHA is shown before the push reaches it, too.
			if err := exec(ctx, tx, `UPDATE pulls SET before_merge_sha = ? WHERE id = ? AND before_visible_at > ?`, c.SHA, m.id, ts(ev)); err != nil {
				return err
			}
		}
		if err := exec(ctx, tx, `INSERT OR IGNORE INTO test_merges (repo_id, sha, tree_sha, message, author_name, author_email, authored_at,
				committer_name, committer_email, committed_at, base_sha, head_sha) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.repoID, c.SHA, c.Tree, c.Message, c.Author.Name, c.Author.Email, c.Author.When.Format(gitTime),
			c.Committer.Name, c.Committer.Email, c.Committer.When.Format(gitTime), tip.SHA, headSHA); err != nil {
			return err
		}
	}
	rebaseable, err := testRebase(ctx, tx, store, m, ev, tip.SHA, headSHA)
	if err != nil {
		return err
	}
	// Whether the head has the base's tip, for a strict checks rule
	// (card 145, gate.go).
	inHead := store.IsAncestor(tip.SHA, headSHA)
	return exec(ctx, tx, `UPDATE pulls SET conflicting = ?, rebaseable = ?, test_merge_sha = ?, shown_merge_sha = ?, mergeable_hidden_until = ?, base_in_head = ? WHERE id = ?`,
		b2i(len(conflicts) > 0), b2i(rebaseable), sha, shown, until, b2i(inHead), m.id)
}

// testRebase is REST's rebaseable (GraphQL's canBeRebased) with the test
// merge: whether GitHub's "Rebase and merge" can replay the pull request's
// commits onto its base (gitmodel.Store.TestRebase; believed: GitHub's docs,
// as a conflict reads false in the captures). After its base moves it is
// false until its head moves or it is reopened or retargeted, whether the
// new base conflicts or not (captured: merge-gate 049 to 076, rebaseable
// false beside mergeable true after a push to the base that touched another
// file; why isn't known), the new value read before the push reaches the
// pull request, as the new test merge is.
func testRebase(ctx context.Context, tx projection.Tx, store *gitmodel.Store, m movedPull, ev eventlog.Event, base, head string) (bool, error) {
	if m.move == moveBase {
		return false, exec(ctx, tx, `UPDATE pulls SET before_rebaseable = 0 WHERE id = ? AND before_visible_at > ? AND before_rebaseable IS NOT NULL`, m.id, ts(ev))
	}
	ok, err := store.TestRebase(base, head)
	if err != nil {
		return false, fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	return ok, nil
}

// headPullsWhere is the open pull requests whose head is a branch (its first
// argument) of a repository (its second, a key): what a push to the branch
// moves, in the repository itself or, for a fork, in its base.
const headPullsWhere = pullIsOpen + ` AND head_branch = ? AND head_repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`

// testMergeFeature is the test merges the mergeable system makes.
func testMergeFeature() feature {
	return feature{Name: "test merges", Tables: testMergeTables()}
}

func testMergeTables() []string {
	return []string{
		// GitHub's test merges (refs/pull/N/merge): commits on no branch, so
		// not in git_commits, which holds what the domain's index holds. Its
		// tree is the merged files', which aren't kept: a read makes the
		// commit again from its parents and these fields (read_testmerge.go).
		`CREATE TABLE test_merges (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		tree_sha TEXT NOT NULL,
		message TEXT NOT NULL,
		author_name TEXT NOT NULL,
		author_email TEXT NOT NULL,
		authored_at TEXT NOT NULL,
		committer_name TEXT NOT NULL,
		committer_email TEXT NOT NULL,
		committed_at TEXT NOT NULL,
		base_sha TEXT NOT NULL,
		head_sha TEXT NOT NULL,
		PRIMARY KEY (repo_id, sha)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX test_merges_by_tree ON test_merges (repo_id, tree_sha)`,
	}
}
