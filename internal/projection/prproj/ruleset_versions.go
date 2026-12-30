package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// A ruleset's history (card 229, docs/rulesets.md#history): what each event left
// it saying, who it named by the IDs they had. It can't be read from the
// ruleset's own tables, which hold it as it is now, nor from the event alone,
// whose names may be somebody else's since.

// rulesetVersionTable holds one row for each event that left a ruleset. A
// version is one value that nothing queries inside, so it is kept as JSON. The
// IDs aren't foreign keys: a team deleted since was still named then.
const rulesetVersionTable = `CREATE TABLE ruleset_versions (
		-- the sequence of the event that left the ruleset so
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

// writeRulesetVersion keeps a ruleset as an event leaves it.
func writeRulesetVersion(ctx context.Context, tx projection.Tx, ev eventlog.Event, rulesetID int64, repo string, r prdomain.Ruleset) error {
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return err
	}
	owner, _, err := orgdomain.SplitRepo(repo)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	bypass, err := idsNamed(ctx, tx, owner, r.Bypass)
	if err != nil {
		return err
	}
	var may []prdomain.BypassActor
	if p := r.Rules.PullRequest; p != nil && p.Reviews.Dismissers != nil {
		may = listedActors(*p.Reviews.Dismissers)
	}
	dismissers, err := idsNamed(ctx, tx, owner, may)
	if err != nil {
		return err
	}
	args := []any{ev.Seq, rulesetID, repoID, by, ts(ev)}
	for _, v := range []any{r.Kept(), bypass, dismissers} {
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("%w: encode ruleset: %w", projection.ErrFault, err)
		}
		args = append(args, string(raw))
	}
	return execOne(ctx, tx, `INSERT INTO ruleset_versions (id, ruleset_id, repo_id, actor_id, at, says, bypass_ids, dismisser_ids) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, args...)
}

// idsNamed are the database IDs of whoever is named, 0 for a role or the
// organisation's owners, as Ruleset.BypassIDs has them.
func idsNamed(ctx context.Context, tx projection.Tx, owner string, named []prdomain.BypassActor) ([]int64, error) {
	out := make([]int64, len(named))
	for i, b := range named {
		actor, team, err := namedIDs(ctx, tx, owner, b)
		if err != nil {
			return nil, err
		}
		out[i] = actor.Int64 + team.Int64 // one of them at most, the other 0
	}
	return out, nil
}

// RulesetVersion is a ruleset as one of its events left it.
type RulesetVersion struct {
	// ID is the event's sequence, At its time and By who did it.
	ID int64
	At time.Time
	By orgproj.Actor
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
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	return queryAll(ctx, e.db, scanRulesetVersion, `SELECT v.id, v.at, a.id, a.kind, a.login, v.ruleset_id, v.repo_id, v.says, v.bypass_ids, v.dismisser_ids
		FROM ruleset_versions v JOIN actors a ON a.id = v.actor_id WHERE v.repo_id = ? AND v.ruleset_id = ?`+where+` ORDER BY v.id DESC`, append([]any{repoID, rulesetID}, args...)...)
}

func scanRulesetVersion(rows *sql.Rows) (RulesetVersion, error) {
	var (
		x                            RulesetVersion
		at, says, bypass, dismissers string
	)
	if err := scanErr(rows.Scan(&x.ID, &at, &x.By.ID, &x.By.Kind, &x.By.Login, &x.Ruleset.ID, &x.Ruleset.RepoID, &says, &bypass, &dismissers)); err != nil {
		return x, err
	}
	for _, cell := range []struct {
		raw string
		to  any
	}{{says, &x.Ruleset.Says}, {bypass, &x.Ruleset.BypassIDs}, {dismissers, &x.DismisserIDs}} {
		if err := json.Unmarshal([]byte(cell.raw), cell.to); err != nil {
			return x, fmt.Errorf("%w: ruleset version %d: %w", projection.ErrDatabase, x.ID, err)
		}
	}
	var err error
	x.At, err = parseTime(at, "ruleset version at", x.ID)
	return x, err
}
