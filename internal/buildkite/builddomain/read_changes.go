package builddomain

import (
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
func Changes(db statedb.DB, seq int64) (all []BuildChange) {
	type row struct {
		build int64
		JobChange
	}
	of := map[int64][]JobChange{}
	for _, c := range statedb.All(db, func(r *sql.Rows) (c row, err error) {
		var could bool
		err = r.Scan(&c.build, &c.Job, &c.Was, &c.State, &could, &c.Again, &c.Kind)
		c.Opened = could && (c.State == jobs.Unblocked || c.State == jobs.UnblockedFailed)
		return c, err
	}, `SELECT c.build_id, c.job_id, c.was, c.state, c.was_unblockable, c.was_runnable, coalesce(j.kind, '')
		FROM state_changes c LEFT JOIN jobs j ON j.id = c.job_id WHERE c.seq = ? ORDER BY c.id`, seq) {
		if c.Job == 0 {
			all = append(all, BuildChange{Build: c.build, Was: jobs.BuildState(c.Was), State: jobs.BuildState(c.State)})
			continue
		}
		of[c.build] = append(of[c.build], c.JobChange)
	}
	for i := range all {
		all[i].Jobs = of[all[i].Build]
	}
	return all
}
