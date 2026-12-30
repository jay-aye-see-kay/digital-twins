package buildproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// BuildChange is what a write did to a build.
type BuildChange struct {
	Build int64
	// Was is empty for a build that is new, and is State if the write left it.
	Was, State jobs.BuildState
	// Jobs are those that are another than they were, in the build's order.
	Jobs []JobChange
}

// JobChange is what a write did to a job.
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

// Changes is what the last write did to builds, by its number: empty for one that is about
// none.
func (r *Reader) Changes(ctx context.Context, seq int64) ([]BuildChange, error) {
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
		FROM state_changes c LEFT JOIN jobs j ON j.id = c.job_id WHERE c.seq = ? ORDER BY c.id`, seq)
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
