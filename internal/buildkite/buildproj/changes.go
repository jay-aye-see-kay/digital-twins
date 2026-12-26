package buildproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What the last event changed of builds and jobs, for who tells others of it (webhooks).
// The derivation writes it down as it writes the rows, so whatever event has a state
// change, now or later, is told of alike.

// changesTable holds one tick's: a row for each build that was derived, with a job of 0,
// and one for each of its jobs that is another than it was.
const changesTable = `CREATE TABLE state_changes (
			id INTEGER PRIMARY KEY, -- in the order of the build
			build_id INTEGER NOT NULL,
			job_id INTEGER NOT NULL,
			was TEXT NOT NULL, -- empty for one that is new
			state TEXT NOT NULL,
			was_unblockable INTEGER NOT NULL,
			was_runnable INTEGER NOT NULL -- whether it was scheduled once before
		) STRICT`

// forgetChanges begins a tick's, before its builds are derived.
func forgetChanges(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM state_changes`); err != nil {
		return fmt.Errorf("%w: the last changes: %w", projection.ErrDatabase, err)
	}
	return nil
}

const noteChange = `INSERT INTO state_changes (build_id, job_id, was, state, was_unblockable, was_runnable) `

func noteBuild(ctx context.Context, tx *sql.Tx, build int64, was string, now jobs.BuildState) error {
	return exec(ctx, tx, noteChange+`VALUES (?, 0, ?, ?, 0, 0)`, build, was, string(now))
}

// noteJob notes a job that is written, if what it is doing is what has changed.
func noteJob(ctx context.Context, tx *sql.Tx, r jobRow, now jobs.Job) error {
	if r.was.State == now.State {
		return nil
	}
	return exec(ctx, tx, noteChange+`SELECT build_id, id, ?, ?, ?, ? FROM jobs WHERE id = ?`,
		string(r.was.State), string(now.State), r.was.Unblockable, r.runnableAt != nil, r.id)
}

// BuildChange is what an event did to a build.
type BuildChange struct {
	Build int64
	// Was is empty for a build that is new, and is State if the event left it.
	Was, State jobs.BuildState
	// Jobs are those that are another than they were, in the build's order.
	Jobs []JobChange
}

// JobChange is what an event did to a job.
type JobChange struct {
	Job  int64
	Kind steps.Kind // its step's
	// Was is empty for a job that is new.
	Was, State jobs.State
	// Opened is that somebody opened it, a block or an input whose turn had come.
	Opened bool
	// Again is that it was scheduled once before, and had to wait again since.
	Again bool
}

// Changes is what the last event did to builds: empty for one that is about none.
func (r *Reader) Changes(ctx context.Context) ([]BuildChange, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("the last changes: %w", err)
	}
	var out []BuildChange
	of := map[int64][]JobChange{}
	_, err = projection.QueryAll(ctx, db, func(r *sql.Rows) (any, error) {
		var (
			build, job  int64
			was, state  string
			could, once bool
			kindOfAStep *string
		)
		if err := r.Scan(&build, &job, &was, &state, &could, &once, &kindOfAStep); err != nil {
			return nil, err //nolint:wrapcheck // QueryAll wraps it
		}
		if job == 0 {
			// One that is derived twice is told of once, from before the event to after it.
			if i := slices.IndexFunc(out, func(c BuildChange) bool { return c.Build == build }); i >= 0 {
				out[i].State = jobs.BuildState(state)
				return nil, nil //nolint:nilnil // as below
			}
			out = append(out, BuildChange{Build: build, Was: jobs.BuildState(was), State: jobs.BuildState(state)})
			return nil, nil //nolint:nilnil // it is in out
		}
		j := JobChange{Job: job, Was: jobs.State(was), State: jobs.State(state), Again: once}
		if kindOfAStep != nil {
			j.Kind = steps.Kind(*kindOfAStep)
		}
		j.Opened = could && (j.State == jobs.Unblocked || j.State == jobs.UnblockedFailed)
		of[build] = append(of[build], j)
		return nil, nil //nolint:nilnil // as above
	}, `SELECT c.build_id, c.job_id, c.was, c.state, c.was_unblockable, c.was_runnable, j.kind
		FROM state_changes c LEFT JOIN jobs j ON j.id = c.job_id ORDER BY c.id`)
	if err != nil {
		return nil, fmt.Errorf("the last changes: %w", err)
	}
	for i := range out {
		out[i].Jobs = of[out[i].Build]
	}
	return out, nil
}

// LastNamed is the last agent of an organisation, by its slug, that had a name, whether
// or not it has gone since, or orgproj.ErrNotFound.
func (r *Reader) LastNamed(ctx context.Context, organization, name string) (Agent, error) {
	return only(r.agents(ctx, conditions{[]string{`a.organization_id = (SELECT id FROM organizations WHERE slug = ?)`, `a.name = ?`}, []any{organization, name}}, projection.PageArgs{Size: 1}))
}
