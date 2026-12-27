package control_test

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The doors that the toy panics at: as its projection has written half of a tick and is
// reading, and as its domain has half of an event.
const (
	trapdoor = "trapdoor"
	pit      = "pit"
)

func fallAt(door, at string) {
	if door == at {
		panic("fell through the " + at)
	}
}

func fallReading(ctx context.Context, tx *sql.Tx, door string) error {
	if door != trapdoor {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM doors`) //nolint:sqlclosecheck,rowserrcheck // left open, as the panic finds it
	if err != nil || !rows.Next() {
		return err //nolint:wrapcheck // for the test to see
	}
	fallAt(door, trapdoor)
	return nil
}

// TestToyPanics: a panic as an event is applied, in the projection or in a domain, leaves a
// twin that says it is broken, and nobody waiting: it answers everything asked of it over
// HTTP, where the server recovers a handler's panic, and gives the log as it was before.
func TestToyPanics(t *testing.T) {
	t.Parallel()
	for _, door := range []string{trapdoor, pit} {
		for _, how := range []string{"over the API", "in a batch", "scheduled"} {
			t.Run(door+" "+how, func(t *testing.T) {
				t.Parallel()
				falls(t, door, how)
			})
		}
	}
}

func falls(t *testing.T, door, how string) {
	t.Helper()
	tw := newToy(t, "")
	srv := httptest.NewServer(tw.handler())
	defer srv.Close()
	ask := func(status int, contains, method, path, body string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("%v", err)
		}
		defer r.Body.Close() //nolint:errcheck // a test
		got, err := io.ReadAll(r.Body)
		if err != nil || r.StatusCode != status || !strings.Contains(string(got), contains) {
			t.Fatalf("%s %s: %d %s, want %d with %q", method, path, r.StatusCode, got, status, contains)
		}
		return string(got)
	}
	named := func(s string) string { return strings.ReplaceAll(s, "front", door) }
	ask(200, "", "POST", "/_twin/events", named(frontDoor))
	fell := "fell through the " + door
	switch how {
	case "over the API":
		ask(500, fell, "POST", "/doors/"+door+"/ring", "")
	case "in a batch":
		ask(500, fell, "POST", "/_twin/events", named(ringFront))
	case "scheduled":
		line := strings.Replace(named(ringFront), "{", `{"at":"2026-01-01T01:00:00Z",`, 1)
		ask(200, "", "POST", "/_twin/events", line)
		ask(500, fell, "POST", "/_twin/clock", `{"advance":"2h"}`)
	}
	ask(500, "the twin is broken", "GET", "/_twin/faults", "")
	ask(500, "the twin is broken", "POST", "/_twin/events", named(frontDoor))
	ask(200, fell, "GET", "/_twin/status", "")
	saved := ask(200, `"door_added"`, "GET", "/_twin/events", "")
	if strings.Contains(saved, "bell_rung") != (how == "scheduled") {
		t.Errorf("saved\n%s", saved)
	}
	if seq := tw.Status().Seq; seq != 1 {
		t.Errorf("%d events are recorded, want 1", seq)
	}
}
