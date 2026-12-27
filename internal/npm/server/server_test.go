package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const (
	whoami = "/-/whoami"

	unauthorized = `{"error":"Unauthorized"}`
	noBearer     = `{"error":"Missing \"Bearer\" header."}`
)

func newYear() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// base is acme, with alice and bob, and a token of each kind.
func base() *story.World {
	w := story.New(newYear()).User("alice", "alice@acme.test").User("bob", "bob@acme.test")
	w.Org("acme", "alice").Member("bob", orgdomain.Developer)
	return w.Session("alice", "alice-session").
		Granular("alice", "alice-reads", orgdomain.ReadOnly, "@acme").
		Granular("bob", "bob-ci", orgdomain.ReadWrite, "@acme").
		Session("bob", "bob-gone").Do("bob", orgdomain.TokenRevoked{Token: "bob-gone"})
}

// description is what npm's API is held to be, which is read once.
var description = sync.OnceValues(func() (*spec.API, error) { return spec.Load("../../../specs/npm") }) //nolint:gochecknoglobals // reading it takes a while, and nothing changes it

// fixture is a twin whose two origins are behind real servers.
type fixture struct {
	t              *testing.T
	twin           *twin.Twin
	api            *spec.API
	url, downloads string
}

func serve(t *testing.T, w *story.World, clk *clock.Clock) *fixture {
	t.Helper()
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	return load(t, seed, clk)
}

func load(t *testing.T, seed []byte, clk *clock.Clock) *fixture {
	t.Helper()
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	api, err := description()
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(tw)
	registry, downloads := httptest.NewServer(h.Registry), httptest.NewServer(h.Downloads)
	t.Cleanup(func() {
		registry.Close()
		downloads.Close()
		_ = tw.Close()
	})
	return &fixture{t: t, twin: tw, api: api, url: registry.URL, downloads: downloads.URL}
}

func manual(t *testing.T) *clock.Clock {
	t.Helper()
	clk, err := clock.NewManual(newYear().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

// at is base on a manual clock, an hour in.
func at(t *testing.T) *fixture {
	t.Helper()
	return serve(t, base(), manual(t))
}

type answer struct {
	status int
	header http.Header
	raw    string
}

// send makes a request of the registry with an Authorization header, or none. An answer of
// npm's has to be one that its description has.
func (f *fixture) send(method, path, authorization, body string) answer {
	f.t.Helper()
	got := f.via(http.DefaultClient, method, f.url+path, authorization, body)
	if op, ok := route.New(route.Registry).Match(method, path); ok && !strings.HasPrefix(path, "/_twin") && method != http.MethodHead && got.status < http.StatusInternalServerError {
		f.described(op.ID, got)
	}
	return got
}

// undescribed are the answers in words that npm's description hasn't: of its whole team API
// at the client's own addresses, and of staging, by what was seen of its list (O044).
// Of a publish, the 404 that a bad token gets.
func undescribed() []string {
	return []string{"stagePackageVersion 401", "deleteTeamMembershipAsClient 401", "publish 404"}
}

func (f *fixture) described(id string, got answer) {
	f.t.Helper()
	op, _ := f.api.Find(id)
	var media string
	var sent any
	if got.raw != "" {
		media = got.header.Get("Content-Type")
		if err := json.Unmarshal([]byte(got.raw), &sent); err != nil {
			f.t.Fatalf("%s: %v in %s", id, err, got.raw)
		}
	}
	if diffs := f.api.Check(op, got.status, media, sent, nil); len(diffs) > 0 != slices.Contains(undescribed(), fmt.Sprint(id, " ", got.status)) {
		f.t.Errorf("%s, %d %s: %q", id, got.status, got.raw, diffs)
	}
}

func (f *fixture) via(client *http.Client, method, url, authorization, body string) answer {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return answer{resp.StatusCode, resp.Header, string(raw)}
}

func (f *fixture) want(what string, got answer, status int, raw string) {
	f.t.Helper()
	if got.status != status || got.raw != raw {
		f.t.Errorf("%s: %d %s, want %d %s", what, got.status, got.raw, status, raw)
	}
}

// from is a client whose requests come from an address of this machine's.
func from(t *testing.T, address string) *http.Client {
	t.Helper()
	dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(address)}}
	transport := &http.Transport{DialContext: dialer.DialContext}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func user(name string) string { return fmt.Sprintf(`{"username":%q}`, name) }
