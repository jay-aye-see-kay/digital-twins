package server_test

import (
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
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
		Do("bob", ci("bob", "@acme")).
		Session("bob", "bob-gone").Do("bob", orgdomain.TokenRevoked{Token: "bob-gone"})
}

// ci is a token that publishes with no code, called alice-ci for alice's.
func ci(user string, over ...string) orgdomain.TokenIssued {
	p := orgdomain.TokenIssued{Token: user + "-ci", User: user, Kind: orgdomain.Granular, Name: "CI", Access: orgdomain.ReadWrite, Bypass2FA: true}
	for _, name := range over {
		if strings.HasPrefix(name, "@") && !strings.Contains(name, "/") {
			p.Scopes = append(p.Scopes, name)
		} else {
			p.Packages = append(p.Packages, name)
		}
	}
	return p
}

// description is what npm's API is held to be, which is read once.
var description = sync.OnceValues(func() (*spec.API, error) { return spec.Load("../../../specs/npm") }) //nolint:gochecknoglobals // reading it takes a while, and nothing changes it

// fixture is a twin whose two origins are behind real servers.
type fixture struct {
	t              testing.TB
	twin           *twin.Twin
	api            *spec.API
	url, downloads string
	writes         *controltest.Writes
}

// serve is a twin that goes on from where a story ends.
func serve(tb testing.TB, w *story.World, clk *clock.Clock) *fixture {
	tb.Helper()
	img, err := w.Image()
	if err != nil {
		tb.Fatal(err)
	}
	return serveTwin(tb, twin.Config{Clock: clk, From: img})
}

// tell does what has no request.
func (f *fixture) tell(drafts ...write.Draft) {
	f.t.Helper()
	for _, d := range drafts {
		if _, _, err := f.twin.Do(d); err != nil {
			f.t.Fatal(err)
		}
	}
}

// again is a twin of the same world as it is, that has kept nothing of it in memory.
func (f *fixture) again() *fixture {
	f.t.Helper()
	from, err := f.twin.Image()
	if err != nil {
		f.t.Fatal(err)
	}
	return serveTwin(f.t, twin.Config{Clock: manual(f.t), From: from})
}

func serveTwin(tb testing.TB, cfg twin.Config) *fixture {
	tb.Helper()
	writes := &controltest.Writes{}
	if cfg.Around = writes.Around; cfg.Clock != nil { // or both are the snapshot's
		cfg.Rand = rng.New(1)
	}
	tw, err := twin.New(cfg)
	if err != nil {
		tb.Fatal(err)
	}
	api, err := description()
	if err != nil {
		tb.Fatal(err)
	}
	h := server.New(tw, "")
	registry, downloads := httptest.NewServer(h.Registry), httptest.NewServer(h.Downloads)
	tb.Cleanup(func() {
		registry.Close()
		downloads.Close()
		_ = tw.Close()
	})
	return &fixture{t: tb, twin: tw, api: api, url: registry.URL, downloads: downloads.URL, writes: writes}
}

func manual(tb testing.TB) *clock.Clock {
	tb.Helper()
	clk, err := clock.NewManual(newYear().Add(time.Hour))
	if err != nil {
		tb.Fatal(err)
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
	got := f.via(own, method, f.url+path, authorization, body)
	if op, ok := route.New(route.Registry).Match(method, path); ok && !strings.HasPrefix(path, "/__control") && method != http.MethodHead && got.status < http.StatusInternalServerError {
		f.described(op.ID, got)
	}
	return got
}

// undescribed are the answers in words that npm's description hasn't: of its whole team API
// at the client's own addresses, and of staging, by what was seen of its list (O044).
func undescribed() []string {
	return []string{"stagePackageVersion 401", "deleteTeamMembershipAsClient 401"}
}

// unsigned is whether a difference is that a version has no signatures, which every one
// that was seen has: npm card 11 makes them (docs/npm.md, "Provenance and signatures").
func unsigned(diff string) bool {
	return strings.Contains(diff, "dist") && strings.Contains(diff, "signatures")
}

func (f *fixture) described(id string, got answer) {
	f.t.Helper()
	op, _ := f.api.Find(id)
	var media string
	var sent any
	if media = got.header.Get("Content-Type"); media == "application/octet-stream" {
		sent = got.raw
	} else if got.raw != "" {
		media = got.header.Get("Content-Type")
		if err := json.Unmarshal([]byte(got.raw), &sent); err != nil {
			f.t.Fatalf("%s: %v in %s", id, err, got.raw)
		}
	}
	diffs := slices.DeleteFunc(f.api.Check(op, got.status, media, sent, nil), unsigned)
	if len(diffs) > 0 != slices.Contains(undescribed(), fmt.Sprint(id, " ", got.status)) {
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
	return f.by(client, req)
}

// own is not http.DefaultClient, whose connections every httptest.Server closes as it ends, those of
// other tests too.
var own = &http.Client{Transport: &http.Transport{}} //nolint:gochecknoglobals // as http.DefaultClient is

func (f *fixture) do(req *http.Request) answer { f.t.Helper(); return f.by(own, req) }

func (f *fixture) by(client *http.Client, req *http.Request) answer {
	f.t.Helper()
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

// wrote are the writes above a number.
func (f *fixture) wrote(after int64) []write.Write {
	f.t.Helper()
	return f.writes.Between(after, f.seq())
}

// seq is the number of the twin's last write.
func (f *fixture) seq() int64 {
	f.t.Helper()
	s, err := f.twin.Status()
	if err != nil {
		f.t.Fatal(err)
	}
	return s.Seq
}

func user(name string) string { return fmt.Sprintf(`{"username":%q}`, name) }
