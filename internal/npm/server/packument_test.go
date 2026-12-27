package server_test

import (
	"bytes"
	"crypto/md5" //nolint:gosec // G501: npm's ETag
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

const shortForm = "application/vnd.npm.install-v1+json; q=1.0, application/json; q=0.8, */*"

// ask is a GET with some headers.
func (f *fixture) ask(method, path string, headers ...string) answer {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.url+path, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	for pair := range slices.Chunk(headers, 2) {
		req.Header.Set(pair[0], pair[1])
	}
	return f.do(req)
}

// TestConsumerPollsAPackage as a dashboard does: with the ETag it was given, which is a 304
// until something is published.
func TestConsumerPollsAPackage(t *testing.T) {
	t.Parallel()
	f := serve(t, base().Publish("alice", pack("@acme/web", "1.0.0"), story.Public), manual(t))
	first, short := f.ask(http.MethodGet, "/@acme%2fweb"), f.ask(http.MethodGet, "/@acme%2fweb", "Accept", shortForm)
	for _, a := range []answer{first, short} {
		sum := md5.Sum([]byte(a.raw)) //nolint:gosec // G401: likewise
		if want := `"` + hex.EncodeToString(sum[:]) + `"`; a.header.Get("ETag") != want || a.header.Get("Content-Length") != strconv.Itoa(len(a.raw)) {
			t.Errorf("%v, want %s and %d", a.header, want, len(a.raw))
		}
	}
	etag := first.header.Get("ETag")
	for _, c := range []struct {
		match, accept string
		status        int
	}{
		{etag, "", 304}, {"W/" + etag, "", 304}, {`"x", ` + etag, "application/json", 304}, {"*", "", 304}, {etag, shortForm, 200},
		{short.header.Get("ETag"), shortForm, 304}, {`"x"`, "", 200}, {strings.Trim(etag, `"`), "", 200},
	} {
		if got := f.ask(http.MethodGet, "/@acme%2fweb", "If-None-Match", c.match, "Accept", c.accept); got.status != c.status || (got.raw == "") != (c.status == 304) {
			t.Errorf("If-None-Match %s, Accept %s: %d with %d bytes", c.match, c.accept, got.status, len(got.raw))
		}
	}
	// Before a write npm's client asks for what nothing kept: there is nothing to keep it by.
	if got := f.ask(http.MethodGet, "/@acme%2fweb?write=true", "If-None-Match", etag); got.status != 200 || got.raw != first.raw || got.header.Get("ETag")+got.header.Get("Last-Modified") != "" {
		t.Errorf("write=true: %d %v", got.status, got.header)
	}
	head := f.ask(http.MethodHead, "/@acme%2fweb")
	if head.status != 200 || head.raw != "" || head.header.Get("ETag") != etag || head.header.Get("Content-Length") != strconv.Itoa(len(first.raw)) {
		t.Errorf("HEAD: %d %v", head.status, head.header)
	}
	if got := f.ask(http.MethodHead, "/@acme%2fweb", "If-None-Match", etag); got.status != 304 {
		t.Errorf("HEAD, conditional: %d", got.status)
	}
	if _, _, err := f.twin.AdvanceClock(time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.publish("bob-ci", "@acme/web", document(t, pack("@acme/web", "1.1.0"), nil)); got.raw != success {
		t.Fatal(got)
	}
	next := f.ask(http.MethodGet, "/@acme%2fweb", "If-None-Match", etag)
	if next.status != 200 || !strings.Contains(next.raw, `"dist-tags":{"latest":"1.1.0"}`) || !strings.Contains(next.raw, `"modified":"2026-01-01T02:00:00.000Z","1.0.0":"2026-01-01T00:00:`) {
		t.Errorf("after a publish: %d %s", next.status, next.raw)
	}
	if !strings.Contains(first.raw, `"_rev":"1-`) || !strings.Contains(next.raw, `"_rev":"2-`) || next.header.Get("Last-Modified") != "Thu, 01 Jan 2026 02:00:00 GMT" {
		t.Errorf("the revisions: %.80s, %.80s; %s", first.raw, next.raw, next.header.Get("Last-Modified"))
	}
}

// TestWhatIsKeptIsWhatThereIs: after each of many changes, a twin that kept a package's
// pieces from before says the same of it, to the byte, as one that is made from its log.
func TestWhatIsKeptIsWhatThereIs(t *testing.T) {
	t.Parallel()
	f := serve(t, base().Do("alice", ci("alice", "*")), manual(t))
	event := func(line string) {
		t.Helper()
		if got := f.send(http.MethodPost, "/_twin/events", "", line); got.status != 200 {
			t.Fatal(got)
		}
	}
	release := func(version string, access any, tags map[string]string) {
		t.Helper()
		p := npmpack.Package{Name: "@acme/web", Version: version, Fields: []npmdoc.Member{
			{Key: "readme", Value: strings.Repeat("é", 40<<10)}, {Key: "keywords", Value: []string{version}}, {Key: "scripts", Value: map[string]string{"install": "make"}},
			{Key: "funding", Value: "https://x.test"}, {Key: "os", Value: []string{"linux"}}, {Key: "engines", Value: map[string]string{"node": ">=20"}}, {Key: "type", Value: "module"},
		}}
		if got, _ := f.publish("alice-ci", "@acme/web", document(t, p, access, func(doc map[string]any) { doc["dist-tags"] = tags })); got.raw != success {
			t.Fatal(got)
		}
	}
	for i, change := range []func(){
		func() { release("1.0.0", "public", map[string]string{"next": "1.0.0"}) },
		func() { release("2.0.0-rc.1", nil, map[string]string{"next": "2.0.0-rc.1"}) },
		func() { event(`{"actor":"alice","type":"org_member_removed","payload":{"org":"acme","user":"bob"}}`) },
		func() { release("0.9.0", nil, map[string]string{"latest": "0.9.0", "old": "0.9.0"}) },
		func() { event(`{"actor":"zed","type":"user_created","payload":{"name":"zed","email":"z@acme.test"}}`) },
		func() {
			event(`{"actor":"alice","type":"org_member_set","payload":{"org":"acme","user":"zed","role":"owner"}}`)
		},
	} {
		change()
		var saved bytes.Buffer
		if err := f.twin.Save(&saved); err != nil {
			t.Fatal(err)
		}
		fresh := loadWith(t, saved.Bytes(), manual(t), f.blobs)
		for _, accept := range []string{"", shortForm} {
			ask := func(f *fixture) string {
				return strings.ReplaceAll(f.ask(http.MethodGet, "/@acme%2fweb", "Accept", accept).raw, f.url, "http://twin")
			}
			if a, b := ask(f), ask(fresh); a != b || a == "" {
				t.Errorf("change %d: kept\n%.2000s\nand made anew\n%.2000s", i, a, b)
			}
		}
	}
	got := f.ask(http.MethodGet, "/@acme%2fweb").raw
	if !strings.Contains(got, `"dist-tags":{"next":"2.0.0-rc.1","latest":"0.9.0","old":"0.9.0"}`) || !strings.Contains(got, `"keywords":["0.9.0"],"maintainers":[{"name":"alice"`) ||
		!strings.Contains(got, `"readme":"`+strings.Repeat("é", 32<<10)+`","readmeFilename":""}`) {
		t.Errorf("the package: %.3000s", got)
	}
	short := f.ask(http.MethodGet, "/@acme%2fweb", "Accept", shortForm).raw
	if !strings.Contains(short, `"engines":{"node":">=20"},"hasInstallScript":true,"funding":"https://x.test","os":["linux"]}`) || strings.Contains(short, `"type"`) {
		t.Errorf("for an install: %s", short)
	}
}

// TestOneVersion by its number and by each tag, and its tarball.
func TestOneVersion(t *testing.T) {
	t.Parallel()
	w := base().Publish("alice", pack("@acme/web", "1.0.0-rc.1"), story.Public, story.Tagged("next")).Publish("alice", pack("@acme/web", "1.0.0"))
	f := serve(t, w, manual(t))
	for asked, want := range map[string]string{"1.0.0": "1.0.0", "latest": "1.0.0", "next": "1.0.0-rc.1", "1.0.0-rc.1": "1.0.0-rc.1"} {
		for _, name := range []string{"/@acme%2fweb/", "/@acme/web/"} {
			if got := f.send(http.MethodGet, name+asked, "", ""); got.status != 200 || !strings.HasSuffix(got.raw, `"_id":"@acme/web@`+want+`","version":"`+want+`"}`) || got.header.Get("ETag") != "" {
				t.Errorf("%s%s: %d %s", name, asked, got.status, got.raw)
			}
		}
	}
	for path, want := range map[string]string{
		"/@acme%2fweb/1.0": `"version not found: 1.0"`, "/@acme%2fweb/v1.0.0": `"version not found: v1.0.0"`, "/@acme%2fweb/%3E%3D1": `"version not found: >=1"`,
		"/@acme%2fnone/1.0.0": `"Not Found"`, "/web/1.0.0": `"Not Found"`,
	} {
		f.want(path, f.send(http.MethodGet, path, "", ""), 404, want)
	}
	packed, err := pack("@acme/web", "1.0.0").Pack("")
	if err != nil {
		t.Fatal(err)
	}
	const tarball = "/@acme/web/-/web-1.0.0.tgz"
	if raw := f.send(http.MethodGet, "/@acme%2fweb/latest", "", "").raw; !strings.Contains(raw, `"tarball":"`+f.url+tarball+`"`) {
		t.Errorf("its address: %s", raw)
	}
	got := f.send(http.MethodGet, tarball, "", "")
	if got.raw != string(packed.Tarball) || got.header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("the tarball: %d, %d bytes, %v", got.status, len(got.raw), got.header)
	}
	if again := f.ask(http.MethodGet, tarball, "If-None-Match", got.header.Get("ETag")); again.status != 304 {
		t.Errorf("the tarball again: %d", again.status)
	}
	if part := f.ask(http.MethodGet, tarball, "Range", "bytes=0-1"); part.status != 206 || part.raw != string(packed.Tarball[:2]) {
		t.Errorf("two bytes of it: %d %q", part.status, part.raw)
	}
	for _, path := range []string{"/@acme/web/-/web-latest.tgz", "/@acme/web/-/web-9.9.9.tgz", "/@acme/web/-/1.0.0.tgz", "/@acme/web/-/web-1.0.0.zip", "/@acme/web/-/other-1.0.0.tgz", "/@acme/none/-/none-1.0.0.tgz"} {
		got := f.send(http.MethodGet, path, "", "")
		f.want(path, got, 404, notFound)
		if got.header.Get("Cache-Control") != "" {
			t.Errorf("%s: %v", path, got.header)
		}
	}
}

// TestThePublicOrigin is where the addresses of tarballs are when the command is told, in
// each of the answers that have one.
func TestThePublicOrigin(t *testing.T) {
	t.Parallel()
	f := serve(t, base().Publish("alice", pack("web", "1.0.0")), manual(t))
	h := server.New(f.twin, "https://registry.acme.test/npm/").Registry
	for path, accept := range map[string]string{"/web": "", "/web?short": shortForm, "/web/1.0.0": ""} {
		req, w := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil), httptest.NewRecorder()
		req.Header.Set("Accept", accept)
		h.ServeHTTP(w, req)
		if !strings.Contains(w.Body.String(), `"tarball":"https://registry.acme.test/npm/web/-/web-1.0.0.tgz"`) {
			t.Errorf("%s: %s", path, w.Body)
		}
	}
}

// TestWhoHasWhat is the lists of packages by user and by organisation, by who asks: what
// is restricted is in none for who can't see it, nor for a token that isn't over it.
func TestWhoHasWhat(t *testing.T) {
	t.Parallel()
	f := serve(t, roles().Do("dev", ci2("dev-narrow", "dev", "@acme/open")), manual(t))
	const both, open = `{"@acme/open":"write","@acme/closed":"write"}`, `{"@acme/open":"write"}`
	for _, c := range []struct {
		path, token string
		status      int
		raw         string
	}{
		{"/-/org/acme/package", "dev-ci", 200, both},
		{"/-/org/acme/package", "reader-ci", 200, both}, // what the organisation has, and not she
		{"/-/org/acme/package", "dev-narrow", 200, open},
		{"/-/org/acme/package", "", 200, open},
		{"/-/org/acme/package", "nobodys", 200, open},
		{"/-/org/dev/package", "", 404, notFound}, // a user: npm's client asks for theirs then
		{"/-/user/dev/package", "dev-ci", 200, both},
		{"/-/user/reader/package", "reader-ci", 200, `{"@acme/open":"read","@acme/closed":"read"}`},
		{"/-/user/reader/package", "", 200, `{"@acme/open":"read"}`},
		{"/-/user/out/package", "dev-ci", 200, `{"loose":"write"}`},
		{"/-/user/apart/package", "", 200, `{}`},
		{"/-/user/acme/package", "", 404, notFound},
		{"/-/package/@acme%2fopen/collaborators", "", 200, `{"owner":"write","admin":"write","dev":"write","reader":"read","writer":"write"}`},
		{"/-/package/@acme%2fclosed/collaborators", "", 404, notFound},
		{"/-/package/@acme%2fclosed/dist-tags", "dev-narrow", 404, `"Not Found"`},
	} {
		authorization := ""
		if c.token != "" {
			authorization = "Bearer " + c.token
		}
		f.want(c.path+" by "+c.token, f.send(http.MethodGet, c.path, authorization, ""), c.status, c.raw)
	}
	// Who may write is who maintains it, and no more than they.
	if got := f.send(http.MethodGet, "/@acme%2fopen", "", "").raw; !strings.Contains(got, `"maintainers":[{"name":"owner","email":"owner@acme.test"},{"name":"admin","email":"admin@acme.test"},{"name":"dev","email":"dev@acme.test"},{"name":"writer","email":"writer@acme.test"}],"readme"`) {
		t.Errorf("maintainers: %s", got)
	}
}

// TestAPackageOfTheFuture appears when it is published, and not before.
func TestAPackageOfTheFuture(t *testing.T) {
	t.Parallel()
	w := base().Publish("alice", pack("web", "1.0.0")).At(newYear().Add(2*time.Hour)).Publish("alice", pack("web", "1.1.0"))
	f := serve(t, w, manual(t))
	etag := f.ask(http.MethodGet, "/web").header.Get("ETag")
	if _, _, err := f.twin.AdvanceClock(59 * time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := f.ask(http.MethodGet, "/web", "If-None-Match", etag); got.status != 304 {
		t.Errorf("a minute before: %d", got.status)
	}
	if _, _, err := f.twin.AdvanceClock(time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := f.ask(http.MethodGet, "/web", "If-None-Match", etag); got.status != 200 || !strings.Contains(got.raw, `"1.1.0":"2026-01-01T02:00:00.000Z"`) {
		t.Errorf("then: %d %s", got.status, got.raw)
	}
}

// TestASeedsPublishesAreJudged as a request's are.
func TestASeedsPublishesAreJudged(t *testing.T) {
	t.Parallel()
	for name, w := range map[string]*story.World{
		"a version twice":    base().Publish("alice", pack("web", "1.0.0")).Publish("alice", pack("web", "1.0.0")),
		"by the harness":     base().Publish("twin", pack("web", "1.0.0")),
		"another's package":  base().Publish("alice", pack("web", "1.0.0")).Publish("bob", pack("web", "1.0.1")),
		"without paying":     base().Publish("alice", pack("@acme/web", "1.0.0")),
		"a tarball changed":  base().Publish("alice", pack("web", "1.0.0"), func(p *pkgdomain.VersionPublished) { p.Tarball.Data = []byte("x") }),
		"two-factor of none": base().Do("eve", orgdomain.UserCreated{Name: "eve", Email: "e@acme.test", TwoFactor: "sms"}),
	} {
		if _, err := w.JSONL(); err == nil {
			t.Errorf("%s: no refusal", name)
		}
	}
}
