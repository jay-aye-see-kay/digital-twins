package prdb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What the twin owes right after a write, that no other row says (docs/state.md#what-a-write-brings-on):
// the workflow runs that a push starts, and the deletion of a head branch that auto-merge or a
// merge queue landed. Only who sees the write can tell that they are to come, so a system works
// them out and owes them. Whatever the rows do say is asked of them instead, as the jobs of a run are.

func owedFeature() feature {
	return feature{Name: "owed", Tables: []string{
		`CREATE TABLE owed (
		id INTEGER PRIMARY KEY, -- their order
		kind TEXT NOT NULL CHECK (kind IN ('start run', 'delete head')),
		-- of a run to start: who triggers it, and its prdomain.WorkflowRunRequested, as JSON
		actor TEXT,
		run TEXT,
		hand TEXT, -- and what it is started with (prdomain.RunHand), as JSON
		-- of a head to delete: the pull request's, by who merged that
		pull_id INTEGER REFERENCES pulls (id) ON DELETE CASCADE,
		CHECK ((kind = 'start run') = (run IS NOT NULL AND actor IS NOT NULL) AND (kind = 'delete head') = (pull_id IS NOT NULL))
	) STRICT`,
	}}
}

// oweRun has the twin start a run once those that are owed before it are.
func oweRun(tx statedb.Tx, actor string, p prdomain.WorkflowRunRequested, with prdomain.RunHand) error {
	run, err := json.Marshal(p)
	hand, notHand := json.Marshal(with) //nolint:musttag // the twin's own, read back as it was written
	if err = errors.Join(err, notHand); err != nil {
		return fmt.Errorf("%w: a run to start: %w", statedb.ErrFault, err)
	}
	tx.Exec(`INSERT INTO owed (kind, actor, run, hand) VALUES ('start run', ?, ?, ?)`, actor, string(run), string(hand))
	return nil
}

// owedRuns are the runs that the twin starts next.
func owedRuns(db statedb.DB) []prdomain.WorkflowRunRequested {
	return statedb.All(db, func(r *sql.Rows) (p prdomain.WorkflowRunRequested, err error) {
		return p, r.Scan(statedb.ScanJSON(&p))
	},
		`SELECT run FROM owed WHERE kind = 'start run' ORDER BY id`)
}

// oweDeletion has the twin delete the head branch of a pull request that has merged.
func oweDeletion(tx statedb.Tx, pull int64) {
	tx.Exec(`INSERT INTO owed (kind, pull_id) VALUES ('delete head', ?)`, pull)
}

// owedID is which of those that are owed a write is, the first of any that are alike.
func owedID(db statedb.DB, w write.Write) (id int64, ok bool) {
	switch p := w.Payload.(type) {
	case prdomain.WorkflowRunRequested:
		if !db.Has(`SELECT 1 FROM owed WHERE kind = 'start run'`) {
			return 0, false
		}
		run, err := json.Marshal(p)
		return id, err == nil && db.Get(`SELECT id FROM owed WHERE kind = 'start run' AND actor = ? AND run = ? ORDER BY id LIMIT 1`, []any{w.Actor, string(run)}, &id)
	case prdomain.HeadRefDeleted:
		return id, db.Get(`SELECT w.id FROM owed w JOIN pulls p ON p.id = w.pull_id JOIN actors a ON a.id = p.merged_by_id JOIN repos r ON r.id = p.repo_id
			WHERE a.login_key = ? AND r.full_name_key = ? AND p.number = ?`, []any{key(w.Actor), key(p.Repo), p.Number}, &id)
	}
	return 0, false
}

// runOwed is the owed system, which comes before those that owe something: a write that was
// owed isn't any more, nor is one before it, which was refused. After anybody else's write
// nothing is, as what is owed comes right after its cause.
func runOwed(tx statedb.Tx, w write.Write) error {
	if id, ok := owedID(tx.DB, w); ok {
		tx.ExecAll(`DELETE FROM owed WHERE id <= ?`, id)
	} else {
		tx.ExecAll(`DELETE FROM owed`)
	}
	return nil
}

// followOwed offers what is owed.
func followOwed(db statedb.DB, offer func(write.Draft) (goOn bool)) {
	_, now := db.LastWrite()
	for _, d := range statedb.All(db, func(r *sql.Rows) (d write.Draft, err error) {
		var kind, repo string
		var number int
		var run prdomain.WorkflowRunRequested
		if err := r.Scan(&kind, &d.Actor, statedb.ScanJSON(&run), &repo, &number); err != nil {
			return d, err //nolint:wrapcheck // All says what it is of
		}
		if d.Payload = run; kind == "delete head" {
			d.Payload = prdomain.HeadRefDeleted{Repo: repo, Number: number}
		}
		return d, nil
	}, `SELECT w.kind, COALESCE(w.actor, a.login), COALESCE(w.run, '{}'), COALESCE(o.login || '/' || r.name, ''), COALESCE(p.number, 0)
		FROM owed w LEFT JOIN pulls p ON p.id = w.pull_id LEFT JOIN actors a ON a.id = p.merged_by_id LEFT JOIN repos r ON r.id = p.repo_id LEFT JOIN actors o ON o.id = r.owner_id
		ORDER BY w.id`) {
		// A queue lands several at once, and the deletion of one's head can leave another's to be kept.
		if p, ok := d.Payload.(prdomain.HeadRefDeleted); ok && checkHeadRefDeleted(db, write.Write{At: now, Actor: d.Actor}, p) != nil {
			continue
		}
		if !offer(d) {
			return
		}
	}
}
