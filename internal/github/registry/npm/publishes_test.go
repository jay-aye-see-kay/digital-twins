package npm_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	saysWrite    = `{"error":"Permission permission_denied: write_package"}` + "\n"
	saysExists   = `{"error":"Cannot publish over existing version"}` + "\n"
	saysNoToken  = `{"error":"authentication token not provided"}` + "\n"
	saysBadToken = `{"error":"unauthenticated: User cannot be authenticated with the token provided."}` + "\n"
	saysTooLarge = `{"error":"an npm package's tarball must be smaller than 256 MB"}` + "\n"
)

// publishFixture is the body that npm 11.19.1 (node 24.22.3) sent for `npm publish`
// of labelFiles("1.2.0") to the twin on loopback, whole and as it was sent. The
// tarball's address in it is the client's guess, with that twin's port. To take
// it again, run TestNPMPublishes with TWIN_NPM_CAPTURE.
func publishFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/publish.body")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// put sends a body as npm's client does.
func (f *registryOf) put(path, bearer, content string) answer {
	f.t.Helper()
	return f.sendBody(http.MethodPut, path, bearer, strings.NewReader(content), "Content-Type", "application/json")
}

func (f *registryOf) mayWrite(login, name string) {
	f.t.Helper()
	f.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: pkgdomain.NPM, Package: name, User: login, Role: pkgdomain.RoleWrite})
}

func tagAt(name, tag string) string { return "/-/package" + at(name) + "/dist-tags/" + tag }

// TestConsumerPublishesToNPM is a release by what npm's client sends: a member who
// may write publishes a version, a reader finds it by its tag with the same
// manifest and bytes, and somebody who may only read is refused.
func TestConsumerPublishesToNPM(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	f.mayWrite(world.Alice, world.NPMLabel)
	sent := publishFixture(t)
	before := f.twin.Status().Seq
	if a := f.put(at(world.NPMLabel), "bob-publishes", sent); a.status != http.StatusForbidden || a.body != saysWrite {
		t.Errorf("a member who may only read: %s", a)
	}
	if after := f.twin.Status().Seq; after != before {
		t.Errorf("%d events for a refusal", after-before)
	}
	if a := f.put(at(world.NPMLabel), "alice-publishes", sent); a.status != http.StatusCreated || a.body != `{"ok":true}` {
		t.Fatalf("a member who may write: %s", a)
	}
	if after := f.twin.Status().Seq; after != before+1 {
		t.Errorf("%d events for a publish", after-before)
	}

	var was struct {
		Versions    map[string]map[string]any `json:"versions"`
		Attachments map[string]struct {
			Data []byte `json:"data"`
		} `json:"_attachments"`
	}
	var is struct {
		Tags     map[string]string         `json:"dist-tags"`
		Versions map[string]map[string]any `json:"versions"`
	}
	if err := json.Unmarshal([]byte(sent), &was); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(f.get(at(world.NPMLabel), "tom-packages").body), &is); err != nil {
		t.Fatal(err)
	}
	if is.Tags["latest"] != "1.2.0" || len(is.Versions) != 4 {
		t.Fatalf("latest is %s, of %d versions", is.Tags["latest"], len(is.Versions))
	}
	wantManifest, gotManifest := was.Versions["1.2.0"], is.Versions["1.2.0"]
	dist, ok := gotManifest["dist"].(map[string]any)
	if !ok {
		t.Fatalf("its dist is %v", gotManifest["dist"])
	}
	url, _ := dist["tarball"].(string)
	if wanted, ok := wantManifest["dist"].(map[string]any); ok {
		wanted["tarball"] = url // the registry's own
	}
	if got, want := mustJSON(t, gotManifest), mustJSON(t, wantManifest); got != want {
		t.Errorf("its manifest is %s\nwant %s", got, want)
	}
	tarball := f.get(f.get(url, "tom-packages").header.Get("Location"), "").body
	if want := was.Attachments[world.NPMLabel+"-1.2.0.tgz"].Data; len(want) == 0 || tarball != string(want) {
		t.Errorf("its tarball is %d bytes, and %d were sent", len(tarball), len(want))
	}

	before = f.twin.Status().Seq
	if a := f.put(at(world.NPMLabel), "alice-publishes", sent); a.status != http.StatusConflict || a.body != saysExists || a.header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("the same version again: %s", a)
	}
	if after := f.twin.Status().Seq; after != before {
		t.Errorf("%d events for a version that exists", after-before)
	}
}

// Each viewer's answer to a publish of a version and to a tag, for a package that
// is public, inherited, private or not there. What is refused leaves no event and
// no blob.
func TestWhoPublishes(t *testing.T) {
	t.Parallel()
	const yes, no, role = "yes", "no", "role"
	f := newRegistry(t)
	i := 0
	for bearer, want := range map[string][4]string{
		// label, pallet, secret, a new one
		"":                       {"token", "token", "token", "token"},
		"owen-publishes":         {yes, yes, yes, yes},
		"bob-publishes":          {role, yes, no, yes}, // writes on acme/depot
		"dana-publishes":         {role, role, no, yes},
		"erin-publishes":         {role, no, no, no},
		"frank-publishes":        {role, no, no, no},
		writeTok:                 {"K5", yes, "K5", "K5"},
		appTok:                   {"scope", "scope", "scope", "scope"}, // it may only read
		noAppTok:                 {"scope", "scope", "scope", "scope"},
		"owen-packages":          {"scope", "scope", "scope", "scope"},
		"nobody-issued-this-one": {"K16", "K16", "K16", "K16"},
	} {
		i++
		version := "9." + string(rune('0'+i/10)) + "." + string(rune('0'+i%10))
		for j, name := range []string{world.NPMLabel, world.NPMPallet, secret, "@acme/new" + string(rune('a'+i))} {
			_, bare, _ := strings.Cut(name, "/")
			for _, r := range []struct {
				what, path, body string
				made             int
			}{
				{"a version", at(name), body(pkgtest.NPM(name, version, "", version+name)), http.StatusCreated},
				{"a tag", tagAt(name, "mine"), `"` + version + `"`, http.StatusOK},
			} {
				seq, stored := f.twin.Status().Seq, f.twin.Stored(t)
				a := f.put(r.path, bearer, r.body)
				var ok bool
				events := 0
				switch want[j] {
				case yes:
					ok, events = a.status == r.made, 1
				case role:
					ok = a.status == http.StatusForbidden && a.body == saysWrite
				case "token":
					ok = a.status == http.StatusUnauthorized && a.body == saysNoToken
				default:
					ok = answers(a, want[j], bare, r.path)
				}
				if !ok {
					t.Errorf("%q, %s of %s: %s, want %s", bearer, r.what, name, a, want[j])
				}
				if got := f.twin.Status().Seq - seq; got != int64(events) || events == 0 && f.twin.Stored(t) != stored {
					t.Errorf("%q, %s of %s: %d events, and %d blobs more", bearer, r.what, name, got, f.twin.Stored(t)-stored)
				}
			}
		}
	}
}

// refuses checks that an owner's PUT is refused with the status and words, and
// leaves no event, and no more than so many blobs.
func (f *registryOf) refuses(what, path, content string, status int, says string, stored int) {
	f.t.Helper()
	seq, had := f.twin.Status().Seq, f.twin.Stored(f.t)
	a := f.put(path, "owen-publishes", content)
	if a.status != status || !strings.HasPrefix(a.body, `{"error":"`) || !strings.Contains(a.body, says) {
		f.t.Errorf("%s: %s, want %d and %s", what, a, status, says)
	}
	if after := f.twin.Status().Seq; after != seq {
		f.t.Errorf("%s: %d events", what, after-seq)
	}
	// Two of them may be of the same bytes.
	if got := f.twin.Stored(f.t) - had; got > stored {
		f.t.Errorf("%s: %d blobs more, want %d at most", what, got, stored)
	}
}

// What is wrong with a publish is said in the registry's shape, and appends
// nothing. Its tarball is stored only where the check is what refused it.
func TestPublishRefusals(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	f.do(world.Owner, pkgdomain.PackageVersionDeleted{Kind: pkgdomain.NPM, Package: world.NPMLabel, Version: "1.0.0"})
	label := func(version, repository string) string {
		return body(pkgtest.NPM(world.NPMLabel, version, repository, version+repository, "latest"))
	}
	good := label("3.0.0", "")
	swap := func(was, is string) string {
		if !strings.Contains(good, was) {
			t.Fatalf("no %s", was)
		}
		return strings.Replace(good, was, is, 1)
	}
	deprecated := f.get(at(world.NPMLabel), "owen-publishes").body
	for name, tt := range map[string]struct {
		path, body string
		status     int
		says       string
		stored     int
	}{
		"no body":                 {"", "", http.StatusBadRequest, "not an npm publish", 0},
		"cut short":               {"", good[:len(good)/2], http.StatusBadRequest, "it ends too soon", 0},
		"another hash":            {"", swap(`"shasum":"`, `"shasum":"0`), http.StatusBadRequest, "isn't a SHA-1", 0},
		"another package's":       {at("@acme/other"), good, http.StatusBadRequest, "it is of @acme/label", 0},
		"npm deprecate":           {"", deprecated, http.StatusNotImplemented, "(K15)", 0},
		"public, to a private":    {at(secret), strings.Replace(body(pkgtest.NPM(secret, "3.0.0", "", "p")), `"access":null`, `"access":"public"`, 1), http.StatusNotImplemented, "(K39)", 1},
		"restricted, to a public": {"", swap(`"access":null`, `"access":"restricted"`), http.StatusNotImplemented, "(K39)", 1},
		"a version that isn't":    {"", label("3.0", ""), http.StatusBadRequest, "isn't a semantic version", 1},
		"build metadata":          {"", label("3.0.0+1", ""), http.StatusNotImplemented, "(K37)", 1},
		"a deleted version":       {"", label("1.0.0", ""), http.StatusNotImplemented, "(K35)", 1},
		"a range for a tag":       {"", swap(`"dist-tags":{"latest"`, `"dist-tags":{"1.x"`), http.StatusBadRequest, "dist-tag", 1},
		"somebody else's repo":    {"", label("3.0.0", "frank/dotfiles"), http.StatusNotImplemented, "(K1)", 1},
		"a capital":               {"/@acme%2fLabel", good, http.StatusBadRequest, "lowercase", 0},
		"a leading period":        {"/@acme%2f.label", good, http.StatusBadRequest, "can't be an npm package's name", 0},
		"no scope":                {"/label", good, http.StatusBadRequest, "GitHub Packages only supports scoped npm packages", 0},
		"nobody's scope":          {at("@nobody/label"), good, http.StatusNotFound, `does not exist under owner \"nobody\"`, 0},
	} {
		if tt.path == "" {
			tt.path = at(world.NPMLabel)
		}
		f.refuses(name, tt.path, tt.body, tt.status, tt.says, tt.stored)
	}
	// Nor does a name say more to a token that can't publish.
	for _, path := range []string{"/@acme%2fLabel", "/label"} {
		if a := f.put(path, "owen-packages", good); a.status != http.StatusForbidden || a.body != saysScope {
			t.Errorf("%s without the scope: %s", path, a)
		}
	}
	// An access that is what the package has asks for nothing.
	if a := f.put(at(world.NPMLabel), "owen-publishes", swap(`"access":null`, `"access":"public"`)); a.status != http.StatusCreated {
		t.Errorf("public, to a public one: %s", a)
	}
	if a := f.put(at(missing), "owen-publishes", strings.Replace(body(pkgtest.NPM(missing, "1.0.0", "", "")), `"access":null`, `"access":"restricted"`, 1)); a.status != http.StatusCreated {
		t.Errorf("restricted, a new one: %s", a)
	}
}

// A connection that fails in the middle of a publish leaves nothing, and the same
// publish then goes through.
func TestAPublishIsCutOff(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	sent := body(pkgtest.NPM(world.NPMLabel, "3.0.0", "", strings.Repeat("a line\n", 5000)))
	half := int64(len(sent) / 2)
	f.script(faultdomain.Rule{Method: http.MethodPut, Path: "/@acme/label", Effect: faultdomain.CutOff, Bytes: &half, Times: new(1)})
	seq, stored := f.twin.Status().Seq, f.twin.Stored(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, f.srv.URL+at(world.NPMLabel), strings.NewReader(sent))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer owen-publishes")
	if res, err := http.DefaultTransport.RoundTrip(req); err == nil {
		t.Errorf("an answer: %d, %v", res.StatusCode, res.Body.Close())
	}
	if after := f.twin.Status().Seq; after != seq || f.twin.Stored(t) != stored {
		t.Errorf("%d events, and %d blobs more", after-seq, f.twin.Stored(t)-stored)
	}
	if a := f.put(at(world.NPMLabel), "owen-publishes", sent); a.status != http.StatusCreated {
		t.Errorf("again: %s", a)
	}
}

func TestDistTags(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	const token = "owen-publishes"
	tags := func(want string) {
		t.Helper()
		if a := f.get("/-/package"+at(world.NPMLabel)+"/dist-tags", token); a.body != want {
			t.Errorf("the tags are %s, want %s", a.body, want)
		}
	}
	for _, tt := range []struct {
		method, path, body string
		status             int
		says               string
	}{
		{http.MethodPut, tagAt(world.NPMLabel, "old"), `"1.0.0"`, http.StatusOK, `{"ok":true}`},
		{http.MethodPut, tagAt(world.NPMLabel, "old"), `"1.0.0"`, http.StatusOK, `{"ok":true}`}, // where it is
		{http.MethodPut, tagAt(world.NPMLabel, "latest"), ` "1.0.0"` + "\n", http.StatusOK, `{"ok":true}`},
		{http.MethodPut, "/-/package/@ACME/label/dist-tags/a%2bb", `"1.0.0"`, http.StatusBadRequest, "dist-tag"},
		{http.MethodPut, tagAt(world.NPMLabel, "a~b"), `"1.0.0"`, http.StatusOK, `{"ok":true}`},
		{http.MethodDelete, tagAt(world.NPMLabel, "a~b"), "", http.StatusOK, `{"ok":true}`},
		{http.MethodDelete, tagAt(world.NPMLabel, "a~b"), "", http.StatusNotFound, "npm package @acme/label has no dist-tag a~b"},
		{http.MethodDelete, tagAt(world.NPMLabel, "stable"), "", http.StatusOK, `{"ok":true}`},
		{http.MethodDelete, tagAt(world.NPMLabel, "latest"), "", http.StatusNotImplemented, "(K36)"},
		{http.MethodPut, tagAt(world.NPMLabel, "old"), `"7.0.0"`, http.StatusNotFound, "npm package @acme/label has no version 7.0.0"},
		{http.MethodPut, tagAt(world.NPMLabel, "v1"), `"1.0.0"`, http.StatusBadRequest, "dist-tag"},
		{http.MethodPut, tagAt(world.NPMLabel, "old"), `1`, http.StatusBadRequest, "a version, as a JSON string"},
		{http.MethodPut, tagAt(world.NPMLabel, "old"), `null`, http.StatusBadRequest, "a version, as a JSON string"},
		{http.MethodPut, tagAt(world.NPMLabel, "old"), ``, http.StatusBadRequest, "a version, as a JSON string"},
		{http.MethodPut, tagAt(world.NPMLabel, "old"), `"1.0.0"` + strings.Repeat(" ", 5000), http.StatusBadRequest, "a version, as a JSON string"},
		// Which she may make, and hasn't.
		{http.MethodPut, tagAt(missing, "old"), `"1.0.0"`, http.StatusNotFound, `npm package \"absent\" does not exist under owner \"acme\"`},
		{http.MethodDelete, tagAt(missing, "old"), "", http.StatusNotFound, `npm package \"absent\" does not exist under owner \"acme\"`},
	} {
		seq := f.twin.Status().Seq
		a := f.sendBody(tt.method, tt.path, token, strings.NewReader(tt.body))
		if a.status != tt.status || !strings.Contains(a.body, tt.says) {
			t.Errorf("%s %s of %.20s: %s, want %d and %s", tt.method, tt.path, tt.body, a, tt.status, tt.says)
		}
		if recorded := f.twin.Status().Seq - seq; recorded != 1 && a.status == http.StatusOK || recorded != 0 && a.status != http.StatusOK {
			t.Errorf("%s %s of %.20s: %d events", tt.method, tt.path, tt.body, recorded)
		}
	}
	tags(`{"latest":"1.0.0","next":"2.0.0-beta.1","old":"1.0.0"}`)
}

// Whoever loses their access while their publish is on its way is refused at its
// end, and the twin answers others meanwhile.
func TestAPublishIsCheckedAtItsEnd(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	f.mayWrite(world.Alice, world.NPMLabel)
	sent := publishFixture(t)
	in, out := io.Pipe()
	done := make(chan answer)
	go func() { done <- f.sendBody(http.MethodPut, at(world.NPMLabel), "alice-publishes", in) }()
	if _, err := io.WriteString(out, sent[:len(sent)-1]); err != nil { // nothing buffers a pipe, so it has begun
		t.Fatal(err)
	}
	f.do(world.Owner, pkgdomain.PackageAccessRemoved{Kind: pkgdomain.NPM, Package: world.NPMLabel, User: world.Alice})
	seq := f.twin.Status().Seq
	if _, err := io.WriteString(out, sent[len(sent)-1:]); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if a := <-done; a.status != http.StatusForbidden || a.body != saysWrite || f.twin.Status().Seq != seq {
		t.Errorf("%s, and %d events", a, f.twin.Status().Seq-seq)
	}
}

// Of several publishes of one version at once, one makes it.
func TestPublishesAtOnce(t *testing.T) {
	t.Parallel()
	const clients = 8
	f := newRegistry(t)
	sent := publishFixture(t)
	seq := f.twin.Status().Seq
	got := make(chan int, clients)
	for range clients {
		go func() { got <- f.put(at(world.NPMLabel), "owen-publishes", sent).status }()
	}
	statuses := make([]int, 0, clients)
	for range clients {
		statuses = append(statuses, <-got)
	}
	slices.Sort(statuses)
	if statuses[0] != http.StatusCreated || statuses[1] != http.StatusConflict || statuses[clients-1] != http.StatusConflict {
		t.Errorf("%v", statuses)
	}
	if after := f.twin.Status().Seq; after != seq+1 {
		t.Errorf("%d events", after-seq)
	}
}

// TestLargePublishByRoute publishes a tarball of 200 MB, and is refused one of
// over 256, and bounds all that twin and client allocate. It isn't parallel: a
// test beside it would be measured too.
func TestLargePublishByRoute(t *testing.T) { //nolint:paralleltest // it measures the process
	const (
		size  = 200 << 20
		bound = 4 << 20
	)
	f := newRegistry(t)
	in := large(t, size, false)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	a := f.sendBody(http.MethodPut, at("@acme/web"), "owen-publishes", in)
	runtime.ReadMemStats(&after)
	if a.status != http.StatusCreated {
		t.Fatalf("%s", a)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("%d MiB published, %d KiB allocated", size>>20, allocated>>10)
	if allocated > bound {
		t.Errorf("%d bytes allocated for a tarball of %d, want %d at most", allocated, size, bound)
	}
	v := f.packument("@acme/web", "owen-publishes").Versions["1.0.0"]
	if location := f.get(v.Dist.Tarball, "owen-publishes").header.Get("Location"); !strings.Contains(location, blobtest.PatternDigest(t, size).String()) {
		t.Errorf("it is at %s", location)
	}

	seq, stored := f.twin.Status().Seq, f.twin.Stored(t)
	in = large(t, pkgdomain.MaxTarball, true)
	if a := f.sendBody(http.MethodPut, at("@acme/web"), "owen-publishes", in); a.status != http.StatusRequestEntityTooLarge || a.body != saysTooLarge {
		t.Errorf("one of 256 MB: %s", a)
	}
	if after := f.twin.Status().Seq; after != seq || f.twin.Stored(t) != stored {
		t.Errorf("one of 256 MB: %d events, and %d blobs more", after-seq, f.twin.Stored(t)-stored)
	}
}

// The same requests to the same world make the same writes.
func TestPublishesAreDeterministic(t *testing.T) {
	t.Parallel()
	logs := make([][]eventlog.Event, 0, 2)
	for range 2 {
		f := newRegistry(t)
		f.put(at(world.NPMLabel), "owen-publishes", publishFixture(t))
		f.put(tagAt(world.NPMLabel, "old"), "owen-publishes", `"1.0.0"`)
		f.send(http.MethodDelete, tagAt(world.NPMLabel, "stable"), "owen-publishes")
		logs = append(logs, f.twin.EventsAfter(0))
	}
	if !reflect.DeepEqual(logs[0], logs[1]) {
		t.Error("the same requests made other writes")
	}
}
