package controltest

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
)

// Ask makes a request of a twin's control plane.
type Ask func(method, path, body string) (status int, answer string)

// A SpoiltSchedule has a scheduled event made invalid by a request of the twin's API.
type SpoiltSchedule struct {
	// Serve serves a twin of a seed: "" is the test's own.
	Serve func(clk *clock.Clock, seed string) Ask
	Now   time.Time
	// Event is the start of a line of an event, after its "at", which Spoil has the API
	// do now. Refused is what the log then says of it.
	Event, Refused string
	Spoil          func()
	// Another is one that Spoil leaves valid, and Last one that is after it.
	Another, Last string
}

// Test does each and saves the log, which has to load, then and once the event is due.
func (s SpoiltSchedule) Test(t *testing.T) {
	t.Helper()
	serve := func(now time.Time, seed string) func(status int, contains, method, path, body string) string {
		t.Helper()
		clk, err := clock.NewManual(now)
		if err != nil {
			t.Fatal(err)
		}
		ask := s.Serve(clk, seed)
		return func(status int, contains, method, path, body string) string {
			t.Helper()
			got, answer := ask(method, path, body)
			if got != status || !strings.Contains(answer, contains) {
				t.Fatalf("%s %s %s: %d %s\nwant %d with %s", method, path, body, got, answer, status, contains)
			}
			return answer
		}
	}
	due, end := s.Now.Add(time.Hour), "9999-12-31T23:59:59Z"
	event, another := `{"at":"`+due.Format(time.RFC3339)+`",`+s.Event+"}", `{"at":"`+due.Add(time.Minute).Format(time.RFC3339)+`",`+s.Another+"}"

	want := serve(s.Now, "")
	want(http.StatusOK, `"seq":0`, http.MethodPost, "/_twin/events", event)
	s.Spoil()
	want(http.StatusUnprocessableEntity, s.Refused, http.MethodPost, "/_twin/events", event) // of itself
	want(http.StatusOK, `"seq":0`, http.MethodPost, "/_twin/events", another)
	saved := want(http.StatusOK, `"at":"`+due.Format(time.RFC3339)+`","may_drop":true,`+s.Event+"}", http.MethodGet, "/_twin/events", "")
	if n := strings.Count(saved, "may_drop"); n != 1 {
		t.Errorf("%d events may be dropped:\n%s", n, saved)
	}

	// On the same clock it goes on as the twin does, and on a later one it is there.
	move := `{"set":"` + due.Add(time.Hour).Format(time.RFC3339) + `"}`
	loaded, late := serve(s.Now, saved), serve(due.Add(time.Hour), saved)
	if got := loaded(http.StatusOK, "", http.MethodGet, "/_twin/events", ""); got != saved {
		t.Errorf("loaded it saves\n%s\nwant\n%s", got, saved)
	}
	loaded(http.StatusOK, `"dropped":0`, http.MethodGet, "/_twin/status", "")
	want(http.StatusOK, s.Refused, http.MethodPost, "/_twin/clock", move)
	loaded(http.StatusOK, s.Refused, http.MethodPost, "/_twin/clock", move)
	dropped, after := want(http.StatusOK, s.Refused, http.MethodGet, "/_twin/dropped", ""), want(http.StatusOK, "", http.MethodGet, "/_twin/events", "")
	for _, other := range []func(int, string, string, string, string) string{loaded, late} {
		if got := other(http.StatusOK, "", http.MethodGet, "/_twin/dropped", ""); got != dropped {
			t.Errorf("it dropped\n%s\nwant\n%s", got, dropped)
		}
		if got := other(http.StatusOK, "", http.MethodGet, "/_twin/events", ""); got != after {
			t.Errorf("it saves\n%s\nwant\n%s", got, after)
		}
	}

	// The clock stops where a log can still say the time.
	want(http.StatusBadRequest, "0 to 9999", http.MethodPost, "/_twin/clock", `{"set":"9999-12-31T23:59:59-12:00"}`)
	want(http.StatusOK, end, http.MethodPost, "/_twin/clock", `{"set":"`+end+`"}`)
	want(http.StatusBadRequest, "0 to 9999", http.MethodPost, "/_twin/clock", `{"advance":"1s"}`)
	want(http.StatusOK, end, http.MethodPost, "/_twin/events", "{"+s.Last+"}")
	last := want(http.StatusOK, end, http.MethodGet, "/_twin/events", "")
	if got := serve(time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC), last)(http.StatusOK, "", http.MethodGet, "/_twin/events", ""); got != last {
		t.Errorf("loaded it saves\n%s\nwant\n%s", got, last)
	}
}
