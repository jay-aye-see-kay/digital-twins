package pipedomain

import (
	"database/sql"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Buildable is what of a pipeline, as it is, decides whether it can be built and what
// a build of it is.
type Buildable struct {
	Archived      bool
	Configuration string
	// Branches is the pipeline's own filter of branches, or nil.
	Branches *string
	// BuildBranches is that builds of branches aren't turned off, and Filtered that
	// the pipeline has a condition for them.
	BuildBranches, Filtered bool
	// SkipQueued and CancelRunning are what a new build does to earlier ones of its
	// branch.
	SkipQueued, CancelRunning Intermediate
	// NoRebuilds is that its builds can't be rebuilt.
	NoRebuilds bool
	Timeouts   Timeouts
	Dispatch
}

// Timeouts are how long a command may run, in minutes: 0 is that nothing says.
type Timeouts struct {
	Default int // of one that says nothing itself
	Maximum int // of any
}

// Over is the timeouts of a pipeline over its organisation's: "step-level timeout →
// pipeline default → organization default", and no more than either maximum.
func (t Timeouts) Over(o Timeouts) Timeouts {
	if t.Default == 0 {
		t.Default = o.Default
	}
	if t.Maximum == 0 || o.Maximum > 0 && o.Maximum < t.Maximum {
		t.Maximum = o.Maximum
	}
	return t
}

// Of is the timeout of a command whose step has one of its own, or 0: "any command step
// without a timeout or with a timeout greater than this value will be set to this value".
func (t Timeouts) Of(own int) int {
	if own == 0 {
		own = t.Default
	}
	if own == 0 || t.Maximum > 0 && own > t.Maximum {
		own = t.Maximum
	}
	return own
}

// Dispatch is where the jobs of a pipeline go.
type Dispatch struct {
	// Clustered is that the pipeline is in a cluster, which has Queues, by their keys,
	// each with whether its dispatch is paused, and maybe a DefaultQueue.
	Clustered    bool
	Queues       map[string]bool
	DefaultQueue string
}

// Replaces says whether a new build does something to earlier ones, so that whoever
// asks has to know of them.
func (b Buildable) Replaces() bool { return b.SkipQueued.On || b.CancelRunning.On }

// Intermediate is one of the two settings for the builds that a newer one replaces.
type Intermediate struct {
	On       bool
	Branches *string // which it is for, or nil for all
}

// For says whether the setting is on for a branch.
func (i Intermediate) For(branch string) bool { return i.On && MatchBranch(i.Branches, branch) }

// Builds is what the settings say of builds: whether those of branches are made at
// all, and whether a condition is asked first.
func (s Settings) Builds() (branches, filtered bool) {
	return s["build_branches"] != false, s["filter_enabled"] == true
}

// MatchBranch says whether a branch is one that a filter is for, such as
// "main features/* !features/beta": "any positive pattern must match, and every
// negative pattern must not match". None is for every branch
// (docs/buildkite.md, B70).
func MatchBranch(filter *string, branch string) bool {
	if filter == nil {
		return true
	}
	wanted, found := false, false
	for pattern := range strings.FieldsSeq(*filter) {
		if not, negative := strings.CutPrefix(pattern, "!"); negative {
			if matchPattern(not, branch) {
				return false
			}
			continue
		}
		wanted, found = true, found || matchPattern(pattern, branch)
	}
	return found || !wanted
}

// matchPattern has * for any text, a slash in it too, and nothing else special.
func matchPattern(pattern, branch string) bool {
	parts := strings.Split(pattern, "*")
	first, last := parts[0], parts[len(parts)-1]
	if len(parts) == 1 {
		return pattern == branch
	}
	rest, ok := strings.CutPrefix(branch, first)
	if !ok {
		return false
	}
	if rest, ok = strings.CutSuffix(rest, last); !ok {
		return false
	}
	for _, part := range parts[1 : len(parts)-1] {
		_, after, ok := strings.Cut(rest, part)
		if !ok {
			return false
		}
		rest = after
	}
	return true
}

// BuildableOf is a pipeline as it is, by its ID.
func BuildableOf(db projection.DB, id int64) (b Buildable) {
	var (
		settings Settings
		cluster  *int64
	)
	db.Get(`SELECT configuration, archived_at IS NOT NULL, branch_configuration, skip_queued_branch_builds, skip_queued_branch_builds_filter,
			cancel_running_branch_builds, cancel_running_branch_builds_filter, provider_settings, cluster_id,
			NOT allow_rebuilds, coalesce(default_command_step_timeout, 0), coalesce(maximum_command_step_timeout, 0) FROM pipelines WHERE id = ?`, []any{id},
		&b.Configuration, &b.Archived, &b.Branches, &b.SkipQueued.On, &b.SkipQueued.Branches, &b.CancelRunning.On, &b.CancelRunning.Branches,
		projection.ScanJSON(&settings), &cluster, &b.NoRebuilds, &b.Timeouts.Default, &b.Timeouts.Maximum)
	b.BuildBranches, b.Filtered = settings.Builds()
	b.Dispatch = DispatchIn(db, cluster)
	return b
}

// DispatchIn is where jobs go in a cluster, by its ID, or in none, by nil.
func DispatchIn(db projection.DB, cluster *int64) Dispatch {
	if cluster == nil {
		return Dispatch{}
	}
	out := Dispatch{Clustered: true, Queues: map[string]bool{}}
	projection.All(db, func(row *sql.Rows) (key string, err error) {
		var paused, first bool
		err = row.Scan(&key, &paused, &first)
		if out.Queues[key] = paused; first {
			out.DefaultQueue = key
		}
		return key, err //nolint:wrapcheck // All says what it is of
	}, `SELECT q.key, q.paused_at IS NOT NULL, coalesce(q.id = c.default_queue_id, 0) FROM queues q JOIN clusters c ON c.id = q.cluster_id WHERE c.id = ?`, *cluster)
	return out
}
