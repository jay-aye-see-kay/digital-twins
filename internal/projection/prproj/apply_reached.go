package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Pull requests merged another way (card 346,
// docs/domain-pull-requests.md#merged-another-way): those whose head an event that moved
// their base brought into it. The domain works out the same (prdomain's reached.go). They
// have no merge_method, as nobody chose one.

// reachedWhere are the pull requests (as pulls.id) that the event with the sequence in its
// one argument merged, one that it names among them.
const reachedWhere = `id IN (SELECT i.pull_id FROM issue_events e JOIN issues i ON i.id = e.issue_id WHERE e.seq = ? AND e.kind = '` + evMerged + `')`

// bumpReached moves the updated_at of those.
const bumpReached = `UPDATE issues SET updated_at = ?1,
	pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
	pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
	WHERE pull_id IN (SELECT id FROM pulls WHERE ` + reachedWhere + `)`

// countReached counts the open issues of their repositories again.
const countReached = `UPDATE repos SET open_issues = (SELECT COUNT(*) FROM issues i WHERE i.repo_id = repos.id AND i.state = 'open')
	WHERE id IN (SELECT repo_id FROM pulls WHERE ` + reachedWhere + `)`

// mergeReached merges the open pull requests whose head the event, which is applied, brought
// into their base, each with a merge's two events after those the cause made.
func mergeReached(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	name, branch, number, ok := prdomain.LandedOn(ev.Payload)
	if !ok {
		return nil
	}
	repo, err := repoIDOf(ctx, tx, name)
	if err != nil {
		return err
	}
	if number != 0 {
		if branch, err = one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repo, number); err != nil {
			return err
		}
	}
	type spanned struct {
		id   int64
		head string
	}
	pulls, err := queryAll(ctx, tx, func(rows *sql.Rows) (spanned, error) {
		var p spanned
		return p, scanErr(rows.Scan(&p.id, &p.head))
	}, `SELECT id, head_sha FROM pulls WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen+` AND head_sha IS NOT merge_base_sha ORDER BY number`, repo, branch)
	if err != nil || len(pulls) == 0 {
		return err
	}
	store, err := loadStore(ctx, tx, repo)
	if err != nil {
		return err
	}
	tip, ok := store.Tip(branch)
	if !ok {
		return fmt.Errorf("%w: branch %q that moved has no tip", projection.ErrFault, branch)
	}
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		sha, reached := prdomain.ReachedBy(store, tip.SHA, p.head)
		if !reached {
			continue
		}
		if err := errors.Join(freeze(ctx, tx, p.id), markMerged(ctx, tx, ev, p.id, by, sha, "")); err != nil {
			return err
		}
		if err := addPullEvent(ctx, tx, ev, p.id, issueEventRow{kind: evMerged, sha: sha}); err != nil {
			return err
		}
		if err := addPullEvent(ctx, tx, ev, p.id, issueEventRow{kind: evClosed}); err != nil {
			return err
		}
		issue, err := one[int64](ctx, tx, `SELECT id FROM issues WHERE pull_id = ?`, p.id)
		if err != nil {
			return err
		}
		if err := subscribeIssue(ctx, tx, issue, by, ev); err != nil { // as a merge by hand does
			return err
		}
	}
	return nil
}
