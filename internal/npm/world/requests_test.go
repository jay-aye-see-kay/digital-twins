package world_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

type fields = map[string]any

// send makes a request that has to succeed. A path that doesn't begin with a slash is the
// control plane's.
func (s served) send(method, path, token string, body any) {
	s.t.Helper()
	if !strings.HasPrefix(path, "/") {
		path = "/__control/" + path
	}
	raw, err := json.Marshal(body)
	if err != nil {
		s.t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(s.t.Context(), method, s.registry+path, strings.NewReader(string(raw)))
	if err != nil {
		s.t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	if resp.StatusCode/100 != 2 {
		s.t.Fatalf("%s %s: %d", method, path, resp.StatusCode)
	}
}

func escaped(name string) string { return strings.ReplaceAll(name, "/", "%2f") }

// change does over npm's API what npm publish, npm dist-tag and npm deprecate do, with a token
// of who did it.
func (s served) change(token string, ev eventlog.Event) {
	s.t.Helper()
	switch p := ev.Payload.(type) {
	case pkgdomain.VersionPublished:
		access := any(nil)
		if p.Access != "" {
			access = p.Access
		}
		tags := fields{}
		for _, tag := range append(slices.Clone(p.Tags), npmdoc.LatestTag)[:max(1, len(p.Tags))] {
			tags[tag] = p.Version
		}
		s.send(http.MethodPut, "/"+escaped(p.Package), token, fields{
			"_id": p.Package, "name": p.Package, "dist-tags": tags, "versions": fields{p.Version: p.Manifest}, "access": access,
			"_attachments": fields{p.Package + "-" + p.Version + ".tgz": fields{"content_type": "application/octet-stream", "data": base64.StdEncoding.EncodeToString(p.Tarball.Data), "length": len(p.Tarball.Data)}},
		})
	case pkgdomain.DistTagSet:
		s.send(http.MethodPut, "/-/package/"+escaped(p.Package)+"/dist-tags/"+p.Tag, token, p.Version)
	case pkgdomain.VersionsDeprecated:
		var doc fields
		s.read(token, s.registry+"/"+escaped(p.Package)+"?write=true", &doc)
		versions, _ := doc["versions"].(fields)
		for version, words := range p.Versions {
			versions[version].(fields)["deprecated"] = words //nolint:forcetypeassert // the packument's
		}
		s.send(http.MethodPut, "/"+escaped(p.Package), token, doc)
	default:
		s.t.Fatalf("a %s", p.EventType())
	}
}

// TestExampleWorldByRequests: a script with an HTTP client alone tells the example world, and
// npm's API then says of it what it says of the one told in Go, to the byte.
func TestExampleWorldByRequests(t *testing.T) { //nolint:funlen // one script
	t.Parallel()
	told := serve(t)
	clk, err := clock.NewStep(time.Date(2024, time.December, 2, 9, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	s := serveTwin(t, twin.Config{Clock: clk, Rand: rng.New(1)})

	for _, name := range []string{world.Owen, world.Alice, world.Bob} {
		s.send(http.MethodPut, "users/"+name, "", fields{"email": name + "@acme.test", "two_factor": "auth-and-writes"})
	}
	s.send(http.MethodPut, "orgs/acme", "", fields{
		"owner": world.Owen, "paid": true, "members": fields{world.Alice: "developer", world.Bob: "developer"},
		"teams": fields{"developers": fields{"members": []string{world.Owen, world.Alice}}, "readers": fields{"members": []string{world.Bob}}},
	})
	var runs []countdomain.DownloadsCounted
	since := map[string]time.Time{} // that each has a token to publish, tag and deprecate with, which lasts a week
	for _, ev := range world.Base().Events() {
		clock := func(at time.Time) { s.send(http.MethodPost, "clock", "", fields{"set": at}) }
		switch p := ev.Payload.(type) {
		case pkgdomain.VersionPublished, pkgdomain.DistTagSet, pkgdomain.VersionsDeprecated:
			if ev.At.Sub(since[ev.Actor]) > 6*24*time.Hour {
				since[ev.Actor] = ev.At
				clock(ev.At.Add(-time.Second))
				s.send(http.MethodPut, "users/"+ev.Actor, "", fields{"tokens": fields{ev.Actor + ev.At.Format("-2006-01-02"): fields{
					"name": "Setup", "packages": []string{"*"}, "packages_and_scopes_permission": "read-write", "bypass_2fa": true,
				}}})
			}
			clock(ev.At)
			s.change(ev.Actor+since[ev.Actor].Format("-2006-01-02"), ev)
		case countdomain.DownloadsCounted:
			runs = append(runs, p)
		case orgdomain.TokenIssued:
			if p.Token == world.EndedToken {
				clock(ev.At)
				s.send(http.MethodPut, "users/"+world.Alice, "", fields{"tokens": fields{p.Token: fields{
					"name": "Old CI", "scopes": []string{"@acme"}, "packages_and_scopes_permission": "read-write", "bypass_2fa": true, "expires_at": "2025-09-20T00:00:00Z",
				}}})
			}
		}
	}

	s.send(http.MethodPost, "clock", "", fields{"set": "2026-01-01T08:00:00Z"})
	s.send(http.MethodPut, "orgs/acme", "", fields{"teams": fields{"readers": fields{"packages": fields{world.Web: "read-only", world.Billing: "read-only"}}}})
	s.send(http.MethodPut, "users/"+world.Owen, "", fields{"tokens": fields{world.OwenToken: fields{}, world.DashboardToken: fields{
		"name": "Dashboard", "scopes": []string{"@acme"}, "packages_and_scopes_permission": "read-only", "expires_at": "2027-01-01T08:00:00Z",
	}}})
	s.send(http.MethodPut, "users/"+world.Alice, "", fields{"tokens": fields{world.AliceToken: fields{}, world.CIToken: fields{
		"name": "CI", "scopes": []string{"@acme"}, "packages": []string{world.CLI}, "packages_and_scopes_permission": "read-write", "bypass_2fa": true, "expires_at": "2026-04-01T08:00:00Z",
	}}})
	s.send(http.MethodPut, "users/"+world.Bob, "", fields{"tokens": fields{world.BobToken: fields{}}})
	for _, run := range runs {
		s.send(http.MethodPost, "downloads", "", run)
	}

	for _, now := range []string{"2026-01-01T09:00:00Z", "2026-01-20T00:00:00Z"} {
		for _, at := range []served{told, s} {
			at.send(http.MethodPost, "clock", "", fields{"set": now})
		}
		for _, name := range packages() {
			for _, path := range []string{"/" + name, "/-/package/" + escaped(name) + "/dist-tags", "/-/package/" + escaped(name) + "/collaborators", "/-/package/" + escaped(name) + "/visibility"} {
				for _, token := range []string{"", world.OwenToken, world.AliceToken, world.BobToken, world.CIToken, world.DashboardToken, world.EndedToken} {
					same(t, path+" for "+token, told, s, func(of served) (int, http.Header, []byte) { return of.get(token, of.registry+path) })
				}
			}
			for _, path := range []string{"/downloads/range/last-year/" + name, "/versions/" + escaped(name) + "/last-week"} {
				same(t, path, told, s, func(of served) (int, http.Header, []byte) { return of.get("", of.downloads+path) })
			}
		}
	}
}

// same asks two twins the same, which know their own addresses.
func same(t *testing.T, what string, told, s served, ask func(served) (int, http.Header, []byte)) {
	t.Helper()
	status, _, want := ask(told)
	if is, _, got := ask(s); is != status || strings.ReplaceAll(string(got), s.registry, told.registry) != string(want) {
		t.Errorf("%s: by requests %d %.300s\nin Go %d %.300s", what, is, got, status, want)
	}
}
