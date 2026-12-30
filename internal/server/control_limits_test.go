package server

import (
	"net/http"
	"testing"
)

// TestLimits (card 076): GET /__control/invitation-limits is GitHub's, a
// null rate limit, until the harness sets one; PUT keeps what it leaves
// out, and the domain refuses a bad one.
func TestLimits(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	get := func(want string) {
		t.Helper()
		if r := f.do(http.MethodGet, "/__control/invitation-limits", "", ""); r.status != http.StatusOK || r.body != want {
			t.Errorf("get: %d %s, want %s", r.status, r.body, want)
		}
	}
	get(`{"invitation_rate_limit":null,"invitation_lifetime":604800}`)
	r := f.do(http.MethodPut, "/__control/invitation-limits", "", `{"invitation_rate_limit":3}`)
	if r.status != http.StatusOK || r.body != `{"invitation_rate_limit":3,"invitation_lifetime":604800}` {
		t.Fatalf("set: %d %s", r.status, r.body)
	}
	get(`{"invitation_rate_limit":3,"invitation_lifetime":604800}`)
	if r := f.do(http.MethodPut, "/__control/invitation-limits", "", `{"invitation_lifetime":0}`); r.status != http.StatusOK {
		t.Fatalf("set the lifetime: %d %s", r.status, r.body)
	}
	get(`{"invitation_rate_limit":3,"invitation_lifetime":0}`)
	for _, body := range []string{`{}`, `{"invitation_rate_limit":-1}`, `{"invitation_lifetime":-1}`, `{"limit":3}`, `nope`} {
		if r := f.do(http.MethodPut, "/__control/invitation-limits", "", body); r.status < 400 || r.status >= 500 {
			t.Errorf("%s: %d %s, want a 4xx", body, r.status, r.body)
		}
	}
	get(`{"invitation_rate_limit":3,"invitation_lifetime":0}`)
}

// TestRateLimitsOff: with the limits off a request spends nothing, whoever's it is, and on again
// every budget is full. What a fault rule says of one stands.
func TestRateLimitsOff(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	const path, off, on = "/__control/rate-limits", `{"enabled":false}`, `{"enabled":true}`
	set := func(body string) {
		t.Helper()
		for _, method := range []string{http.MethodPut, http.MethodGet} {
			if r := f.do(method, path, "", body); r.status != http.StatusOK || r.body != body {
				t.Errorf("%s %s: %d %s", method, body, r.status, r.body)
			}
		}
	}
	ask := func(times, status int, left string) {
		t.Helper()
		var r reply
		for range times {
			r = f.do(http.MethodGet, "/users/alice", "", "")
		}
		if got := r.header.Get("X-Ratelimit-Remaining"); r.status != status || got != left {
			t.Errorf("%d requests more: %d with %s left, want %d with %s", times, r.status, got, status, left)
		}
	}
	ask(61, http.StatusForbidden, "0") // nobody's 60 an hour
	set(off)
	ask(61, http.StatusOK, "60")
	f.script(`{"path":"/users/alice","times":1,"effect":"primary_rate_limit"}`)
	ask(1, http.StatusForbidden, "0")
	set(on)
	ask(1, http.StatusOK, "59")
	set(on)
	ask(1, http.StatusOK, "58")
	for _, bad := range []string{`{}`, `{"enabled":0}`, `{"off":true}`, ``} {
		if r := f.do(http.MethodPut, path, "", bad); r.status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, r.status, r.body)
		}
	}
}
