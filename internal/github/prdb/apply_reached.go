package prdb

import (
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Pull requests merged another way (card 346,
// docs/domain-pull-requests.md#merged-another-way): those whose head a write that moved
// their base brought into it. They
// have no merge_method, as nobody chose one.

// reachedWhere are the pull requests (as pulls.id) that the write with the sequence in its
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

// mergeReached merges the open pull requests whose head the write, which is applied, brought
// into their base, each with a merge's two writes after those the cause made.
func mergeReached(tx statedb.Tx, w write.Write) {
	name, branch, number, ok := prdomain.LandedOn(w.Payload)
	if !ok {
		return
	}
	repo := repoIDOf(tx, name)
	if number != 0 {
		branch = statedb.One[string](tx.DB, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repo, number)
	}
	type spanned struct {
		id   int64
		head string
	}
	pulls := statedb.All(tx.DB, func(rows *sql.Rows) (spanned, error) {
		var p spanned
		return p, rows.Scan(&p.id, &p.head)
	}, `SELECT id, head_sha FROM pulls WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen+` AND head_sha IS NOT merge_base_sha ORDER BY number`, repo, branch)
	if len(pulls) == 0 {
		return
	}
	store := statedb.Must(loadStore(tx.Context(), tx, repo))
	tip, ok := store.Tip(branch)
	if !ok {
		panic(fmt.Sprintf("branch %q that moved has no tip", branch))
	}
	by := actorIDOf(tx, w.Actor)
	for _, p := range pulls {
		sha, reached := prdomain.ReachedBy(store, tip.SHA, p.head)
		if !reached {
			continue
		}
		freeze(tx, p.id)
		markMerged(tx, w, p.id, by, sha, "")
		addPullEvent(tx, w, p.id, issueEventRow{kind: evMerged, sha: sha})
		addPullEvent(tx, w, p.id, issueEventRow{kind: evClosed})
		issue := statedb.One[int64](tx.DB, `SELECT id FROM issues WHERE pull_id = ?`, p.id)
		subscribeIssue(tx, issue, by, w) // as a merge by hand does
	}
}
