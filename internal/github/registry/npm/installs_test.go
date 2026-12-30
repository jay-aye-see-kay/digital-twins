package npm_test

import (
	"bytes"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgnpm"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	secret  = "@acme/secret" // private, and linked to nothing
	missing = "@acme/absent" // which isn't there, and is as long a name as the two that hide
	short   = "application/vnd.npm.install-v1+json"
	// npmAccept is what npm's client asks for to install (pacote).
	npmAccept = short + "; q=1.0, application/json; q=0.8, */*"

	pusher   = "pusher"
	appTok   = "pusher-token"  // ends in an hour
	writeTok = "writer-token"  // likewise, and may publish
	noAppTok = "outsider-app"  // an App's without the packages permission
	bareTok  = "alice-no-pkgs" // a user's without a packages scope

	saysScope = `{"error":"Permission permission_denied: The token provided does not match expected scopes."}` + "\n"
)

func saysMissing(name string) string {
	return `{"error":"npm package \"` + name + `\" does not exist under owner \"acme\""}` + "\n"
}

// registryOf serves the packages story's twin's npm registry, with one package
// more. Every user has a token "<login>-packages", which may read packages, and
// "<login>-publishes", which may publish them too.
type registryOf struct {
	t     *testing.T
	twin  *twintest.Twin
	blobs *blob.Store
	dir   string // the blobs'
	srv   *httptest.Server
}

func start() time.Time { return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC) }

func newRegistry(t *testing.T) *registryOf {
	t.Helper()
	seed, err := world.StoryJSONL(world.StoryPackages)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	store, dir := newStore(t)
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed), Blobs: store})
	if err != nil {
		t.Fatal(err)
	}
	f := &registryOf{t: t, twin: tw, blobs: store, dir: dir, srv: httptest.NewServer(npm.New(tw.Twin, ""))}
	t.Cleanup(func() {
		f.srv.Close()
		if err := errors.Join(tw.Close(), store.Close()); err != nil {
			t.Error(err)
		}
	})
	for _, v := range world.Viewers() {
		if v.Login != "" && v.Login != world.AppBot {
			f.do(v.Login, orgdomain.TokenIssued{Token: v.Login + "-packages", Login: v.Login, Scopes: []string{"read:packages"}})
			f.do(v.Login, orgdomain.TokenIssued{Token: v.Login + "-publishes", Login: v.Login, Scopes: []string{"write:packages"}})
		}
	}
	f.do(world.Alice, orgdomain.TokenIssued{Token: bareTok, Login: world.Alice, Scopes: []string{"repo"}})
	hour := start().Add(time.Hour)
	for _, app := range []struct {
		slug, token string
		perms       map[string]string
	}{
		{pusher, appTok, map[string]string{"metadata": "read", "packages": "read"}},
		{"writer", writeTok, map[string]string{"metadata": "read", "packages": "write"}},
		{"outsider", noAppTok, map[string]string{"metadata": "read"}},
	} {
		slug := app.slug
		f.do(world.Owner, orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: world.Org, Permissions: app.perms})
		installation := f.do(world.Owner, orgdomain.AppInstalled{App: slug, Org: world.Org, Selection: orgdomain.SelectionAll, Permissions: app.perms})
		f.do(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: app.token, Login: slug + orgdomain.BotSuffix, Installation: installation, ExpiresAt: &hour})
	}
	f.do(world.Owner, pkgtest.NPM(secret, "1.0.0", "", "module.exports = 1\n", "latest"))
	return f
}

// do appends an event, and returns its sequence number.
func (f *registryOf) do(actor string, p eventlog.Payload) int64 {
	f.t.Helper()
	line := mustJSON(f.t, map[string]any{"actor": actor, "type": p.EventType(), "payload": p})
	events, _, err := f.twin.Append(strings.NewReader(line))
	if err != nil {
		f.t.Fatal(err)
	}
	return events[0].Seq
}

type answer struct {
	status int
	header http.Header
	body   string
}

// String is all of an answer that could tell one from another, but for its
// request ID.
func (a answer) String() string {
	h := a.header.Clone()
	h.Del("X-Github-Request-Id")
	return fmt.Sprintf("%d %v %s", a.status, h, a.body)
}

// send sends a request, with the bearer unless it is "", and follows no redirect.
// headers are names and values in turn.
func (f *registryOf) send(method, url, bearer string, headers ...string) answer {
	f.t.Helper()
	return f.sendBody(method, url, bearer, nil, headers...)
}

func (f *registryOf) sendBody(method, url, bearer string, in io.Reader, headers ...string) answer {
	f.t.Helper()
	if strings.HasPrefix(url, "/") {
		url = f.srv.URL + url
	}
	req, err := http.NewRequestWithContext(f.t.Context(), method, url, in)
	if err != nil {
		f.t.Fatal(err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for pair := range slices.Chunk(headers, 2) {
		req.Header.Set(pair[0], pair[1])
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	body, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return answer{res.StatusCode, res.Header, string(body)}
}

func (f *registryOf) get(url, bearer string, headers ...string) answer {
	f.t.Helper()
	return f.send(http.MethodGet, url, bearer, headers...)
}

// at is a package's path as npm's client writes it.
func at(name string) string { return "/" + strings.Replace(name, "/", "%2f", 1) }

// packument is as much of one as a client reads to install.
type packument struct {
	Name     string            `json:"name"`
	Tags     map[string]string `json:"dist-tags"`
	Versions map[string]struct {
		Dependencies map[string]string `json:"dependencies"`
		Dist         struct {
			Tarball   string `json:"tarball"`
			Integrity string `json:"integrity"`
		} `json:"dist"`
	} `json:"versions"`
}

func (f *registryOf) packument(name, bearer string) packument {
	f.t.Helper()
	a := f.get(at(name), bearer, "Accept", npmAccept)
	var p packument
	if err := json.Unmarshal([]byte(a.body), &p); err != nil || a.status != http.StatusOK {
		f.t.Fatalf("%s: %s, %v", name, a, err)
	}
	return p
}

// release is a version's three numbers, and whether it isn't a prerelease.
func release(version string) (n [3]int, ok bool) {
	parts := strings.Split(version, ".")
	if len(parts) != len(n) {
		return n, false
	}
	for i, part := range parts {
		var err error
		if n[i], err = strconv.Atoi(part); err != nil {
			return n, false
		}
	}
	return n, true
}

// caret is the highest version that a range such as ^1.0.0 takes: of the same
// major number, no lower, and no prerelease.
func (p packument) caret(t *testing.T, wanted string) string {
	t.Helper()
	least, ok := release(strings.TrimPrefix(wanted, "^"))
	if !ok || !strings.HasPrefix(wanted, "^") || least[0] == 0 {
		t.Fatalf("the test can't read the range %s", wanted)
	}
	best, found := least, ""
	for version := range p.Versions {
		if n, ok := release(version); ok && n[0] == least[0] && slices.Compare(n[:], best[:]) >= 0 {
			best, found = n, version
		}
	}
	return found
}

// TestConsumerInstallsFromNPM is an install, by a client that is the test's own:
// it reads a package, resolves its dependency's range, follows each tarball's URL
// and checks what comes against the integrity.
func TestConsumerInstallsFromNPM(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	const token = "tom-packages" // who reads acme/depot
	pallet := f.packument(world.NPMPallet, token)
	chosen := pallet.Tags["latest"]
	wanted := pallet.Versions[chosen].Dependencies[world.NPMLabel]
	label := f.packument(world.NPMLabel, token)
	resolved := label.caret(t, wanted)
	if chosen != "0.1.0" || wanted != "^1.0.0" || resolved != "1.1.0" {
		t.Fatalf("%s@%s wants a label of %s, which is %s", world.NPMPallet, chosen, wanted, resolved)
	}
	for name, dist := range map[string]struct{ url, integrity string }{
		"pallet": {pallet.Versions[chosen].Dist.Tarball, pallet.Versions[chosen].Dist.Integrity},
		"label":  {label.Versions[resolved].Dist.Tarball, label.Versions[resolved].Dist.Integrity},
	} {
		if !strings.HasPrefix(dist.url, f.srv.URL+"/") {
			t.Fatalf("%s is at %s, which isn't the twin", name, dist.url)
		}
		a := f.get(dist.url, token)
		a = f.get(a.header.Get("Location"), "") // no token: the ticket is enough
		sum := sha512.Sum512([]byte(a.body))
		if got := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); a.status != http.StatusOK || got != dist.integrity {
			t.Errorf("%s: %d, %s; want %s", name, a.status, got, dist.integrity)
		}
	}
}

// Each viewer's answer for a package that is public, inherited, private or not
// there, over each of the three paths. A package that can't be read is told from
// one that isn't there by its name alone.
func TestWhoInstalls(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	const no = "no"
	for bearer, want := range map[string][4]string{
		// label, pallet, secret, absent
		"":                       {"token", no, no, no},
		"owen-packages":          {"yes", "yes", "yes", no},
		"tom-packages":           {"yes", "yes", no, no},
		"alice-packages":         {"yes", "yes", no, no},
		"erin-packages":          {"yes", no, no, no},
		"frank-packages":         {"yes", no, no, no},
		appTok:                   {"yes", "yes", "K5", no},
		noAppTok:                 {"scope", "scope", "scope", "scope"},
		bareTok:                  {"scope", "scope", "scope", "scope"},
		"nobody-issued-this-one": {"bad", "K16", "K16", "K16"},
	} {
		none := f.get(at(missing), bearer).String()
		for i, name := range []string{world.NPMLabel, world.NPMPallet, secret, missing} {
			_, bare, _ := strings.Cut(name, "/")
			for _, path := range []string{at(name), "/" + name, "/-/package" + at(name) + "/dist-tags", "/download/" + name + "/1.0.0/none"} {
				if a := f.get(path, bearer); !answers(a, want[i], bare, path) {
					t.Errorf("%q, %s: %s, want %s", bearer, path, a, want[i])
				}
			}
			if hidden := f.get(at(name), bearer).String(); want[i] == no && strings.Replace(hidden, bare, "absent", 1) != none {
				t.Errorf("%q: %s is %s, and what isn't there %s", bearer, name, hidden, none)
			}
		}
	}
}

// answers is whether an answer is what the word means: "yes", "no", "scope", "token"
// and "bad" for GitHub's words with no token and with a bad one, or an open question
// that is named.
func answers(a answer, want, name, path string) bool {
	switch want {
	case "yes":
		if strings.HasPrefix(path, "/download/") { // the test made its hash up
			return a.status == http.StatusNotFound
		}
		return a.status == http.StatusOK
	case "no":
		return a.status == http.StatusNotFound && a.body == saysMissing(name) && a.header.Get("Content-Type") == "text/plain; charset=utf-8"
	case "token":
		return a.status == http.StatusUnauthorized && a.body == saysNoToken
	case "bad":
		return a.status == http.StatusUnauthorized && a.body == saysBadToken
	case "scope":
		return a.status == http.StatusForbidden && a.body == saysScope
	}
	return a.status == http.StatusNotImplemented && strings.HasPrefix(a.body, `{"error":"`) && strings.Contains(a.body, "("+want+")")
}

// What ends a token, or takes the package away, stops the next request.
func TestAnInstallIsCheckedEachTime(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	url := f.packument(world.NPMPallet, "tom-packages").Versions["0.1.0"].Dist.Tarball
	refused := func(what, bearer, want string) {
		t.Helper()
		for _, path := range []string{at(world.NPMPallet), url} {
			if a := f.get(path, bearer); a.status == http.StatusOK || a.status == http.StatusTemporaryRedirect || !strings.Contains(a.body, want) {
				t.Errorf("%s: %s, want %s", what, a, want)
			}
		}
	}
	if a := f.get(url, appTok); a.status != http.StatusTemporaryRedirect {
		t.Errorf("an App's token: %s", a)
	}
	f.do(world.Owner, orgdomain.AppInstallationSuspended{App: pusher, Org: world.Org})
	refused("a suspended installation's token", appTok, "W160")
	f.do(world.Owner, orgdomain.AppInstallationUnsuspended{App: pusher, Org: world.Org})
	if a := f.get(url, appTok); a.status != http.StatusTemporaryRedirect {
		t.Errorf("an App's token, no longer suspended: %s", a)
	}
	if _, err := f.twin.AdvanceClock(time.Hour); err != nil {
		t.Fatal(err)
	}
	refused("a token that has expired", appTok, "(K16)")
	f.do(orgdomain.HarnessActor, orgdomain.TokenRevoked{Token: "tom-packages"})
	refused("a token that was revoked", "tom-packages", "(K16)")
	f.do(world.Owner, pkgdomain.PackageDeleted{Kind: pkgdomain.NPM, Package: world.NPMPallet})
	refused("a package that was deleted", "alice-packages", "does not exist under owner")
}

// reads are the paths that read a package: its packument, two ways, its dist-tags
// and a tarball.
func reads(name string) []string {
	return []string{at(name), "/" + name, "/-/package" + at(name) + "/dist-tags", "/download/" + name + "/1.0.0/none"}
}

// A token that is good for nothing learns that a public package is there, as it does
// of GitHub, and of a private one no more than of one that isn't: the answers are the
// same to the byte. It is no matter how the token went bad.
func TestABadTokenTellsNothing(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	if _, err := f.twin.AdvanceClock(time.Hour); err != nil { // which ends the App's
		t.Fatal(err)
	}
	f.do(orgdomain.HarnessActor, orgdomain.TokenRevoked{Token: "owen-packages"}) // whose owner reads them all
	bearers := []string{"nobody-issued-this-one", "owen-packages", appTok}
	for _, bearer := range bearers {
		for i := range reads(missing) {
			f.checkBadRead(http.MethodGet, bearer, i)
			f.checkBadRead(http.MethodHead, bearer, i)
		}
		// A write says as little, of a public one too.
		none := f.put(at(missing), bearer, "{}").String()
		for _, name := range []string{world.NPMLabel, world.NPMPallet, secret} {
			if a := f.put(at(name), bearer, "{}"); a.status != http.StatusNotImplemented || a.String() != none {
				t.Errorf("%q, a publish of %s: %s\nand of what isn't there %s", bearer, name, a, none)
			}
		}
	}
	// Nor that there was a public one.
	f.do(world.Owner, pkgdomain.PackageDeleted{Kind: pkgdomain.NPM, Package: world.NPMLabel})
	if gone, none := f.get(at(world.NPMLabel), bearers[0]), f.get(at(missing), bearers[0]); gone.String() != none.String() {
		t.Errorf("a public one that was deleted is %s\nand what isn't there %s", gone, none)
	}
}

// checkBadRead reads each package by the one of its paths with a bad token.
func (f *registryOf) checkBadRead(method, bearer string, path int) {
	f.t.Helper()
	public := f.send(method, reads(world.NPMLabel)[path], bearer)
	if public.status != http.StatusUnauthorized || method == http.MethodGet && public.body != saysBadToken ||
		public.header.Get("Content-Length") != strconv.Itoa(len(saysBadToken)) {
		f.t.Errorf("%q, %s of a public one: %s", bearer, method, public)
	}
	none := f.send(method, reads(missing)[path], bearer)
	if none.status != http.StatusNotImplemented || method == http.MethodGet && !strings.Contains(none.body, "(K16)") {
		f.t.Errorf("%q, %s of what isn't there: %s", bearer, method, none)
	}
	for _, name := range []string{secret, world.NPMPallet} {
		if a := f.send(method, reads(name)[path], bearer); strings.ReplaceAll(a.String(), name, missing) != none.String() {
			f.t.Errorf("%q, %s: %s is %s\nand what isn't there %s", bearer, method, name, a, none)
		}
	}
}

// dist is a version of the secret's, as the registry serves it.
func (f *registryOf) dist(version string) string {
	f.t.Helper()
	for _, e := range f.twin.EventsAfter(0) {
		if p, ok := e.Payload.(pkgdomain.NPMVersionPublished); ok && p.Package == secret && p.Version == version {
			h := npmdoc.NewDistHash()
			_, _ = h.Write(p.Tarball.Data)
			d := h.Dist()
			return `"dist":{"integrity":"` + d.Integrity + `","shasum":"` + d.Shasum + `","tarball":"` + f.srv.URL + `/download/@acme/secret/` + version + `/` + d.Shasum + `"}`
		}
	}
	f.t.Fatalf("no %s", version)
	return ""
}

func TestThePackument(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	published, err := pkgnpm.Package{Name: secret, Version: "1.10.0", Fields: []pkgnpm.Field{
		{Key: "description", Value: "<a> & b"}, {Key: "homepage", Value: "https://acme.test"},
		{Key: "scripts", Value: map[string]string{"postinstall": "node x.js"}},
		{Key: "os", Value: []string{"linux"}}, {Key: "zeta", Value: 1}, {Key: "bin", Value: map[string]string{"x": "x.js"}},
	}}.Publish("latest")
	if err != nil {
		t.Fatal(err)
	}
	f.do(world.Owner, published)
	f.do(world.Owner, pkgtest.NPM(secret, "1.9.0", "", "nine\n", "old"))

	dist := f.dist
	head := func(version string) string {
		return `"` + version + `":{"name":"@acme/secret","version":"` + version + `",`
	}
	tags := `"dist-tags":{"latest":"1.10.0","old":"1.9.0"},"versions":{`
	const at0 = `"2026-01-01T00:00:00.000Z"`
	id := func(version string) string { return `"_id":"@acme/secret@` + version + `",` }
	// What was published is served as it was written, its escapes too.
	full := `{"_id":"@acme/secret","name":"@acme/secret",` + tags +
		head("1.0.0") + id("1.0.0") + dist("1.0.0") + `},` +
		head("1.10.0") + `"description":"\u003ca\u003e \u0026 b","homepage":"https://acme.test","scripts":{"postinstall":"node x.js"},"os":["linux"],"zeta":1,"bin":{"x":"x.js"},` +
		id("1.10.0") + dist("1.10.0") + `},` +
		head("1.9.0") + id("1.9.0") + dist("1.9.0") + `}},` +
		`"time":{"created":` + at0 + `,"modified":` + at0 + `,"1.0.0":` + at0 + `,"1.10.0":` + at0 + `,"1.9.0":` + at0 + `},` +
		`"description":"\u003ca\u003e \u0026 b","homepage":"https://acme.test"}`
	abbreviated := `{"name":"@acme/secret","modified":` + at0 + `,` + tags +
		head("1.0.0") + dist("1.0.0") + `},` +
		head("1.10.0") + `"os":["linux"],"bin":{"x":"x.js"},` + dist("1.10.0") + `,"hasInstallScript":true},` +
		head("1.9.0") + dist("1.9.0") + `}}}`

	for accept, isShort := range map[string]bool{
		npmAccept:                               true,
		short:                                   true,
		"application/json, " + short:            true,
		"application/json":                      false, // npm view's
		"*/*":                                   false,
		"text/html":                             false,
		short + ";q=0":                          false,
		short + ";q=0.5, " + "application/json": false,
	} {
		media, body := "application/json", full
		if isShort {
			media, body = short, abbreviated
		}
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			a := f.send(method, at(secret), "owen-packages", "Accept", accept)
			want := body
			if method == http.MethodHead {
				want = ""
			}
			if a.status != http.StatusOK || a.body != want || a.header.Get("Content-Type") != media || a.header.Get("Vary") != "Accept" {
				t.Errorf("%s, Accept %s: %s\nwant %s", method, accept, a, want)
			}
		}
	}
	if a := f.get("/-/package"+at(secret)+"/dist-tags", "owen-packages"); a.status != http.StatusOK || a.body != `{"latest":"1.10.0","old":"1.9.0"}` || a.header.Get("Content-Type") != "application/json" {
		t.Errorf("dist-tags: %s", a)
	}
}

func TestTarballs(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	const token = "tom-packages"
	label := f.packument(world.NPMLabel, token)
	url := label.Versions["1.1.0"].Dist.Tarball
	a := f.get(url, token)
	location := a.header.Get("Location")
	if a.status != http.StatusTemporaryRedirect || a.body != "" || !strings.HasPrefix(location, f.srv.URL+"/_blobs/sha256:") {
		t.Fatalf("a tarball is %s", a)
	}
	whole := f.get(location, "")
	if whole.status != http.StatusOK || whole.header.Get("Content-Type") != "application/octet-stream" || whole.header.Get("Content-Length") != strconv.Itoa(len(whole.body)) {
		t.Errorf("where it leads: %s", whole)
	}
	if a := f.get(location, "", "Range", "bytes=3-9"); a.status != http.StatusPartialContent || a.body != whole.body[3:10] {
		t.Errorf("a range of it: %s", a)
	}
	shasum := url[strings.LastIndex(url, "/")+1:]
	for path, status := range map[string]int{
		"/download/@acme/label/1.1.0/" + shasum:                 http.StatusTemporaryRedirect,
		"/download/@ACME/label/1.1.0/" + shasum:                 http.StatusTemporaryRedirect, // an owner's case
		"/download/@acme%2flabel/1.1.0/" + shasum:               http.StatusTemporaryRedirect,
		"/download/@acme/label/1.0.0/" + shasum:                 http.StatusNotFound,
		"/download/@acme/label/9.9.9/" + shasum:                 http.StatusNotFound,
		"/download/@acme/label/1.1.0/" + shasum[1:]:             http.StatusNotFound,
		"/_blobs/" + digest.FromString("nothing").String():      http.StatusForbidden,
		"/_blobs/?" + location[strings.Index(location, "?")+1:]: http.StatusForbidden,
	} {
		if a := f.get(path, token); a.status != status {
			t.Errorf("%s: %s, want %d", path, a, status)
		}
	}
}

// What has no answer is refused, by name, in the registry's shape.
func TestNPMRefusals(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	for _, c := range []struct{ method, path, says string }{
		{http.MethodGet, "/left-pad", "a package with no scope (K14)"},
		{http.MethodGet, at(world.NPMLabel) + "/1.0.0", "GET /@acme%2flabel/1.0.0"},
		{http.MethodGet, "/-/whoami", "GET /-/whoami"},
		{http.MethodGet, "/-/v1/search?text=label", "GET /-/v1/search"},
		{http.MethodPost, "/-/npm/v1/security/advisories/bulk", "POST /-/npm/v1/security/advisories/bulk"},
		{http.MethodGet, "/-/package" + at(world.NPMLabel) + "/dist-tags/next", "GET /-/package/@acme%2flabel/dist-tags/next"},
		{http.MethodPost, "/-/package" + at(world.NPMLabel) + "/dist-tags", "POST /-/package/@acme%2flabel/dist-tags"},
		{http.MethodDelete, at(world.NPMLabel), "DELETE /@acme%2flabel"},
		{http.MethodDelete, "/-/ping", "DELETE /-/ping"},
		{http.MethodPost, "/-/stage/package" + at(world.NPMLabel), "POST /-/stage/package/@acme%2flabel"},
		{http.MethodPut, at(world.NPMLabel) + "/-rev/undefined", "npm unpublish (K15): REST deletes a package or a version"},
		{http.MethodDelete, at(world.NPMLabel) + "/-rev/1-a", "npm unpublish (K15): REST deletes a package or a version"},
		{http.MethodDelete, "/download/@acme/label/1.0.0/abc/-rev/undefined", "npm unpublish (K15): REST deletes a package or a version"},
	} {
		a := f.send(c.method, c.path, "owen-packages")
		if a.status != http.StatusNotImplemented || a.body != `{"error":"not implemented by the twin: `+c.says+"\"}\n" {
			t.Errorf("%s %s: %s", c.method, c.path, a)
		}
	}
	basic := base64.StdEncoding.EncodeToString([]byte("tom:tom-packages"))
	if a := f.get(at(world.NPMLabel), "", "Authorization", "Basic "+basic); a.status != http.StatusNotImplemented || !strings.Contains(a.body, "(K38)") {
		t.Errorf("npm's _auth: %s", a)
	}
	for path, name := range map[string]string{"/@ACME%2flabel": "", "/@acme%2fLabel": "Label", "/@acme%2f.label": ".label"} {
		a := f.get(path, "owen-packages")
		if name == "" && a.status != http.StatusOK || name != "" && (a.status != http.StatusNotFound || a.body != saysMissing(name)) {
			t.Errorf("%s: %s", path, a)
		}
	}
}

// An install that has begun ends well, though the package is deleted and the
// file is taken away. The tarball is far more than the sockets hold, so the twin
// is still in the middle of it, and answers others.
func TestATarballOutlivesItsPackage(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	tarball := bytes.Repeat([]byte("0123456789abcdef"), 2<<20) // 32 MiB
	big := body(pkgtest.NPM("@acme/big", "1.0.0", "", "", "latest"))
	start := strings.Index(big, `"data":"`) + len(`"data":"`)
	h := npmdoc.NewDistHash()
	_, _ = h.Write(tarball)
	small := pkgtest.NPM("@acme/big", "1.0.0", "", "", "latest")
	old := npmdoc.NewDistHash()
	_, _ = old.Write(small.Tarball.Data)
	big = big[:start] + base64.StdEncoding.EncodeToString(tarball) + big[start+strings.Index(big[start:], `"`):]
	big = strings.NewReplacer(old.Dist().Integrity, h.Dist().Integrity, old.Dist().Shasum, h.Dist().Shasum,
		`"length":`+strconv.FormatInt(small.Tarball.Size, 10), `"length":`+strconv.Itoa(len(tarball))).Replace(big)
	p, err := npm.ReadPublish(strings.NewReader(big), f.blobs, named(t, "@acme/big"))
	if err != nil {
		t.Fatal(err)
	}
	f.do(world.Owner, p.Event())

	location := f.get(f.packument("@acme/big", "owen-packages").Versions["1.0.0"].Dist.Tarball, "owen-packages").header.Get("Location")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, location, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	got := make([]byte, 1000, len(tarball))
	if _, err := io.ReadFull(res.Body, got); err != nil {
		t.Fatal(err)
	}
	f.do(world.Owner, pkgdomain.PackageDeleted{Kind: pkgdomain.NPM, Package: "@acme/big"})
	if a := f.get("/@acme%2fbig", "owen-packages"); a.status != http.StatusNotFound || a.body != saysMissing("big") {
		t.Errorf("an install that begins now: %s", a)
	}
	d := p.Event().Tarball.Digest
	if err := os.Remove(filepath.Join(f.dir, "sha256", d.Encoded()[:2], d.Encoded())); err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(res.Body)
	if err != nil || !bytes.Equal(append(got, rest...), tarball) {
		t.Errorf("the tarball ended with %d bytes more, %v", len(rest), err)
	}
}

// Installing is no event, and the same seed gives the same tickets, which aren't
// the container registry's.
func TestInstallsAreDeterministicAndNoEvent(t *testing.T) {
	t.Parallel()
	tickets := make([]string, 0, 2)
	for range 2 {
		f := newRegistry(t)
		before := f.twin.Status().Seq
		a := f.get(f.packument(world.NPMPallet, "tom-packages").Versions["0.1.0"].Dist.Tarball, "tom-packages")
		f.get(a.header.Get("Location"), "")
		tickets = append(tickets, strings.TrimPrefix(a.header.Get("Location"), f.srv.URL))
		if after := f.twin.Status().Seq; after != before {
			t.Errorf("%d events, and %d after an install", before, after)
		}
	}
	if tickets[0] == "" || tickets[0] != tickets[1] {
		t.Errorf("tickets %v", tickets)
	}
}

// script scripts a fault rule on the npm registry.
func (f *registryOf) script(rule faultdomain.Rule) {
	f.t.Helper()
	rule.Registry = faultdomain.RegistryNPM
	f.do(orgdomain.HarnessActor, faultdomain.FaultScripted{Rule: rule})
}
