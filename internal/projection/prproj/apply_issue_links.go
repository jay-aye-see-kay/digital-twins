package prproj

import (
	"context"
	"database/sql"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 097's applies: sub-issues, "blocked by" dependencies and pinned
// issues. None moves an updated_at (captured: issues-rest 222 to 244, whose
// parents, sub-issues and blocked issues read the same updated_at after).

// applySubIssueAdded makes the sub-issue a child of the parent, last in its
// order, taking it out of any parent it has.
func applySubIssueAdded(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.SubIssueAdded) error {
	parent, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	sub, err := issueIDOf(ctx, tx, p.SubRepo, p.SubNumber)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM sub_issues WHERE issue_id = ?`, sub); err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO sub_issues (issue_id, parent_id, rank, seq)
		VALUES (?1, ?2, (SELECT COALESCE(MAX(rank), 0) + 1 FROM sub_issues WHERE parent_id = ?2), ?3)`, sub, parent, ev.Seq)
}

func applySubIssueRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.SubIssueRemoved) error {
	sub, err := issueIDOf(ctx, tx, p.SubRepo, p.SubNumber)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM sub_issues WHERE issue_id = ?`, sub)
}

// applySubIssueReprioritized puts the sub-issue before or after another and
// numbers the parent's sub-issues again from 1.
func applySubIssueReprioritized(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.SubIssueReprioritized) error {
	parent, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	sub, err := issueIDOf(ctx, tx, p.SubRepo, p.SubNumber)
	if err != nil {
		return err
	}
	key, before, _ := p.Anchor()
	other, err := issueIDOf(ctx, tx, key.Repo, key.Number)
	if err != nil {
		return err
	}
	order, err := queryAll(ctx, tx, func(r *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(r.Scan(&id))
	}, `SELECT issue_id FROM sub_issues WHERE parent_id = ? ORDER BY rank`, parent)
	if err != nil {
		return err
	}
	order = slices.DeleteFunc(order, func(id int64) bool { return id == sub })
	at := slices.Index(order, other)
	if !before {
		at++
	}
	order = slices.Insert(order, at, sub)
	for i, id := range order {
		if err := execOne(ctx, tx, `UPDATE sub_issues SET rank = ? WHERE issue_id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return nil
}

func applyBlockedByAdded(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.BlockedByAdded) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	blocker, err := issueIDOf(ctx, tx, p.BlockerRepo, p.BlockerNumber)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO issue_blocks (issue_id, blocking_id, seq) VALUES (?, ?, ?)`, id, blocker, ev.Seq)
}

func applyBlockedByRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.BlockedByRemoved) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	blocker, err := issueIDOf(ctx, tx, p.BlockerRepo, p.BlockerNumber)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM issue_blocks WHERE issue_id = ? AND blocking_id = ?`, id, blocker)
}

func applyIssuePinned(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssuePinned) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO pinned_issues (id, issue_id, pinned_by, pinned_at) VALUES (?, ?, ?, ?)`, ev.Seq, id, by, ts(ev))
}

func applyIssueUnpinned(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueUnpinned) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM pinned_issues WHERE issue_id = ?`, id)
}

// issueLinkFeature is card 097's: sub-issues, dependencies and pins.
func issueLinkFeature() feature {
	return feature{
		Name:   "issue links",
		Tables: issueLinkTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeSubIssueAdded:         projection.Unchecked(applySubIssueAdded),
			prdomain.TypeSubIssueRemoved:       projection.Unchecked(applySubIssueRemoved),
			prdomain.TypeSubIssueReprioritized: projection.Unchecked(applySubIssueReprioritized),
			prdomain.TypeBlockedByAdded:        projection.Unchecked(applyBlockedByAdded),
			prdomain.TypeBlockedByRemoved:      projection.Unchecked(applyBlockedByRemoved),
			prdomain.TypeIssuePinned:           projection.Unchecked(applyIssuePinned),
			prdomain.TypeIssueUnpinned:         projection.Unchecked(applyIssueUnpinned),
		},
		Bumps: linkBumpRules(),
	}
}

// unlinkIssue takes an issue out of every link and pin it has, which a
// transfer does (a delete cascades through the foreign keys), as the
// domain's unlink does.
func unlinkIssue(ctx context.Context, tx projection.Tx, id int64) error {
	for _, q := range []string{
		`DELETE FROM sub_issues WHERE issue_id = ?1 OR parent_id = ?1`,
		`DELETE FROM issue_blocks WHERE issue_id = ?1 OR blocking_id = ?1`,
		`DELETE FROM pinned_issues WHERE issue_id = ?1`,
	} {
		if err := exec(ctx, tx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// linkBumpRules are card 097's rules: none of them bumps
// (captured: issues-rest 222 to 244, where the parent, the sub-issues and the
// blocked issue read the same updated_at after as before; pins: believed).
func linkBumpRules() map[eventlog.Type]rule {
	const why = "domain-issues.md updatedAt: a sub-issue, a dependency or a pin"
	return map[eventlog.Type]rule{
		prdomain.TypeSubIssueAdded:         none(projection.Captured, why),
		prdomain.TypeSubIssueRemoved:       none(projection.Captured, why),
		prdomain.TypeSubIssueReprioritized: none(projection.Captured, why),
		prdomain.TypeBlockedByAdded:        none(projection.Captured, why),
		prdomain.TypeBlockedByRemoved:      none(projection.Captured, why),
		prdomain.TypeIssuePinned:           none(projection.Believed, why),
		prdomain.TypeIssueUnpinned:         none(projection.Believed, why),
	}
}
