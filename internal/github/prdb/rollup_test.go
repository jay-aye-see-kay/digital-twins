package prdb_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
)

// TestRollupReads (card 142): the rollup of checkRunWorld's head is the
// latest run of each name in each suite (the rerun hides build), newest
// first, after the statuses' latest per context; the counts are by state;
// a commit with nothing reported is empty.
func TestRollupReads(t *testing.T) {
	t.Parallel()
	x := tellCheckRunWorld()
	api := x.w.Repo("acme/api").By("bob")
	api.Status(x.sha, "ci/lint").Pending()
	api.Status(x.sha, "CI/LINT").Error()
	api.Status(x.sha, "ci/docs").Success()
	mainSHA := api.RefSHA("main")
	writes, err := x.w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	w.redo(writes, nil)
	r := prdb.NewReader(w.state, orgdb.NewReader(w.state))
	apiID := repoID(t, w, "acme/api")

	ru, err := r.Rollup(t.Context(), "carol", apiID, x.sha)
	if err != nil {
		t.Fatal(err)
	}
	if ru.Empty() || !sameIDs(runIDs(ru.Runs), x.lone.ID(), x.other.ID(), x.lint.ID(), x.rerun.ID()) {
		t.Errorf("runs %v", runIDs(ru.Runs))
	}
	if got, want := contextNames(ru), "status ci/docs,status CI/LINT,run lone,run build,run lint,run build"; got != want {
		t.Errorf("contexts %s, want %s", got, want)
	}
	runs := ru.RunCountsByState()
	if got := counts(runs); len(got) != 4 || got["queued"] != 1 || got["in_progress"] != 1 || got["neutral"] != 1 || got["success"] != 1 {
		t.Errorf("run counts %+v", runs)
	}
	if runs[0].State != "in_progress" || runs[3].State != "success" {
		t.Errorf("run counts in the enum's order: %+v", runs)
	}
	if got := counts(ru.StatusCountsByState()); len(got) != 2 || got["error"] != 1 || got["success"] != 1 {
		t.Errorf("status counts %+v", ru.StatusCountsByState())
	}
	if st, err := ru.State(); err != nil || st != prdb.RollupError {
		t.Errorf("state %q, %v; want error (an error status, runs pending)", st, err)
	}

	empty, err := r.Rollup(t.Context(), "carol", apiID, mainSHA)
	if err != nil || !empty.Empty() {
		t.Errorf("a commit with nothing reported: %+v, %v", empty, err)
	}
	if _, err := r.Rollup(t.Context(), "carol", repoID(t, w, "acme/ops"), x.opsSHA); !errors.Is(err, prdb.ErrNotFound) {
		t.Errorf("a private repository's rollup: %v, want ErrNotFound", err)
	}

}

// contextNames are a rollup's contexts, a status's context or a run's name.
func contextNames(ru prdb.Rollup) string {
	out := []string{}
	for _, c := range ru.Contexts() {
		if c.Status != nil {
			out = append(out, "status "+c.Status.Context)
		} else {
			out = append(out, "run "+c.Run.Name)
		}
	}
	return strings.Join(out, ",")
}

// counts are counts by state as a map.
func counts(cs []prdb.StateCount) map[string]int {
	m := map[string]int{}
	for _, c := range cs {
		m[c.State] = c.Count
	}
	return m
}

// TestStatusByID (card 142): a status by its ID for node(id:), superseded
// or not, and nothing for another kind's ID.
func TestStatusByID(t *testing.T) {
	t.Parallel()
	x := tellCheckRunWorld()
	api := x.w.Repo("acme/api").By("bob")
	api.Status(x.sha, "ci/lint").Pending()
	api.Status(x.sha, "CI/LINT").Error()
	writes, err := x.w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	w.redo(writes, nil)
	r := prdb.NewReader(w.state, orgdb.NewReader(w.state))
	apiID := repoID(t, w, "acme/api")
	ru, err := r.Rollup(t.Context(), "carol", apiID, x.sha)
	if err != nil || len(ru.Statuses) != 1 {
		t.Fatalf("rollup %+v, %v", ru, err)
	}
	st, err := r.StatusByID(t.Context(), "carol", apiID, ru.Statuses[0].ID)
	if err != nil || st.Context != "CI/LINT" || st.SHA != x.sha {
		t.Errorf("StatusByID: %+v, %v", st, err)
	}
	superseded := ru.Statuses[0].ID - 1 // ci/lint's pending, posted just before
	if old, err := r.StatusByID(t.Context(), "carol", apiID, superseded); err != nil || old.State != prdomain.StatusPending {
		t.Errorf("a superseded status by ID: %+v, %v", old, err)
	}
	if _, err := r.StatusByID(t.Context(), "carol", apiID, x.build.ID()); !errors.Is(err, prdb.ErrNotFound) {
		t.Errorf("a run's ID as a status's: %v, want ErrNotFound", err)
	}
}

// TestRollupState (card 142): the documented rule, and the cases it doesn't
// settle refused (ErrRollupState) rather than guessed.
func TestRollupState(t *testing.T) {
	t.Parallel()
	status := func(s prdomain.StatusState) prdb.Status { return prdb.Status{State: s, Context: string(s)} }
	run := func(s prdomain.CheckStatus, c prdomain.CheckConclusion) prdb.CheckRun {
		return prdb.CheckRun{Status: s, Conclusion: c}
	}
	done := func(c prdomain.CheckConclusion) prdb.CheckRun { return run(prdomain.CheckCompleted, c) }
	cases := []struct {
		name     string
		statuses []prdb.Status
		runs     []prdb.CheckRun
		want     prdb.RollupState
		refused  bool
	}{
		{"one success", []prdb.Status{status(prdomain.StatusSuccess)}, nil, prdb.RollupSuccess, false},
		{"a pending status", []prdb.Status{status(prdomain.StatusSuccess), status(prdomain.StatusPending)}, nil, prdb.RollupPending, false},
		{"a failure status", []prdb.Status{status(prdomain.StatusPending), status(prdomain.StatusFailure)}, nil, prdb.RollupFailure, false},
		{"an error status", []prdb.Status{status(prdomain.StatusPending), status(prdomain.StatusError)}, nil, prdb.RollupError, false},
		{"error beside failure", []prdb.Status{status(prdomain.StatusError), status(prdomain.StatusFailure)}, nil, "", true},
		{"error beside a failing run", []prdb.Status{status(prdomain.StatusError)}, []prdb.CheckRun{done(prdomain.ConclusionTimedOut)}, "", true},
		{"a queued run", nil, []prdb.CheckRun{done(prdomain.ConclusionSuccess), run(prdomain.CheckQueued, "")}, prdb.RollupPending, false},
		{"an in-progress run", nil, []prdb.CheckRun{run(prdomain.CheckInProgress, "")}, prdb.RollupPending, false},
		{"neutral and skipped pass", nil, []prdb.CheckRun{done(prdomain.ConclusionNeutral), done(prdomain.ConclusionSkipped), done(prdomain.ConclusionSuccess)}, prdb.RollupSuccess, false},
		{"failure", nil, []prdb.CheckRun{done(prdomain.ConclusionFailure), run(prdomain.CheckQueued, "")}, prdb.RollupFailure, false},
		{"cancelled", nil, []prdb.CheckRun{done(prdomain.ConclusionCancelled)}, prdb.RollupFailure, false},
		{"action required", nil, []prdb.CheckRun{done(prdomain.ConclusionActionRequired)}, prdb.RollupFailure, false},
		{"startup failure", nil, []prdb.CheckRun{done(prdomain.ConclusionStartupFailure)}, prdb.RollupFailure, false},
		{"a run fails beside a failure status", []prdb.Status{status(prdomain.StatusFailure)}, []prdb.CheckRun{done(prdomain.ConclusionFailure)}, prdb.RollupFailure, false},
		{"stale beside a failure", nil, []prdb.CheckRun{done(prdomain.ConclusionStale), done(prdomain.ConclusionFailure)}, prdb.RollupFailure, false},
		{"stale alone", nil, []prdb.CheckRun{done(prdomain.ConclusionStale), done(prdomain.ConclusionSuccess)}, "", true},
		{"stale beside a pending", []prdb.Status{status(prdomain.StatusPending)}, []prdb.CheckRun{done(prdomain.ConclusionStale)}, "", true},
		{"stale beside an error", []prdb.Status{status(prdomain.StatusError)}, []prdb.CheckRun{done(prdomain.ConclusionStale)}, "", true},
		{"empty", nil, nil, "", true},
	}
	for _, c := range cases {
		got, err := prdb.Rollup{Statuses: c.statuses, Runs: c.runs}.State()
		switch {
		case c.refused && !errors.Is(err, prdb.ErrRollupState):
			t.Errorf("%s: %q, %v; want ErrRollupState", c.name, got, err)
		case c.refused && !errors.Is(err, prdb.ErrUnmodelled):
			t.Errorf("%s: %v doesn't wrap ErrUnmodelled", c.name, err)
		case !c.refused && (err != nil || got != c.want):
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}
