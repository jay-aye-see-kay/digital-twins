package fidelity

import (
	"errors"
	"net/http"
	"testing"
)

// The twin writes api.github.com into its URLs (a redirect's Location), so
// the replay's client refuses any other host: it never calls GitHub.
func TestReplayStaysOffline(t *testing.T) {
	t.Parallel()
	called := false
	tr := twinOnly{hosts: []string{"127.0.0.1:1"}, next: roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, nil //nolint:nilnil // never reached
	})}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.github.com/organizations/1/public_members/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrOffline) || called {
		t.Errorf("RoundTrip = %v, called %v; want ErrOffline", err, called)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A step RefusedWrites names passes while the twin refuses it, and fails once
// it is answered; any other refusal of an implemented write fails.
func TestRefusedWrites(t *testing.T) {
	t.Parallel()
	r := &replayer{implements: func(string) bool { return true }, refused: map[int]string{2: "why"}}
	step := func(n int, unsupported bool) StepResult {
		res := StepResult{Step: Step{N: n}, Unsupported: unsupported}
		if unsupported {
			res.Divergences = []Divergence{{NotImplemented: "repos/update-branch-protection"}}
		}
		return res
	}
	for _, c := range []struct {
		res StepResult
		ok  bool
	}{{step(1, false), true}, {step(1, true), false}, {step(2, true), true}, {step(2, false), false}} {
		if err := r.checkImplemented(c.res); (err == nil) != c.ok || err != nil && !errors.Is(err, ErrReplay) {
			t.Errorf("step %d, unsupported %t: %v", c.res.Step.N, c.res.Unsupported, err)
		}
	}
}
