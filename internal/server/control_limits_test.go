package server

import (
	"net/http"
	"strings"
	"testing"
)

// TestLimits (card 076): GET /_twin/limits is GitHub's, a
// null rate limit, until the harness sets one; POST appends one invitation_limits_set, keeping what it leaves
// out, and the domain refuses a bad one.
func TestLimits(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	get := func(want string) {
		t.Helper()
		if r := f.do(http.MethodGet, "/_twin/limits", "", ""); r.status != http.StatusOK || r.body != want {
			t.Errorf("get: %d %s, want %s", r.status, r.body, want)
		}
	}
	get(`{"invitation_rate_limit":null,"invitation_lifetime":604800}`)
	r := f.do(http.MethodPost, "/_twin/limits", "", `{"invitation_rate_limit":3}`)
	if r.status != http.StatusOK || !strings.Contains(r.body, `"type":"invitation_limits_set"`) {
		t.Fatalf("set: %d %s", r.status, r.body)
	}
	get(`{"invitation_rate_limit":3,"invitation_lifetime":604800}`)
	if r := f.do(http.MethodPost, "/_twin/limits", "", `{"invitation_lifetime":0}`); r.status != http.StatusOK {
		t.Fatalf("set the lifetime: %d %s", r.status, r.body)
	}
	get(`{"invitation_rate_limit":3,"invitation_lifetime":0}`)
	for _, body := range []string{`{}`, `{"invitation_rate_limit":-1}`, `{"invitation_lifetime":-1}`, `{"limit":3}`, `nope`} {
		if r := f.do(http.MethodPost, "/_twin/limits", "", body); r.status < 400 || r.status >= 500 {
			t.Errorf("%s: %d %s, want a 4xx", body, r.status, r.body)
		}
	}
	get(`{"invitation_rate_limit":3,"invitation_lifetime":0}`)
}
