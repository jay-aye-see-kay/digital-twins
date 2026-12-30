package prproj_test

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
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
	events, err := prtest.Story(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	w := prtest.New(t)
	asked := map[string]int{}
	module := prproj.New()
	w.ReplayEach(events, func(eventlog.Event) {
		tr := readtrace.New()
		w.Proj.Trace(tr)
		defer w.Proj.Trace(nil)
		if err := w.Proj.Ask(context.Background(), func(db projection.DB) error {
			for _, asks := range module.FollowUps {
				asks(db, func(eventlog.Draft) bool { return true })
			}
			for _, asks := range module.Deadlines {
				asks(db, time.Time{}, func(time.Time, func() eventlog.Draft) bool { return true })
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, r := range tr.Reads() {
			asked[r.Query] = len(r.Args)
		}
	})
	if len(asked) < 30 {
		t.Fatalf("only %d queries were asked", len(asked))
	}
	for _, query := range slices.Sorted(maps.Keys(asked)) {
		if err := w.Proj.Ask(context.Background(), func(db projection.DB) error {
			for _, step := range projection.All(db, func(row *sql.Rows) (step string, err error) {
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
