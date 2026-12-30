package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/examples/npm/release"
	"github.com/jay-aye-see-kay/digital-twins/examples/npm/stats"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

// packed is a directory with a package in it, whose package.json has more members.
func packed(t *testing.T, name, version, more string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"`+name+`","version":"`+version+`"`+more+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// between is the registry behind a proxy that may do something first, and answer by itself.
func (s serving) between(do func(w http.ResponseWriter, r *http.Request, body []byte) (answered bool), seen func(*http.Response) error) string {
	s.t.Helper()
	to, err := url.Parse(s.registry)
	if err != nil {
		s.t.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{ // it keeps the Host, so the addresses in answers lead through it
		Rewrite:        func(r *httputil.ProxyRequest) { r.Out.URL.Scheme, r.Out.URL.Host = to.Scheme, to.Host },
		ModifyResponse: seen,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			s.t.Error(err)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if do == nil || !do(w, r, body) {
			proxy.ServeHTTP(w, r)
		}
	}))
	s.t.Cleanup(srv.Close)
	return srv.URL
}

// TestConsumerReleasesFromCI: the CI job of examples/npm releases a version with npm's own
// client and is run again, which does nothing more. Its package names another registry, which
// it has to beat; the registry shows the version only after some looks, as npm's cache may;
// and somebody else deprecates a version as it does.
func TestConsumerReleasesFromCI(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld)
	const other, because = "Has a hole: use 2.3.0", "Use 2.2.0 or later"
	var published, stale, sent atomic.Int64
	url := s.between(func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		switch {
		case r.Method == http.MethodPut && bytes.Contains(body, []byte(`"_attachments"`)):
			published.Add(1)
		case r.Method == http.MethodGet && r.URL.Path == "/"+world.Web && r.URL.RawQuery == "" && published.Load() > 0 && stale.Load() < 3:
			stale.Add(1)
			// An old copy: what there was before.
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"name":"@acme/web","dist-tags":{"latest":"2.2.0"},"versions":{"2.2.0":{"name":"@acme/web","version":"2.2.0"}},"time":{}}`)
			return true
		case r.Method == http.MethodPut && bytes.Contains(body, []byte(because)) && sent.Add(1) == 1:
			s.harness(http.MethodPost, "events", []eventlog.Draft{eventlog.By("owen", pkgdomain.VersionsDeprecated{Package: "@acme/web", Versions: map[string]string{"2.2.0": other}})})
		}
		return false
	}, nil)
	before := s.writes()
	waits := 0
	settings := release.Settings{
		Registry: url + "/", Token: world.CIToken, NPM: npmtest.New(t, url, "").Program(),
		Again: func(context.Context) error { waits++; return nil },
	}
	order := release.Order{
		Dir:    packed(t, world.Web, "2.3.0", `,"publishConfig":{"registry":"http://127.0.0.1:1/","@acme:registry":"http://127.0.0.1:1/"}`),
		Access: "public", Latest: true, Deprecate: "2.0.0 - 2.1.0", Because: because,
	}
	got, err := release.Run(t.Context(), settings, order)
	want := release.Result{Name: world.Web, Version: "2.3.0", Published: true, Tagged: []string{"latest"}, Deprecated: []string{"2.0.0", "2.1.0"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v, want %+v", got, err, want)
	}
	if waits == 0 || sent.Load() != 2 {
		t.Errorf("it waited %d times for the version, and sent its deprecation %d times", waits, sent.Load())
	}
	if got, err = release.Run(t.Context(), settings, order); err != nil || !reflect.DeepEqual(got, release.Result{Name: world.Web, Version: "2.3.0"}) {
		t.Errorf("run again: %+v, %v", got, err)
	}
	if n := s.writes() - before; n != 4 { // a version, a dist-tag, and two deprecations, of which one is the other's
		t.Errorf("%d writes", n)
	}

	// A package that isn't there yet, and what a job with a token that has ended is told.
	settings.NPM = npmtest.New(t, s.registry, "").Program()
	settings.Registry = s.registry
	order = release.Order{Dir: packed(t, "@acme/new", "1.0.0", ""), Access: "public", Latest: true}
	settings.Token = world.EndedToken
	if _, err := release.Run(t.Context(), settings, order); err == nil || !strings.Contains(err.Error(), "404 Not Found") {
		t.Errorf("with a token that has ended: %v", err)
	}
	settings.Token = world.CIToken
	if got, err := release.Run(t.Context(), settings, order); err != nil || !got.Published || got.Tagged != nil { // a first version is latest at once
		t.Errorf("a new package: %+v, %v", got, err)
	}
	// Its own version in the range that it deprecates is a mistake.
	order.Deprecate, order.Because = "<2", "Old"
	if got, err := release.Run(t.Context(), settings, order); err == nil || got.Deprecated != nil {
		t.Errorf("it deprecates itself: %+v, %v", got, err)
	}
}

// statuses counts what a client is answered.
type statuses struct {
	http.RoundTripper

	got map[int]int
}

func (s statuses) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := s.RoundTripper.RoundTrip(r)
	if err == nil {
		s.got[resp.StatusCode]++
	}
	return resp, err //nolint:wrapcheck // the client's own
}

// reads2025 holds the reports of the example world's packages, which begin as it ends, to its
// year: 365 days that add up to what the API has for the whole, of all but the restricted one.
func (s serving) reads2025(year []stats.Report, names []string) {
	s.t.Helper()
	for i, one := range year {
		if one.Name != names[i] || one.Counted != (one.Name != world.Billing) || one.Counted && (len(one.Year) != 365 || len(one.Months()) != 12 || one.Year[0].Day != "2025-01-01") {
			s.t.Errorf("%s: %d days, counted: %t", one.Name, len(one.Year), one.Counted)
		}
		if (one.Deprecated != "") != (one.Name == world.OldName) {
			s.t.Errorf("%s is deprecated: %q", one.Name, one.Deprecated)
		}
		if one.Counted {
			_, raw := get(s.t, s.downloads+"/downloads/point/last-year/"+one.Name)
			if want := `{"downloads":` + strconv.FormatInt(one.All(), 10) + `,`; !strings.HasPrefix(raw, want) {
				s.t.Errorf("%s: the days are %s in all, and the point %s", one.Name, want, raw)
			}
		}
	}
}

// TestConsumerWatchesAYear: the dashboard's backend of examples/npm, with no way out but to
// the twin, reads the example world's year, hears of a release by asking with an ETag, and
// has its downloads once the day is over.
func TestConsumerWatchesAYear(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld)
	client := s.confined()
	counted := statuses{client.Transport, map[int]int{}}
	client.Transport = counted
	r := &stats.Reader{Registry: s.registry, Downloads: s.downloads, Token: world.DashboardToken, HTTP: client}
	names := []string{world.Web, world.Charts, world.OldName, world.CLI, world.Billing}
	look := func() (out []string) {
		t.Helper()
		for _, name := range names {
			found, err := r.Look(t.Context(), name)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range found {
				out = append(out, c.String())
			}
		}
		return out
	}
	if got := look(); got != nil {
		t.Errorf("at first: %v", got)
	}
	year, err := r.Read(t.Context(), names...)
	if err != nil {
		t.Fatal(err)
	}
	s.reads2025(year, names)
	if web := year[0]; web.Latest != "2.2.0" || web.Week[0].Version != "2.2.0" || web.OnDeprecated() < 15 || web.OnDeprecated() > 35 {
		t.Errorf("%s of web, %v, %f of 100 on what is deprecated", web.Latest, web.Week, web.OnDeprecated())
	}
	if got := look(); got != nil || counted.got[http.StatusNotModified] != 2*len(names) { // the report asked with its ETag too
		t.Errorf("with nothing new: %v, and %v", got, counted.got)
	}

	c := npmtest.New(t, s.registry, world.CIToken)
	c.Write("package.json", `{"name":"@acme/web","version":"2.3.0"}`)
	c.Must("npm", "publish", "--access=public")
	c.Must("npm", "dist-tag", "rm", "@acme/web", "next")
	c.Must("npm", "deprecate", "@acme/web@2.0.0", "Use 2.3.0")
	c.Must("npm", "undeprecate", "@acme/web@1.2.1")
	want := []string{
		"@acme/web: 2.3.0 published at 2026-01-01T08:00:28Z", "@acme/web: latest is 2.3.0", "@acme/web: next is gone",
		"@acme/web: 2.0.0 is deprecated: Use 2.3.0", "@acme/web: 1.2.1 is no longer deprecated",
	}
	if got := look(); !reflect.DeepEqual(got, want) {
		t.Errorf("%q\nwant %q", got, want)
	}

	npmtest.New(t, s.registry, "").Must("npm", "pack", "@acme/web")
	s.harness(http.MethodPost, "clock", `{"advance":"24h"}`)
	next, err := r.Read(t.Context(), world.Web)
	if err != nil {
		t.Fatal(err)
	}
	last := next[0].Year[364]
	if last.Day != "2026-01-01" || last.Downloads < 1000 || !reflect.DeepEqual(next[0].Year[:364], year[0].Year[1:]) {
		t.Errorf("a day later the last day is %v", last)
	}
	if week := next[0].Week; week[len(week)-1] != (stats.Share{Version: "2.3.0", Downloads: 1}) {
		t.Errorf("and the week %v", week)
	}
}
