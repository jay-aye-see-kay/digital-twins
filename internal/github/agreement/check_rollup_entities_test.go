package agreement

import "testing"

func TestCheckRollupRESTOracle(t *testing.T) {
	t.Parallel()
	completed := func(conclusion string) fact {
		return fact{"status": "COMPLETED", "conclusion": conclusion}
	}
	queued := fact{"status": "QUEUED", "conclusion": nil}
	for _, tc := range []struct {
		name           string
		statuses, runs []fact
		want           string
	}{
		{name: "incomplete run", statuses: []fact{{"state": "SUCCESS"}}, runs: []fact{queued}, want: "PENDING"},
		{name: "completed run fails despite pending status", statuses: []fact{{"state": "PENDING"}}, runs: []fact{completed("TIMED_OUT")}, want: "FAILURE"},
		{name: "neutral and skipped pass", runs: []fact{completed("NEUTRAL"), completed("SKIPPED")}, want: "SUCCESS"},
		{name: "error not folded into failure", statuses: []fact{{"state": "ERROR"}}, runs: []fact{queued}, want: "ERROR"},
		{name: "undecided error versus failure", statuses: []fact{{"state": "ERROR"}}, runs: []fact{completed("FAILURE")}, want: string(notImplemented)},
		{name: "deciding stale refused", runs: []fact{completed("STALE")}, want: string(notImplemented)},
		{name: "irrelevant stale", statuses: []fact{{"state": "FAILURE"}}, runs: []fact{completed("STALE")}, want: "FAILURE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := rollupStateFromREST(tc.statuses, tc.runs); got != tc.want {
				t.Errorf("state = %s, want %s", got, tc.want)
			}
		})
	}

	got := restRollupSummary([]fact{{"state": "SUCCESS"}}, []fact{queued, completed("SUCCESS"), completed("SUCCESS")})
	want := fact{
		"statusContextCount": float64(1), "checkRunCount": float64(3),
		"statusContextCountsByState": fact{"SUCCESS": float64(1)},
		"checkRunCountsByState":      fact{"QUEUED": float64(1), "SUCCESS": float64(2)},
	}
	if d := diffFacts(want, got); d != "" {
		t.Error(d)
	}
}
