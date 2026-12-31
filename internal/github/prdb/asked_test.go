package prdb_test

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestAskedAfterEveryWriteScansLittle: what is asked after every write, whatever it was, reads no
// table from end to end but those whose rows go again: what is owed, what waits, what runs.
func TestAskedAfterEveryWriteScansLittle(t *testing.T) {
	t.Parallel()
	brief := map[string]bool{ // steps of the plans, with the tables' names in the queries
		"am": true, "e": true, "meta": true, "owed": true, "w": true, // auto-merges, queue entries, what is owed
		"d USING INDEX deployments_inactive_next": true, "held_runs USING COVERING INDEX held_runs_due": true, "r USING INDEX running_acts": true,
		"n": true, "up": true, "branch_layer_queues": true, "CONSTANT ROW": true, // parts of a query, and a view
		"j VIRTUAL TABLE INDEX 1:": true, "json_each VIRTUAL TABLE INDEX 1:": true,
	}
	writes, err := prtest.Story(time.Second).Writes()
	if err != nil {
		t.Fatal(err)
	}
	w := prtest.New(t)
	asked := map[string]int{}
	module := prdb.Module()
	w.RedoEach(writes, func(write.Write) {
		if err := w.Rows.Ask(context.Background(), func(db statedb.DB) error {
			statedb.Watch(db, func(query string, args []any) { asked[query] = len(args) })
			defer statedb.Watch(db, nil)
			for _, asks := range module.FollowUps {
				asks(db, func(write.Draft) bool { return true })
			}
			for _, asks := range module.Deadlines {
				asks(db, time.Time{}, func(time.Time, func() write.Draft) bool { return true })
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if len(asked) < 30 {
		t.Fatalf("only %d queries were asked", len(asked))
	}
	for _, query := range slices.Sorted(maps.Keys(asked)) {
		if err := w.Rows.Ask(context.Background(), func(db statedb.DB) error {
			for _, step := range statedb.All(db, func(row *sql.Rows) (step string, err error) {
				var id, parent, unused int
				return step, row.Scan(&id, &parent, &unused, &step)
			}, `EXPLAIN QUERY PLAN `+query, make([]any, asked[query])...) {
				if of, ok := strings.CutPrefix(step, "SCAN "); ok && !brief[of] {
					t.Errorf("%s: %s", step, query)
				}
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	}
}

// TestKeptJobsAreTheRows: what is kept of the jobs of the runs that aren't over is what their rows say,
// after each write of the story, and once a job's deployment is gone, which no row of the job says.
func TestKeptJobsAreTheRows(t *testing.T) {
	t.Parallel()
	gone := gateStory()
	api := gone.Repo("acme/api")
	api.Workflow(ciFile, "CI").By("bob").PlansJobs(prdomain.PlannedJob{Key: "ship", Environment: &prdomain.JobEnvironment{Name: "docs"}}).
		Run(api.RefSHA("feature"), "push").Job("ship").Starts()
	gone.Do("alice", prdomain.DeploymentDeleted{Repo: "acme/api", Deployment: deploymentOf(t, gone)})
	for _, told := range []*story.World{prtest.Story(time.Second), gone} {
		w := prtest.New(t)
		w.RedoEach(mustWrites(t, told), func(wr write.Write) {
			if err := w.Rows.Ask(context.Background(), prdb.CheckKeptJobs); err != nil {
				t.Fatalf("after event %d (%s): %v", wr.Seq, wr.Type(), err)
			}
		})
	}
}

// deploymentOf is the last deployment of a story.
func deploymentOf(t *testing.T, w *story.World) (id int64) {
	t.Helper()
	all, err := w.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, wr := range all {
		if _, ok := wr.Payload.(prdomain.DeploymentCreated); ok {
			id = wr.Seq
		}
	}
	return id
}

// TestGatesLeaveOutWhatCannotMatter: a gate that doesn't read the jobs that passed and that nobody requires
// is that of all that is reported.
func TestGatesLeaveOutWhatCannotMatter(t *testing.T) {
	t.Parallel()
	required := 0
	w := prtest.New(t)
	w.RedoEach(mustWrites(t, prtest.Story(time.Second)), func(wr write.Write) {
		if err := w.Rows.Ask(context.Background(), func(db statedb.DB) error {
			n, err := prdb.CheckGates(db)
			required += n
			return err
		}); err != nil {
			t.Fatalf("after event %d (%s): %v", wr.Seq, wr.Type(), err)
		}
	})
	if required < 500 {
		t.Errorf("only %d required checks were asked for", required)
	}
}
