package fidelity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
)

// reviewerOps are the operations card 053's mechanism is shown with:
// requesting a review and taking the request back (first through a test-only
// stub, then implemented in milestone 4). Nothing depends on a review request
// but the reads, so the lab can leave it out without breaking another act.
var reviewerOps = map[string]string{ //nolint:gochecknoglobals // a test table, never changed
	http.MethodPost:   "pulls/request-reviewers",
	http.MethodDelete: "pulls/remove-requested-reviewers",
}

// withoutReviewers is the operations table's effects without the review request writes: the
// table as it was before the twin implemented them.
func withoutReviewers() map[string][]eventlog.Type {
	out := optable.Must().Effects()
	for _, op := range reviewerOps {
		delete(out, op)
	}
	return out
}

var reviewersPath = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/\d+/requested_reviewers$`)

// unserved stands in for the twin before it implemented the review request
// writes: it answers them as the route table answers an operation it
// doesn't implement, 501 naming the operation, appending nothing.
func unserved(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		op, ok := reviewerOps[r.Method]
		if !ok || !reviewersPath.MatchString(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotImplemented)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"message": "not implemented: " + op, "documentation_url": "https://docs.github.com/rest", "status": "501", "operation": op,
		})
	})
}

// unimplementedEffects is a line for a write the twin doesn't implement.
var unimplementedEffects = map[string][]eventlog.Type{ //nolint:gochecknoglobals // a test table, never changed
	"repos/create-release": {prdomain.TypeRefUpdated},
}

// withEffects is the operations table's effects, what the twin implements, and extra.
func withEffects(extra map[string][]eventlog.Type) map[string][]eventlog.Type {
	out := optable.Must().Effects()
	maps.Copy(out, extra)
	return out
}

// replayWith replays pr-bumps against a lab that leaves out what claims
// covers, with the twin wrapped by wrap (unserved, to take operations away).
// As run's, only the writes pr-bumps sends claim their events (sent):
// updateIssue's issue_labeled mustn't take the lab's REST label acts.
func replayWith(claims map[string][]eventlog.Type, wrap func(http.Handler) http.Handler) ([]StepResult, error) {
	return replayScenarioWith(scPRBumps, claims, wrap)
}

// replayScenarioWith is replayWith on the named lab scenario.
func replayScenarioWith(name string, claims map[string][]eventlog.Type, wrap func(http.Handler) http.Handler) ([]StepResult, error) {
	plan, err := lab.NewPlan()
	if err != nil {
		return nil, fmt.Errorf("plan: %w", err)
	}
	f, err := os.Open(Scenario{Name: name}.RecordingPath(root))
	if err != nil {
		return nil, fmt.Errorf("recording: %w", err)
	}
	defer func() { _ = f.Close() }()
	rec, err := ReadRecording(f)
	if err != nil {
		return nil, err
	}
	rec.Header.Recording = name
	sf, err := loadScope(root)
	if err != nil {
		return nil, err
	}
	seed, left := plan.Without(name, claimed(sent(rec, claims, scope.NewMatcher(sf.ops))))
	world := World{
		Seed: seed, Tokens: personas(rec), JWTs: lab.JWTs(), Minted: lab.Minted(), Wrap: wrap, Feed: left,
		Implements: func(op string) bool { _, ok := claims[op]; return ok },
	}
	return Replay(context.Background(), rec, world, Area)
}

// replays holds one replay a scenario for replayed.
var replays = struct { //nolint:gochecknoglobals // a cache of a pure function's results, filled once a scenario
	sync.Mutex
	of map[string]func() ([]StepResult, error)
}{of: map[string]func() ([]StepResult, error){}}

// replayed is the named scenario replayed against the twin as it is: the
// operations table's effects and no wrapper. The replay is the same every
// time (seed and replay), so the tests that read it share one, made by the
// first to ask. Its results are shared: read them, never change them.
func replayed(name string) ([]StepResult, error) {
	replays.Lock()
	once, ok := replays.of[name]
	if !ok {
		once = sync.OnceValues(func() ([]StepResult, error) {
			return replayScenarioWith(name, optable.Must().Effects(), nil)
		})
		replays.of[name] = once
	}
	replays.Unlock()
	return once()
}

func mustReplay(t *testing.T, claims map[string][]eventlog.Type, wrap func(http.Handler) http.Handler) []StepResult {
	t.Helper()
	out, err := replayWith(claims, wrap)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// readDivergences is where the twin differs from GitHub on the read steps:
// the state the lab and the twin's writes made, as the reads see it.
func readDivergences(results []StepResult) []string {
	var out []string
	for _, r := range results {
		if r.Step.Kind != KindRead {
			continue
		}
		for _, d := range r.Divergences {
			out = append(out, fmt.Sprintf("%d %s %s", r.Step.N, d.Where, d.Kind))
		}
	}
	return out
}

func step(results []StepResult, n int) StepResult {
	for _, r := range results {
		if r.Step.N == n {
			return r
		}
	}
	return StepResult{}
}

// reviewerSteps are pr-bumps' review request (POST) and its removal (DELETE).
var reviewerSteps = []int{101, 109} //nolint:gochecknoglobals // a test table, never changed

// TestWriteMovesToReplay shows card 053's mechanism with the review request
// writes: implementing them (their lines in the effects table) moved their
// steps from the lab to the replay with no other change, and the reads see
// the same world. Telling them in both places, or in neither, fails loudly.
func TestWriteMovesToReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("replays a recording four times")
	}
	// Not implemented: the lab tells the review requests, the twin answers 501, and the
	// 501 explains the step.
	base := mustReplay(t, withoutReviewers(), unserved)
	for _, n := range reviewerSteps {
		r := step(base, n)
		if r.Step.Kind != KindWrite || len(r.Divergences) == 0 {
			t.Fatalf("step %d: kind %q, %d divergences; want a write the twin diverges on", n, r.Step.Kind, len(r.Divergences))
		}
		for _, d := range r.Divergences {
			if d.NotImplemented == "" {
				t.Errorf("step %d: %s is not explained by a 501", n, d)
			}
		}
	}
	want := readDivergences(base)

	// Implemented: the lab leaves the review requests out, the replay sends them, and
	// the twin answers as GitHub did, so the reads see the same world.
	moved, err := replayed(scPRBumps)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range reviewerSteps {
		for _, d := range step(moved, n).Divergences {
			if d.Where == "status" || d.NotImplemented != "" {
				t.Errorf("step %d, implemented: %s", n, d)
			}
		}
	}
	if got := readDivergences(moved); !slices.Equal(got, want) {
		t.Errorf("reads after moving the review requests to the replay differ:\nonly before: %v\nonly after: %v", minus(want, got), minus(got, want))
	}

	// Both: the lab still tells the requests (the effects table says
	// nothing), and the replay sends them: the recorded act comes a second
	// after the step that made it, so the lab's act is the one refused
	// (already requested), and the replay fails naming the event.
	if _, err := replayWith(withoutReviewers(), nil); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), string(prdomain.TypePRReviewRequested)) {
		t.Errorf("a review request told and sent: %v; want the replay to fail naming %s", err, prdomain.TypePRReviewRequested)
	}

	// Neither: the table says the twin makes the requests, so the lab leaves
	// them out, and the twin answers "not implemented": the replay fails
	// naming the operation.
	if _, err := replayWith(optable.Must().Effects(), unserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/request-reviewers") {
		t.Errorf("a review request told nowhere: %v; want the replay to fail naming pulls/request-reviewers", err)
	}
}

// TestWriteEffects checks the table against what the twin implements, and
// that a line for a write nothing implements fails.
func TestWriteEffects(t *testing.T) {
	if err := CheckWriteEffects(root, optable.Must().Effects()); err != nil {
		t.Error(err)
	}
	err := CheckWriteEffects(root, withEffects(unimplementedEffects))
	if !errors.Is(err, ErrWriteEffects) || !strings.Contains(err.Error(), "repos/create-release lists events but isn't an implemented write operation") {
		t.Errorf("a line for an operation the twin doesn't implement: %v", err)
	}
}

// TestImplementedWriteAnswering501 fails the replay when the table says the
// twin implements a write that the server answers "not implemented".
func TestImplementedWriteAnswering501(t *testing.T) {
	if testing.Short() {
		t.Skip("replays recordings")
	}
	_, err := run(context.Background(), root, optable.Must().Effects(), unserved)
	if !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/request-reviewers") {
		t.Errorf("run = %v; want ErrReplay naming pulls/request-reviewers", err)
	}
}

// minus is the entries of a that b doesn't have (a multiset difference).
func minus(a, b []string) []string {
	count := map[string]int{}
	for _, x := range b {
		count[x]++
	}
	var out []string
	for _, x := range a {
		if count[x] > 0 {
			count[x]--
			continue
		}
		out = append(out, x)
	}
	return out
}

// Every chapter of the lab but the setup is named for its scenario, because
// that is how a claim reaches it: the replay of a scenario leaves out the acts
// of the chapter of its name.
func TestChaptersAreScenarios(t *testing.T) {
	names := map[string]bool{}
	for _, s := range Scenarios() {
		names[s.Name] = true
	}
	for _, c := range lab.Chapters() {
		if c != lab.Setup && !names[c] {
			t.Errorf("lab chapter %q names no scenario", c)
		}
	}
}
