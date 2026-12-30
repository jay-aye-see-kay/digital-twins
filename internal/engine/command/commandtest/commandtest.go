// Package commandtest holds a twin's command to its snapshots, over HTTP as a consumer has them
// (docs/server.md#snapshots).
package commandtest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// SnapshotPath is where a snapshot is had, and put back.
const SnapshotPath = "/__control/snapshot"

// Saved is a file of the world that a twin has come to, for a command to start from with
// --from-snapshot. It closes the twin.
func Saved(t *testing.T, twin *engine.Shell) (file string) {
	t.Helper()
	defer twin.Close() //nolint:errcheck // a failure costs memory
	file = filepath.Join(t.TempDir(), "world.db")
	if err := twin.Save(file, build(t)); err != nil {
		t.Fatal(err)
	}
	return file
}

// build is this test's, whose command is part of it.
func build(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	is, err := command.Build(self)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// Tell has a running command's twin go on with writes that it has no request for: they are done to
// a twin that open makes of a snapshot, and the outcome is put back. api is the origin that has
// SnapshotPath.
func Tell(t *testing.T, api string, open func(from *projection.Image) (*engine.Shell, error), drafts ...eventlog.Draft) {
	t.Helper()
	ask := func(method, body string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, api+SnapshotPath, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close() //nolint:errcheck // it is read whole
		raw, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %d %v", method, SnapshotPath, res.StatusCode, err)
		}
		return string(raw)
	}
	file := filepath.Join(t.TempDir(), "world.db")
	if err := os.WriteFile(file, []byte(ask(http.MethodGet, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	twin, err := open(projection.Saved(file, build(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, n, err := twin.Do(drafts...); err != nil {
		t.Fatalf("%s: %v", drafts[n].Payload.EventType(), err)
	}
	told, err := os.ReadFile(Saved(t, twin))
	if err != nil {
		t.Fatal(err)
	}
	ask(http.MethodPut, string(told))
}

// Consumer uses a twin, one request after another, and hears its webhooks. What it is told is
// its whole transcript.
type Consumer struct {
	t *testing.T
	// Hook is where it hears webhooks.
	Hook  string
	urls  []string // the twin's origins
	heard chan string
	told  []string
	// Fails is whether it answers a webhook with a 500.
	Fails bool
}

func consumer(t *testing.T) *Consumer {
	t.Helper()
	c := &Consumer{t: t, heard: make(chan string, 1000)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		c.heard <- fmt.Sprintf("hears %v %s", r.Header, body)
		if c.Fails {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	c.Hook = srv.URL
	return c
}

// Answer is what a request was told.
type Answer struct {
	Status int
	Header http.Header
	Body   string
}

// Ask makes a request of the n'th origin, and follows no redirect. auth is its Authorization.
func (c *Consumer) Ask(n int, method, path, auth, body string) Answer {
	c.t.Helper()
	got := c.send(n, method, path, auth, strings.NewReader(body))
	c.told = append(c.told, fmt.Sprintf("%s %s: %d %v %s", method, path, got.Status, got.Header, got.Body))
	if got.Status >= http.StatusInternalServerError && got.Status != http.StatusBadGateway { // which a fault rule may ask for
		c.t.Errorf("%s", c.told[len(c.told)-1])
	}
	for len(c.heard) > 0 {
		c.told = append(c.told, <-c.heard)
	}
	return got
}

// Must is Ask for what has to go well.
func (c *Consumer) Must(n int, method, path, auth, body string) Answer {
	c.t.Helper()
	got := c.Ask(n, method, path, auth, body)
	if got.Status >= http.StatusBadRequest {
		c.t.Fatalf("%s %s: %d %.1000s", method, path, got.Status, got.Body)
	}
	return got
}

func (c *Consumer) send(n int, method, path, auth string, body io.Reader) Answer {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.urls[n]+path, body)
	if err != nil {
		c.t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // it is read whole
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return Answer{res.StatusCode, res.Header, string(raw)}
}

// PathOf is the path and query of an address that the twin gave.
func (c *Consumer) PathOf(address string) string {
	c.t.Helper()
	u, err := url.Parse(address)
	if err != nil || u.Path == "" {
		c.t.Fatalf("%q isn't an address: %v", address, err)
	}
	return u.RequestURI()
}

// Dump is the twin's world as it is.
func (c *Consumer) Dump() []byte {
	c.t.Helper()
	got := c.send(0, http.MethodGet, SnapshotPath, "", nil)
	if got.Status != http.StatusOK {
		c.t.Fatalf("a dump: %d %s", got.Status, got.Body)
	}
	return []byte(got.Body)
}

// Restore puts a world back.
func (c *Consumer) Restore(snapshot []byte) {
	c.t.Helper()
	if got := c.send(0, http.MethodPut, SnapshotPath, "", strings.NewReader(string(snapshot))); got.Status != http.StatusOK || !strings.Contains(got.Body, `"clock":`) {
		c.t.Fatalf("a restore: %d %s", got.Status, got.Body)
	}
}

// Story is a busy world of a twin's, and what may come next.
type Story struct {
	// Start runs the command with more flags until the test ends, and is where its origins
	// are. Its answers have to name the same addresses wherever it listens.
	Start func(t *testing.T, args ...string) (urls []string)
	// Seed is the flags of the world that it starts from, of which a snapshot needs none.
	Seed func(c *Consumer) []string
	// Modules are the twin's.
	Modules []projection.Module
	// SetUp makes the world, and each of Then goes on from it in its own way.
	SetUp func(c *Consumer)
	Then  []func(c *Consumer)
}

// GoesOn tells a story, dumps the world and goes on. Then the same comes of going on from the
// dump, whatever came before it, in the same process and in another, with the database
// in memory and on disk: each answer and webhook, and in the end each row.
func GoesOn(t *testing.T, story func(t *testing.T) Story) {
	t.Helper()
	for _, inMemory := range []bool{true, false} {
		t.Run(fmt.Sprintf("in memory %t", inMemory), func(t *testing.T) {
			t.Parallel()
			story(t).goesOn(t, inMemory)
		})
	}
}

func (s Story) goesOn(t *testing.T, inMemory bool) {
	t.Helper()
	c := consumer(t)
	start := func(inMemory bool, args ...string) {
		c.urls = s.Start(t, append(args, fmt.Sprintf("--db-in-memory=%t", inMemory), "--db-dir", t.TempDir())...)
	}
	start(inMemory, s.Seed(c)...)
	s.SetUp(c)
	base := c.Dump()

	// went is what comes of going on in the n'th way.
	went := func(n int) string {
		c.told = nil
		s.Then[n](c)
		return strings.Join(c.told, "\n") + "\n" + s.rows(t, c.Dump())
	}
	want := make([]string, len(s.Then))
	want[0] = went(0) // with nothing put back
	check := func(n int, when string) {
		t.Helper()
		switch got := went(n); want[n] {
		case "":
			want[n] = got
		case got:
		default:
			t.Errorf("way %d, %s, isn't as it was: %s", n+1, when, difference(want[n], got))
		}
	}
	for _, n := range []int{1, 2, 0, 2, 1} {
		c.Restore(base)
		check(n, "from a restore")
	}

	file := filepath.Join(t.TempDir(), "base.db")
	if err := os.WriteFile(file, base, 0o400); err != nil {
		t.Fatal(err)
	}
	start(!inMemory, "--from-snapshot", file)
	check(0, "in another process")
	c.Restore(base)
	check(1, "from a restore in another process")
}

func (s Story) rows(t *testing.T, snapshot []byte) string {
	t.Helper()
	state, err := engine.NewState(projection.ImageOf(snapshot), s.Modules...)
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close() //nolint:errcheck // a test's
	all, err := state.Dump(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// difference is the first line that two texts don't share.
func difference(a, b string) string {
	was, is := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(was), len(is)) {
		if was[i] != is[i] {
			return fmt.Sprintf("line %d was\n%.3000s\nand is\n%.3000s", i+1, was[i], is[i])
		}
	}
	return fmt.Sprintf("%d lines, and now %d", len(was), len(is))
}
