package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Retargets (card 133c, docs/domain-pull-requests.md#retargets): the open
// pull requests a cause moves from one base branch to another because the
// branch goes away under them. The move is GitHub's rule, not a cause of its
// own, so the projection derives it from the cause, as the domain does
// (prdomain's retarget.go): the head branch of a merged pull request
// deleted (head_ref_deleted) moves every open pull request based on it onto
// the merged one's base, each with an automatic_base_change_succeeded event
// by the deleter; and a branch renamed (card 135) moves every open pull
// request based on it onto its new name, each with a base_ref_changed event
// by the renamer (believed: GitHub's docs say open pull requests are
// retargeted, not what their timelines show).
//
// A pull request moved takes the new base's tip as its base_sha, as an
// edit's base change does (applyPREdited); pull_git and threads recompute it
// (gitScope covers the merged pull request's base), mergeable makes its test
// merge again (mergeMoves) and the updated_at system bumps it (bump.go), all
// read from the events the move wrote (retargetedWhere). A rename moves no
// commit, so its pull requests keep their base_sha and only the name
// changes. All believed: no capture has a retarget.

// evAutoBaseChanged is the event a pull request moved gets.
const evAutoBaseChanged = "automatic_base_change_succeeded"

// retargetedWhere selects the pull requests (as pulls.id) the cause with the
// sequence in its one argument retargeted.
const retargetedWhere = `id IN (SELECT i.pull_id FROM issue_events e JOIN issues i ON i.id = e.issue_id
	WHERE e.seq = ? AND e.kind = '` + evAutoBaseChanged + `')`

// retarget is one open pull request a cause moves: from its old base to the
// new one.
type retarget struct {
	pullID, issueID int64
	from, to        string
	// renamed is a retarget by a rename: the same commit under a new name,
	// recorded as base_ref_changed.
	renamed bool
}

// kind is the event the pull request moved gets.
func (r retarget) kind() string {
	if r.renamed {
		return evBaseRefChanged
	}
	return evAutoBaseChanged
}

// retargetsOf reads the pull requests the cause is about to retarget, before
// it is applied: none for a cause that retargets nothing.
func retargetsOf(ctx context.Context, tx projection.Tx, ev eventlog.Event) ([]retarget, error) {
	if r, ok := ev.Payload.(prdomain.BranchRenamed); ok {
		repoID, err := repoIDOf(ctx, tx, r.Repo)
		if err != nil {
			return nil, err
		}
		rts, err := openPullsBasedOn(ctx, tx, repoID, r.Branch, r.NewName)
		for i := range rts {
			rts[i].renamed = true
		}
		return rts, err
	}
	p, ok := ev.Payload.(prdomain.HeadRefDeleted)
	if !ok {
		return nil, nil
	}
	var (
		repoID     int64
		head, base string
		merged     bool
	)
	if err := tx.QueryRowContext(ctx, `SELECT p.repo_id, p.head_branch, p.base_branch, p.merged_at IS NOT NULL
		FROM pulls p WHERE p.number = ? AND p.repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, p.Number, key(p.Repo)).
		Scan(&repoID, &head, &base, &merged); err != nil {
		return nil, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if !merged {
		return nil, nil
	}
	return openPullsBasedOn(ctx, tx, repoID, head, base)
}

// openPullsBasedOn are the open pull requests of the repository based on
// from, as retargets onto to, in the order of their numbers.
func openPullsBasedOn(ctx context.Context, tx projection.Tx, repoID int64, from, to string) ([]retarget, error) {
	return queryAll(ctx, tx, func(rows *sql.Rows) (retarget, error) {
		r := retarget{from: from, to: to}
		return r, scanErr(rows.Scan(&r.pullID, &r.issueID))
	}, `SELECT pulls.id, (SELECT oi.id FROM issues oi WHERE oi.pull_id = pulls.id) FROM pulls
		WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen+` ORDER BY number`, repoID, from)
}

// applyRetargets moves each pull request to its new base, which pull_git
// takes the tip of; a rename's keeps its base_sha, the new name's tip.
func applyRetargets(ctx context.Context, tx projection.Tx, rs []retarget) error {
	for _, r := range rs {
		if err := execOne(ctx, tx, `UPDATE pulls SET base_branch = ?, base_sha = CASE WHEN ? THEN base_sha END WHERE id = ?`, r.to, b2i(r.renamed), r.pullID); err != nil {
			return err
		}
	}
	return nil
}

// retargeted writes the event of each pull request the cause moved, after
// its own: the old base in prev and the new in name, by the cause's actor.
func (r *eventRecorder) retargeted() error {
	for _, t := range r.pre.retargets {
		if err := r.add(issueEventRow{issueID: t.issueID, kind: t.kind(), prev: t.from, name: t.to}); err != nil {
			return err
		}
	}
	return nil
}
