package fidelity

import "testing"

func TestWholeRequests(t *testing.T) {
	t.Parallel()
	// One failed field misses the request even on a very large page. A
	// pruned response must never turn into an exact match, even if all
	// compared values match. Two unsupported fields still cost one request.
	var s Score
	for _, r := range []StepResult{
		{Compared: 1},
		{Compared: 2, Divergences: []Divergence{{Values: 1, Cause: causeBudgets}}},
		{Compared: 10000, Divergences: []Divergence{{Values: 1, Cause: causeAsync}}},
		{Compared: 1, Unsupported: true},
		{Compared: 2, Divergences: []Divergence{{Values: 1, NotImplemented: "a"}, {Values: 1, NotImplemented: "b"}}},
		{Compared: 1, Divergences: []Divergence{{Values: 1}}},
	} {
		s = s.with(r)
	}
	if s.Steps != 6 || s.Exact != 1 || s.Accepted != 2 || s.Unsupported != 2 || s.Diverged != 5 {
		t.Fatalf("request and value counts: %+v", s)
	}
}
