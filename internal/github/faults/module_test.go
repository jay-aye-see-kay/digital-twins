package faults_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestRulesInForce checks that a rule is in force once it is recorded, that
// a clear removes the rules before it.
func TestRulesInForce(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clk, err := clock.NewManual(t0)
	if err != nil {
		t.Fatal(err)
	}
	s := domainstest.New(t, clk, faults.Module())
	r := faults.NewReader(s.Rows)

	rule := func(path string) faults.FaultScripted {
		return faults.FaultScripted{Path: path, Effect: faults.BadGateway}
	}
	ids := func() []int64 {
		t.Helper()
		rules, err := r.Rules(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int64, 0, len(rules))
		for _, x := range rules {
			out = append(out, x.ID)
		}
		return out
	}
	for _, d := range []write.Draft{
		{Actor: "twin", Payload: rule("/a")},
		{Actor: "twin", Payload: rule("/b")},
		{Actor: "twin", Payload: faults.FaultsCleared{}},
	} {
		if _, err := s.Tell(d); err != nil {
			t.Fatal(err)
		}
	}
	if got := ids(); len(got) != 0 {
		t.Errorf("after the clear: %v", got)
	}
	if _, err := s.Tell(write.Draft{Actor: "twin", At: t0.Add(time.Minute), Payload: rule("/later")}); err != nil {
		t.Fatal(err)
	}
	got := ids()
	if len(got) != 1 || got[0] != 4 {
		t.Errorf("the rule after the clear: %v", got)
	}
	rules, err := r.Rules(t.Context())
	if err != nil || rules[0].Path != "/later" || !rules[0].At.Equal(t0.Add(time.Minute)) {
		t.Errorf("rule %+v: %v", rules, err)
	}
}
