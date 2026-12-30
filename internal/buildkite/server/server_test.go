package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const (
	alice = "me@keithpitt.com" // whose avatar the pages' examples have
	bob   = "bob@acme.test"

	readUser, readOrganizations = "read_user", "read_organizations"
)

func newYear() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// base is acme, with alice and bob, and other, which is another's.
func base() *story.World {
	w := story.New(newYear()).User(alice, "Alice").User(bob, "Bob")
	w.Organization("acme", "Acme Inc", alice).Admin(bob).
		Token(alice, "alice-token", readUser, readOrganizations).
		Token(alice, "alice-other", readOrganizations).
		Token(bob, "bob-token", readUser, readOrganizations).
		Token(bob, "bob-bare")
	w.Organization("other", "Other", bob).Token(bob, "bob-elsewhere", readUser, readOrganizations)
	return w
}

// fixture is a twin behind a real server, whose every answer is held against the
// description as it comes.
type fixture struct {
	t    *testing.T
	twin *twin.Twin
	// writes are what was written, with what the twin made by itself.
	writes *controltest.Writes
	url    string
	desc   *restdesc.Description
}

// serve is a twin that goes on from where a story ends.
func serve(t *testing.T, w *story.World, clk *clock.Clock) *fixture {
	t.Helper()
	return loadConfig(t, twin.Config{Clock: clk, From: imageOf(t, w)}, w.Events()...)
}

func imageOf(tb testing.TB, w *story.World) *projection.Image {
	tb.Helper()
	img, err := w.Image()
	if err != nil {
		tb.Fatal(err)
	}
	return img
}

// seq is the number of the last write, once what is due by now is made.
func (f *fixture) seq() int64 {
	f.t.Helper()
	s, err := f.twin.Status()
	if err != nil {
		f.t.Fatal(err)
	}
	return s.Seq
}

// wrote are the writes above a number.
func (f *fixture) wrote(after int64) []eventlog.Event {
	f.t.Helper()
	return f.writes.Between(after, f.seq())
}

// event does what has no request, and gives why it is refused.
func (f *fixture) event(actor string, p eventlog.Payload) error {
	_, _, err := f.twin.Do(eventlog.By(actor, p))
	return err //nolint:wrapcheck // for the test to see
}

func payload(t *testing.T, kind, text string) eventlog.Payload {
	t.Helper()
	return controltest.Payload(t, twin.Modules(), kind, text)
}

// loadConfig is a twin of a config, whose webhooks have the server's address. before is what was
// written of its image.
func loadConfig(t *testing.T, cfg twin.Config, before ...eventlog.Event) *fixture {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	url := "http://" + srv.Listener.Addr().String()
	writes := controltest.Wrote(before)
	cfg.Webhooks, cfg.Around = rest.NewWebhookBodies(url), writes.Around
	if cfg.Clock != nil { // or both are the snapshot's
		cfg.Rand = rng.New(1)
	}
	tw, err := twin.New(cfg)
	if err != nil {
		srv.Close()
		t.Fatal(err)
	}
	if srv.Config.Handler, err = server.New(tw, ""); err != nil {
		t.Fatal(err)
	}
	srv.Start()
	t.Cleanup(func() {
		srv.Close()
		_ = tw.Close()
	})
	desc, err := restdesc.Load("../../../specs/buildkite/rest.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, twin: tw, writes: writes, url: url, desc: desc}
}

// at is base on a manual clock, 18 seconds into a minute after the story.
func at(t *testing.T) *fixture {
	t.Helper()
	return serve(t, base(), manual(t))
}

func manual(t *testing.T) *clock.Clock {
	t.Helper()
	clk, err := clock.NewManual(newYear().Add(time.Hour + 18*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

type answer struct {
	status int
	header http.Header
	raw    string
}

func (a answer) object(t *testing.T) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(a.raw), &v); err != nil {
		t.Fatalf("%v in %s", err, a.raw)
	}
	return v
}

// send makes a request with an Authorization header, or none.
func (f *fixture) send(method, path, authorization, body string) answer {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.url+path, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	return f.do(req)
}

// do makes a request, and follows no redirect.
func (f *fixture) do(req *http.Request) answer {
	f.t.Helper()
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	return read(f.t, resp)
}

func read(t *testing.T, resp *http.Response) answer {
	t.Helper()
	defer resp.Body.Close() //nolint:errcheck // a test's
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer{resp.StatusCode, resp.Header, string(raw)}
}

// ask sends a request of an operation with a token, and wants a status and a body
// that the description has: the operation's own, or an error's for a status that no
// page of it lists.
func (f *fixture) ask(operation, path, token string, status int) answer {
	f.t.Helper()
	return f.tell(operation, path, token, "", status)
}

// tell is ask with a body. One that is taken has to be one that the description has.
func (f *fixture) tell(operation, path, token, body string, status int) answer {
	f.t.Helper()
	i := slices.IndexFunc(f.desc.Operations, func(op restdesc.Operation) bool { return op.ID == operation })
	op := f.desc.Operations[i]
	got := f.send(op.Method, path, "Bearer "+token, body)
	if schema := op.Body(); schema != nil && body != "" && status < http.StatusBadRequest {
		var sent any
		if err := json.Unmarshal([]byte(body), &sent); err != nil {
			f.t.Fatalf("%s: %v in %s", operation, err, body)
		}
		for _, d := range f.desc.Check(schema, sent, nil) {
			f.t.Errorf("%s: the body sent, %s", operation, d)
		}
	}
	if got.status != status {
		f.t.Fatalf("%s %s as %s: %d %s, want %d", op.Method, path, token, got.status, got.raw, status)
	}
	if status != http.StatusUnauthorized { // which is about no organisation
		for _, name := range []string{"Scope", "Remaining", "Limit", "Reset"} {
			if got.header.Get("RateLimit-"+name) == "" || got.header.Get("RateLimit-User-"+name) == "" {
				f.t.Errorf("%s: its headers lack %s: %v", operation, name, got.header)
			}
		}
	}
	if status == http.StatusNoContent {
		if got.raw != "" {
			f.t.Errorf("%s: a 204 with a body, %s", operation, got.raw)
		}
		return got
	}
	if status == http.StatusNotImplemented { // which is no answer of Buildkite's
		if refused := got.object(f.t); refused["operation"] != operation || refused["documentation_url"] == nil {
			f.t.Errorf("%s: its refusal doesn't name it: %s", operation, got.raw)
		}
		return got
	}
	schema := f.desc.Answer(op, strconv.Itoa(status))
	if schema == nil {
		if status < http.StatusBadRequest {
			f.t.Fatalf("%s: no %d in the description", operation, status)
		}
		schema = restdesc.Node{"$ref": "#/components/schemas/Error"}
	}
	var answered any
	if err := json.Unmarshal([]byte(got.raw), &answered); err != nil {
		f.t.Fatalf("%s: %v in %s", operation, err, got.raw)
	}
	for _, d := range f.desc.Check(schema, answered, nil) {
		f.t.Errorf("%s: its answer's %s", operation, d)
	}
	return got
}

func (f *fixture) want(got answer, body string) {
	f.t.Helper()
	if strings.TrimSpace(got.raw) != body {
		f.t.Errorf("got\n%s\nwant\n%s", got.raw, body)
	}
}
