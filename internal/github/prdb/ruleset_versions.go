package prdb

import (
	"cmp"
	"context"
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A ruleset's history (card 229, docs/rulesets.md#history): what each write left
// it saying, who it named by the IDs they had. It can't be read from the
// ruleset's own tables, which hold it as it is now, nor from the write alone,
// whose names may be somebody else's since.

// rulesetVersionTable holds one row for each write that left a ruleset. A
// version is one value that nothing queries inside, so it is kept as JSON. The
// IDs aren't foreign keys: a team deleted since was still named then.
const rulesetVersionTable = `CREATE TABLE ruleset_versions (
		-- the sequence of the write that left the ruleset so
		id INTEGER PRIMARY KEY,
		ruleset_id INTEGER NOT NULL,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		-- who did it
		actor_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE CASCADE,
		at TEXT NOT NULL,
		-- prdomain.Ruleset, its names as they were
		says TEXT NOT NULL,
		-- database IDs, in the order of who gets past it, and of who may dismiss
		-- a review: users, then Apps, then teams
		bypass_ids TEXT NOT NULL,
		dismisser_ids TEXT NOT NULL
	) STRICT`

// writeRulesetVersion keeps a ruleset as a write leaves it.
func writeRulesetVersion(tx statedb.Tx, w write.Write, rulesetID int64, repo string, r prdomain.Ruleset) {
	repoID := repoIDOf(tx, repo)
	owner, _, err := orgdomain.SplitRepo(repo)
	if err != nil {
		panic(err)
	}
	by := actorIDOf(tx, w.Actor)
	var may []prdomain.BypassActor
	if p := r.Rules.PullRequest; p != nil && p.Reviews.Dismissers != nil {
		may = listedActors(*p.Reviews.Dismissers)
	}
	tx.Exec(`INSERT INTO ruleset_versions (id, ruleset_id, repo_id, actor_id, at, says, bypass_ids, dismisser_ids) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		w.Seq, rulesetID, repoID, by, ts(w), inJSON(r.Kept()), inJSON(idsNamed(tx.DB, owner, r.Bypass)), inJSON(idsNamed(tx.DB, owner, may)))
}

// idsNamed are the database IDs of whoever is named, 0 for a role or the
// organisation's owners, as Ruleset.BypassIDs has them.
func idsNamed(db statedb.DB, owner string, named []prdomain.BypassActor) []int64 {
	out := make([]int64, len(named))
	for i, b := range named {
		out[i] = orZero(cmp.Or(namedIDs(db, owner, b)))
	}
	return out
}

// RulesetVersion is a ruleset as one of its writes left it.
type RulesetVersion struct {
	// ID is the write's sequence, At its time and By who did it.
	ID int64
	At time.Time
	By orgdb.Actor
	// Ruleset is all it said, who it named as they were called then, with the
	// IDs they had. Its times aren't set.
	Ruleset Ruleset
	// DismisserIDs are the database IDs of who might dismiss a review: users,
	// then Apps, then teams, each in the order of Ruleset's list.
	DismisserIDs []int64
}

// RulesetVersions are the versions of a ruleset of a repository the viewer can
// see, the newest first. Who may ask is the API's to say.
func (r *Reader) RulesetVersions(ctx context.Context, v Viewer, repoID, rulesetID int64) ([]RulesetVersion, error) {
	return r.rulesetVersions(ctx, v, repoID, rulesetID, ``)
}

// RulesetVersion is one version of a ruleset; false when it has no such one.
func (r *Reader) RulesetVersion(ctx context.Context, v Viewer, repoID, rulesetID, id int64) (RulesetVersion, bool, error) {
	out, err := r.rulesetVersions(ctx, v, repoID, rulesetID, ` AND v.id = ?`, id)
	if err != nil || len(out) == 0 {
		return RulesetVersion{}, false, err
	}
	return out[0], true, nil
}

func (r *Reader) rulesetVersions(ctx context.Context, v Viewer, repoID, rulesetID int64, where string, args ...any) ([]RulesetVersion, error) {
	e := r.env(ctx, v)
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	return statedb.All(e.db, scanRulesetVersion, `SELECT v.id, v.at, a.id, a.kind, a.login, v.ruleset_id, v.repo_id, v.says, v.bypass_ids, v.dismisser_ids
		FROM ruleset_versions v JOIN actors a ON a.id = v.actor_id WHERE v.repo_id = ? AND v.ruleset_id = ?`+where+` ORDER BY v.id DESC`, append([]any{repoID, rulesetID}, args...)...), nil
}

func scanRulesetVersion(rows *sql.Rows) (RulesetVersion, error) {
	var x RulesetVersion
	err := rows.Scan(&x.ID, statedb.ScanTime(&x.At), &x.By.ID, &x.By.Kind, &x.By.Login, &x.Ruleset.ID, &x.Ruleset.RepoID,
		statedb.ScanJSON(&x.Ruleset.Says), statedb.ScanJSON(&x.Ruleset.BypassIDs), statedb.ScanJSON(&x.DismisserIDs))
	return x, err
}
