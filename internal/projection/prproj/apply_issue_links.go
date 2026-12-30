package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// GitHub's documented limits (believed, until a capture hits one).
const (
	maxSubIssues           = 100
	maxSubIssueDepth       = 8
	maxDependenciesEachWay = 50
	maxPinnedIssues        = 3
)

// What a linked issue is, in a refusal.
const (
	linkedSubIssue = "a sub-issue"
	linkedBlocker  = "a blocking issue"
)

// linkedIn is another plain issue that a write to one names, which its actor may read, in a
// repository of the same owner (believed: GitHub's docs say a sub-issue may be in any repository of
// the same owner, and dependencies work across an organisation's repositories the same way).
func linkedIn(db projection.DB, ev eventlog.Event, to orgproj.RepoAccess, repo string, other prdomain.IssueKey, what string) (checkedIssue, error) {
	a, err := repoAccess(db, ev, other.Repo, orgdomain.Read)
	if err != nil {
		return checkedIssue{}, fmt.Errorf("%s: %w", what, err)
	}
	if a.OwnerID != to.OwnerID {
		return checkedIssue{}, fmt.Errorf("%w: %s and %s have different owners, so %s of one can't be %s of the other", eventlog.ErrInvalid, repo, other.Repo, what, what)
	}
	is, err := plainIssueAt(db, a, other.Number)
	if err != nil {
		return is, fmt.Errorf("%s: %w", what, err)
	}
	return is, nil
}

// linkIn is the plain issue that a link is written to, by someone with triage, and the one that it
// names.
func linkIn(db projection.DB, ev eventlog.Event, repo string, number int, other prdomain.IssueKey, what string) (is, linked checkedIssue, err error) {
	a, is, err := plainIssueIn(db, ev, repo, number, orgdomain.Triage)
	if err == nil {
		linked, err = linkedIn(db, ev, a, repo, other, what)
	}
	return is, linked, err
}

// parentOf is the ID of the issue that this is a sub-issue of, 0 for none.
func parentOf(db projection.DB, is checkedIssue) (id int64) {
	db.Get(`SELECT parent_id FROM sub_issues WHERE issue_id = ?`, []any{is.id}, &id)
	return id
}

func checkSubIssueAdded(db projection.DB, ev eventlog.Event, p prdomain.SubIssueAdded) error {
	parent, sub, err := linkIn(db, ev, p.Repo, p.Number, prdomain.IssueKey{Repo: p.SubRepo, Number: p.SubNumber}, linkedSubIssue)
	if err != nil {
		return err
	}
	// How many levels there are down to the parent, with its own, and below the sub-issue; and
	// whether that is above the parent.
	var depth, height, subs int
	var above bool
	db.Get(`WITH RECURSIVE up (id, n) AS (SELECT ?1, 1 UNION ALL SELECT s.parent_id, n + 1 FROM up JOIN sub_issues s ON s.issue_id = up.id)
		SELECT max(n), max(id = ?2), (SELECT count(*) FROM sub_issues WHERE parent_id = ?1) FROM up`, []any{parent.id, sub.id}, &depth, &above, &subs)
	db.Get(`WITH RECURSIVE down (id, n) AS (SELECT ?, 0 UNION ALL SELECT s.issue_id, n + 1 FROM down JOIN sub_issues s ON s.parent_id = down.id)
		SELECT max(n) FROM down`, []any{sub.id}, &height)
	switch has := parentOf(db, sub); {
	case sub.id == parent.id:
		return fmt.Errorf("%w: #%d can't be a sub-issue of itself", eventlog.ErrInvalid, p.Number)
	case has == parent.id:
		return fmt.Errorf("%w: #%d is already a sub-issue of #%d", eventlog.ErrExists, p.SubNumber, p.Number)
	case has != 0 && !p.ReplaceParent:
		return fmt.Errorf("%w: #%d already has a parent", eventlog.ErrExists, p.SubNumber)
	case above:
		return fmt.Errorf("%w: #%d is above #%d, so it can't go below it", eventlog.ErrInvalid, p.SubNumber, p.Number)
	case subs >= maxSubIssues:
		return fmt.Errorf("%w: #%d already has %d sub-issues", eventlog.ErrInvalid, p.Number, maxSubIssues)
	case depth+1+height > maxSubIssueDepth:
		return fmt.Errorf("%w: sub-issues go at most %d levels deep", eventlog.ErrInvalid, maxSubIssueDepth)
	}
	return nil
}

func checkSubIssueRemoved(db projection.DB, ev eventlog.Event, p prdomain.SubIssueRemoved) error {
	parent, sub, err := linkIn(db, ev, p.Repo, p.Number, prdomain.IssueKey{Repo: p.SubRepo, Number: p.SubNumber}, linkedSubIssue)
	if err == nil && parentOf(db, sub) != parent.id {
		err = fmt.Errorf("%w: #%d isn't a sub-issue of #%d", eventlog.ErrReference, p.SubNumber, p.Number)
	}
	return err
}

func checkSubIssueReprioritized(db projection.DB, ev eventlog.Event, p prdomain.SubIssueReprioritized) error {
	parent, sub, err := linkIn(db, ev, p.Repo, p.Number, prdomain.IssueKey{Repo: p.SubRepo, Number: p.SubNumber}, linkedSubIssue)
	if err != nil {
		return err
	}
	anchor, _, ok := p.Anchor()
	if !ok {
		return fmt.Errorf("%w: name one sub-issue to go before or after", eventlog.ErrInvalid)
	}
	_, other, err := linkIn(db, ev, p.Repo, p.Number, anchor, linkedSubIssue)
	switch {
	case err != nil:
		return err
	case parentOf(db, sub) != parent.id || parentOf(db, other) != parent.id:
		return fmt.Errorf("%w: both issues must be sub-issues of #%d", eventlog.ErrReference, p.Number)
	case sub.id == other.id:
		return fmt.Errorf("%w: #%d can't go before or after itself", eventlog.ErrInvalid, p.SubNumber)
	}
	return nil
}

// blocks says that an issue blocks another itself.
func blocks(db projection.DB, blocker, is checkedIssue) bool {
	return db.Has(`SELECT 1 FROM issue_blocks WHERE issue_id = ? AND blocking_id = ?`, is.id, blocker.id)
}

func checkBlockedByAdded(db projection.DB, ev eventlog.Event, p prdomain.BlockedByAdded) error {
	is, blocker, err := linkIn(db, ev, p.Repo, p.Number, prdomain.IssueKey{Repo: p.BlockerRepo, Number: p.BlockerNumber}, linkedBlocker)
	switch {
	case err != nil:
		return err
	case blocker.id == is.id:
		return fmt.Errorf("%w: #%d can't block itself", eventlog.ErrInvalid, p.Number)
	case blocks(db, blocker, is):
		return fmt.Errorf("%w: #%d already blocks #%d", eventlog.ErrExists, p.BlockerNumber, p.Number)
	case db.Has(`WITH RECURSIVE above (id) AS (SELECT ?1 UNION SELECT b.blocking_id FROM above JOIN issue_blocks b ON b.issue_id = above.id)
		SELECT 1 FROM above WHERE id = ?2`, blocker.id, is.id): // itself, or through others
		return fmt.Errorf("%w: #%d is blocked by #%d, so can't block it", eventlog.ErrInvalid, p.BlockerNumber, p.Number)
	}
	var blockedBy, blocking int
	db.Get(`SELECT (SELECT count(*) FROM issue_blocks WHERE issue_id = ?), (SELECT count(*) FROM issue_blocks WHERE blocking_id = ?)`, []any{is.id, blocker.id}, &blockedBy, &blocking)
	if blockedBy >= maxDependenciesEachWay || blocking >= maxDependenciesEachWay {
		return fmt.Errorf("%w: at most %d issues block or are blocked by one", eventlog.ErrInvalid, maxDependenciesEachWay)
	}
	return nil
}

func checkBlockedByRemoved(db projection.DB, ev eventlog.Event, p prdomain.BlockedByRemoved) error {
	is, blocker, err := linkIn(db, ev, p.Repo, p.Number, prdomain.IssueKey{Repo: p.BlockerRepo, Number: p.BlockerNumber}, linkedBlocker)
	if err == nil && !blocks(db, blocker, is) {
		err = fmt.Errorf("%w: #%d doesn't block #%d", eventlog.ErrReference, p.BlockerNumber, p.Number)
	}
	return err
}

func isPinned(db projection.DB, is checkedIssue) bool {
	return db.Has(`SELECT 1 FROM pinned_issues WHERE issue_id = ?`, is.id)
}

func checkIssuePinned(db projection.DB, ev eventlog.Event, p prdomain.IssuePinned) error {
	a, is, err := plainIssueIn(db, ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if isPinned(db, is) {
		return fmt.Errorf("%w: #%d is already pinned", eventlog.ErrExists, p.Number)
	}
	var pins int
	db.Get(`SELECT count(*) FROM pinned_issues p CROSS JOIN issues i ON i.id = p.issue_id WHERE i.repo_id = ?`, []any{a.ID}, &pins)
	if pins >= maxPinnedIssues {
		return fmt.Errorf("%w: %s already has %d pinned issues", eventlog.ErrInvalid, p.Repo, maxPinnedIssues)
	}
	return nil
}

func checkIssueUnpinned(db projection.DB, ev eventlog.Event, p prdomain.IssueUnpinned) error {
	_, is, err := plainIssueIn(db, ev, p.Repo, p.Number, orgdomain.Write)
	if err == nil && !isPinned(db, is) {
		err = fmt.Errorf("%w: #%d isn't pinned", eventlog.ErrInvalid, p.Number)
	}
	return err
}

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
			prdomain.TypeSubIssueAdded:         projection.Checked(checkSubIssueAdded, applySubIssueAdded),
			prdomain.TypeSubIssueRemoved:       projection.Checked(checkSubIssueRemoved, applySubIssueRemoved),
			prdomain.TypeSubIssueReprioritized: projection.Checked(checkSubIssueReprioritized, applySubIssueReprioritized),
			prdomain.TypeBlockedByAdded:        projection.Checked(checkBlockedByAdded, applyBlockedByAdded),
			prdomain.TypeBlockedByRemoved:      projection.Checked(checkBlockedByRemoved, applyBlockedByRemoved),
			prdomain.TypeIssuePinned:           projection.Checked(checkIssuePinned, applyIssuePinned),
			prdomain.TypeIssueUnpinned:         projection.Checked(checkIssueUnpinned, applyIssueUnpinned),
		},
		Bumps: linkBumpRules(),
	}
}

// unlinkIssue takes an issue out of every link and pin it has, which a
// transfer does (a delete cascades through the foreign keys; believed for a
// transfer, as GitHub's docs don't say the links go with it).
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
