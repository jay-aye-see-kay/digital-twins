package fidelity

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TestDeclarationsNameSteps holds every declaration to the scope rule: it
// names its steps, or says why its cause is at every step and is about no
// time or order.
func TestDeclarationsNameSteps(t *testing.T) {
	t.Parallel()
	for _, d := range Declarations() {
		if err := d.CheckScope(); err != nil {
			t.Error(err)
		}
	}
	for _, tc := range []struct {
		name string
		d    Declared
		ok   bool
	}{
		{"steps", Declared{Scenario: "s", Steps: []int{3}, Kind: DivOrder}, true},
		{"from a step", Declared{Scenario: "s", FromStep: 3}, true},
		{"no steps, no reason", Declared{Scenario: "s", Where: "body.size", Kind: DivValue}, false},
		{"any step", Declared{Where: "body.size", Kind: DivValue, AnyStep: "why"}, true},
		{"any step, any value", Declared{Scenario: "s", AnyStep: "why"}, false},
		{"any step, a time", Declared{Scenario: "s", Where: "body.pushed_at", Kind: DivOrder, AnyStep: "why"}, false},
		{"any step, an order", Declared{Scenario: "s", Where: "body[*]", Kind: DivTieOrder, AnyStep: "why"}, false},
		{"both", Declared{Scenario: "s", Steps: []int{3}, AnyStep: "why"}, false},
	} {
		if err := tc.d.CheckScope(); (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrScope)) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

// TestContentsWriteExplainsOnlyItsSteps is card 285's case: pushed_at out of
// order on a read after a repository's creation (new-repos 003, 004 and 016)
// is no contents write's second, and no declaration explains it. The read
// after the write (054) is still explained.
func TestContentsWriteExplainsOnlyItsSteps(t *testing.T) {
	t.Parallel()
	decls := Declarations()
	cause := func(step int, where string) string {
		v := Divergence{Scenario: scNewRepos, Step: step, Request: "GET /repos/ghtwin-lab/cap-empty", Where: where, Kind: DivOrder}
		for _, d := range decls {
			if d.matches(v) {
				return d.Cause
			}
		}
		return ""
	}
	for _, step := range []int{3, 4, 16} {
		for _, where := range []string{"body.pushed_at", "body.updated_at", "header last-modified"} {
			if c := cause(step, where); c != "" {
				t.Errorf("new-repos %03d %s out of order is explained by %q", step, where, c)
			}
		}
	}
	if c := cause(54, "body.pushed_at"); c != causeWriteSecond {
		t.Errorf("new-repos 054 body.pushed_at: explained by %q", c)
	}
}

// TestEarly checks which steps the replay sends before GitHub's answer, and
// that the report counts them.
func TestEarly(t *testing.T) {
	t.Parallel()
	step := func(n int, method, path string, status int) Step {
		return Step{N: n, At: "2026-12-02T04:03:59Z", Request: StepRequest{Method: method, Path: path}, Response: StepResponse{Status: status}}
	}
	created := step(2, http.MethodPost, "/orgs/ghtwin-lab/repos", http.StatusCreated)
	for _, tc := range []struct {
		s    Step
		want time.Duration
	}{
		{created, orgdomain.SetupTime},
		{step(3, http.MethodPost, "/user/repos", http.StatusCreated), orgdomain.SetupTime},
		{step(4, http.MethodPost, "/orgs/ghtwin-lab/repos", http.StatusUnprocessableEntity), 0},
		{step(5, http.MethodGet, "/orgs/ghtwin-lab/repos", http.StatusOK), 0},
		{step(6, http.MethodPost, "/repos/ghtwin-lab/a/forks", http.StatusAccepted), 0},
	} {
		at, err := sentAt(tc.s)
		if err != nil {
			t.Fatal(err)
		}
		answered, _ := time.Parse(time.RFC3339, tc.s.At)
		if early(tc.s) != tc.want || answered.Sub(at) != tc.want {
			t.Errorf("%s %s %d: early %s, sent %s before", tc.s.Request.Method, tc.s.Request.Path, tc.s.Response.Status, early(tc.s), answered.Sub(at))
		}
	}
	rep := &Report{Scenarios: []ScenarioResult{{
		Scenario: Scenario{Name: "s"},
		Steps:    []StepResult{{Step: created, Early: early(created)}, {Step: step(7, http.MethodGet, "/user", http.StatusOK)}},
	}}}
	var text strings.Builder
	rep.WriteText(&text)
	if want := "sent early: 1 steps, each a repository's creation over REST, 2s before GitHub's answer"; !strings.Contains(text.String(), want) {
		t.Errorf("the report lacks %q:\n%s", want, text.String())
	}
	if want := "): s: 2\n"; !strings.Contains(text.String(), want) {
		t.Errorf("the report lacks the step:\n%s", text.String())
	}
}

// TestWriteDeclarations checks the listing: each declaration with the steps
// it explained by scenario, and the ones that name no steps marked.
func TestWriteDeclarations(t *testing.T) {
	t.Parallel()
	rep := &Report{
		Declared: []Declared{
			{Cause: "a", Scenario: "s", Steps: []int{3, 9}},
			{Cause: "b", Where: "body.size", Kind: DivValue, AnyStep: "every size"},
		},
		Explained: [][]StepRef{{{"s", 3}, {"s", 9}}, {{"s", 2}, {"t", 4}, {"t", 5}}},
	}
	var text strings.Builder
	rep.WriteDeclarations(&text)
	want := "  a (scenario=s steps=[3 9])\n" +
		"    s: 3 9\n" +
		"~ b (where=body.size kind=value any step)\n" +
		"    any step: every size\n" +
		"    s: 2\n" +
		"    t: 4 5\n" +
		"\n2 declarations, 1 name no steps (~)\n"
	if text.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", text.String(), want)
	}
}
