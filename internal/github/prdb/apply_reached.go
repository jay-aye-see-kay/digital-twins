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

// mergeReached merges the open pull requests whose head the write, which is applied, brought
// into their base, each with a merge's two writes after those the cause made.
func mergeReached(tx statedb.Tx, w write.Write) {
	repo, branch, ok := landedOn(tx, w)
	if !ok {
		return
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
