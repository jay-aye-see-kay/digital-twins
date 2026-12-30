package container_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The bodies ghcr.io was observed to answer with (docs/packages.md#signing-in).
const (
	saysUnauthorized = `{"errors":[{"code":"UNAUTHORIZED","message":"authentication required"}]}` + "\n"
	saysDenied       = `{"errors":[{"code":"DENIED","message":"requested access to the resource is denied"}]}` + "\n"
	saysInvalid      = `{"errors":[{"code":"DENIED","message":"invalid token"}]}` + "\n"
	saysNoUpload     = `{"errors":[{"code":"BLOB_UPLOAD_UNKNOWN","message":"blob upload unknown to registry"}]}` + "\n"
	saysNoManifest   = `{"errors":[{"code":"MANIFEST_UNKNOWN","message":"manifest unknown"}]}` + "\n"
)

const (
	missing = world.Org + "/nothing"
	pusher  = "pusher"
	appTok  = "pusher-token"
	allTok  = "pusher-all-token" // which doesn't expire
)

// start is after the packages story.
func start() time.Time { return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC) }

// registryOf serves the packages story's twin's container registry. Every user
// has a token "<login>-packages" with the packages scopes, and an App with the
// packages permission two.
type registryOf struct {
	t     *testing.T
	twin  *twintest.Twin
	blobs *blob.Store
	dir   string // the blobs'
	srv   *httptest.Server
}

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
	dir := t.TempDir()
	store, err := blob.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed), Blobs: store})
	if err != nil {
		t.Fatal(err)
	}
	f := &registryOf{t: t, twin: tw, blobs: store, dir: dir, srv: httptest.NewServer(container.New(tw.Twin, ""))}
	t.Cleanup(func() {
		f.srv.Close()
		if err := errors.Join(tw.Close(), store.Close()); err != nil {
			t.Error(err)
		}
	})
	for _, v := range world.Viewers() {
		if v.Login != "" && v.Login != world.AppBot {
			f.do(v.Login, orgdomain.TokenIssued{Token: v.Login + "-packages", Login: v.Login, Scopes: []string{"write:packages"}})
		}
	}
	perms := map[string]string{"metadata": "read", "packages": "write"}
	f.do(world.Owner, orgdomain.AppRegistered{Slug: pusher, Name: "Pusher", Owner: world.Org, Permissions: perms})
	installation := f.do(world.Owner, orgdomain.AppInstalled{App: pusher, Org: world.Org, Selection: orgdomain.SelectionAll, Permissions: perms})
	hour := start().Add(time.Hour)
	bot := pusher + orgdomain.BotSuffix
	f.do(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: appTok, Login: bot, Installation: installation, ExpiresAt: &hour})
	f.do(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: allTok, Login: bot, Installation: installation})
	return f
}

// do appends an event, and returns its sequence number.
func (f *registryOf) do(actor string, p eventlog.Payload) int64 {
	f.t.Helper()
	payload, err := json.Marshal(p)
	if err != nil {
		f.t.Fatal(err)
	}
	line, err := json.Marshal(map[string]any{"actor": actor, "type": p.EventType(), "payload": json.RawMessage(payload)})
	if err != nil {
		f.t.Fatal(err)
	}
	events, _, err := f.twin.Append(bytes.NewReader(line))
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
// request ID and its date.
func (a answer) String() string {
	h := a.header.Clone()
	h.Del("X-Github-Request-Id")
	h.Del("Date")
	return fmt.Sprintf("%d %v %s", a.status, h, a.body)
}

func (f *registryOf) send(method, path string, set func(*http.Request)) answer {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.srv.URL+path, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if set != nil {
		set(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	body, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	f.dated(res)
	return answer{res.StatusCode, res.Header, string(body)}
}

// dated checks that an answer's Date is the twin's clock's, a blob's among them.
func (f *registryOf) dated(res *http.Response) {
	f.t.Helper()
	if got, want := res.Header.Get("Date"), f.twin.ReadClock().Now.Format(http.TimeFormat); got != want {
		f.t.Errorf("%s: Date is %q, want the clock's %q", res.Request.URL.Path, got, want)
	}
}

// ask asks /token, as Basic with the GitHub token, or with nothing for "".
func (f *registryOf) ask(credential string, scopes ...string) answer {
	f.t.Helper()
	q := url.Values{"service": {"ghcr.io"}, "scope": scopes}
	return f.send(http.MethodGet, "/token?"+q.Encode(), func(r *http.Request) {
		if credential != "" {
			r.SetBasicAuth("anyone", credential)
		}
	})
}

// signIn is the registry token /token gives.
func (f *registryOf) signIn(credential string, scopes ...string) string {
	f.t.Helper()
	a := f.ask(credential, scopes...)
	var body map[string]string
	if err := json.Unmarshal([]byte(a.body), &body); err != nil || a.status != http.StatusOK || len(body) != 1 || body["token"] == "" {
		f.t.Fatalf("/token for %q, %v: %s", credential, scopes, a)
	}
	return body["token"]
}

// with sends a request with a bearer that names OCI's types, as clients do.
func (f *registryOf) with(bearer, method, path string) answer {
	f.t.Helper()
	return f.send(method, path, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Accept", ocispec.MediaTypeImageIndex+", "+ocispec.MediaTypeImageManifest)
	})
}

func manifest(repository string) string { return "/v2/" + repository + "/manifests/1.0" }

func scope(repository, actions string) string { return "repository:" + repository + ":" + actions }

// The challenge is the same whatever the package is, or isn't.
func TestTheChallenge(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	basic := func(r *http.Request) { r.SetBasicAuth("alice", "alice-packages") }
	for _, c := range []struct {
		method, path, scope string
		bare                bool
		set                 func(*http.Request)
	}{
		{http.MethodGet, "/v2/", "user/image:pull", false, nil},
		{http.MethodGet, manifest(world.PackageCLI), "acme/cli:pull", true, nil},
		{http.MethodGet, manifest(world.PackageSigner), "acme/signer:pull", true, nil},
		{http.MethodGet, manifest(world.PackageServer), "acme/depot/server:pull", true, nil},
		{http.MethodGet, manifest(missing), "acme/nothing:pull", true, nil},
		{http.MethodGet, manifest(missing), "acme/nothing:pull", true, basic},
		{http.MethodGet, "/v2/acme/cli/tags/list?n=2", "acme/cli:pull", true, nil},
		{http.MethodGet, "/v2/acme/cli/blobs/sha256:00", "acme/cli:pull", true, nil},
		{http.MethodGet, "/v2/acme/cli/referrers/sha256:00", "acme/cli:pull", true, nil},
		{http.MethodGet, "/v2/a/manifests/b/blobs/uploads/manifests/1", "a/manifests/b/blobs/uploads:pull", true, nil},
		{http.MethodGet, "/v2/a%22,b/manifests/1", "a%22,b:pull", true, nil},
		{http.MethodPost, "/v2/acme/cli/blobs/uploads/", "acme/cli:pull,push", true, nil},
		{http.MethodPatch, "/v2/acme/cli/blobs/uploads/7", "acme/cli:pull,push", true, nil},
		{http.MethodPut, manifest(world.PackageCLI), "acme/cli:pull,push", true, nil},
	} {
		a := f.send(c.method, c.path, c.set)
		want := `Bearer realm="` + f.srv.URL + `/token",service="ghcr.io",scope="repository:` + c.scope + `"`
		if got := a.header.Get("WWW-Authenticate"); a.status != http.StatusUnauthorized || a.body != saysUnauthorized || got != want {
			t.Errorf("%s %s: %s, want %s", c.method, c.path, a, want)
		}
		f.checkHeaders(c.method+" "+c.path, a, c.bare)
	}
}

// checkHeaders is that an answer has the constant headers, or lacks the two that
// ghcr was observed to leave out.
func (f *registryOf) checkHeaders(what string, a answer, bare bool) {
	f.t.Helper()
	for _, h := range []string{"Docker-Distribution-Api-Version", "Strict-Transport-Security"} {
		if got := a.header.Get(h); (got == "") != bare {
			f.t.Errorf("%s: %s is %q", what, h, got)
		}
	}
	if a.header.Get("Server") != "github.com" {
		f.t.Errorf("%s: no Server", what)
	}
}

func TestTheRealmIsTheOriginsURL(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	w := httptest.NewRecorder()
	container.New(f.twin.Twin, "https://ghcr.io/").ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:8082/v2/", nil))
	if got := w.Header().Get("WWW-Authenticate"); !strings.HasPrefix(got, `Bearer realm="https://ghcr.io/token",`) {
		t.Errorf("challenge %s", got)
	}
}

// TestWhatEachViewerGets is docs/packages.md#signing-in's table: for each package
// what /token gives for a pull and for a push, as one word each: ok, denied, or
// K5, the twin's own refusal. A token it gives then gets as far as what was
// asked for, a push to being told that its empty manifest has no type.
func TestWhatEachViewerGets(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	packages := []string{
		world.PackageSigner, world.PackageCLI, world.PackageHandbook, world.PackageServer, world.PackageShell,
		missing, "frank/nothing", "nobody/nothing", "acme/Not-A-Name",
	}
	member := []string{"denied/denied", "ok/denied", "ok/denied", "ok/denied", "denied/denied", "denied/ok", "denied/denied", "denied/denied", "denied/denied"}
	writer := append([]string{"denied/denied", "ok/denied", "ok/denied", "ok/ok"}, member[4:]...)
	stranger := []string{"denied/denied", "ok/denied", "denied/denied", "denied/denied", "denied/denied", "denied/denied", "denied/denied", "denied/denied", "denied/denied"}
	for credential, want := range map[string][]string{
		"":               stranger,
		"erin-packages":  stranger,
		"dave-packages":  stranger, // a collaborator, of another repository
		"alice-packages": writer,
		"tom-packages":   member,
		"dana-packages":  append([]string{"ok/denied"}, member[1:]...),
		"owen-packages":  append([]string{"ok/ok", "ok/ok", "ok/ok", "ok/ok"}, member[4:]...),
		"frank-packages": append(append([]string{}, stranger[:4]...),
			"ok/ok", "denied/denied", "denied/ok", "denied/denied", "denied/denied"),
		// A token without the scopes, whoever's it is, and an App's without the
		// permission.
		world.Token(world.Owner): allDenied(len(packages)),
		world.AppToken:           allDenied(len(packages)),
		"nobody's":               allDenied(len(packages)),
		appTok:                   {"K5/K5", "ok/K5", "K5/K5", "ok/ok", "denied/denied", "denied/K5", "denied/denied", "denied/denied", "denied/denied"},
	} {
		for i, p := range packages {
			if got := f.verdict(credential, p, "pull") + "/" + f.verdict(credential, p, "push,pull"); got != want[i] {
				t.Errorf("%q on %s: %s, want %s", credential, p, got, want[i])
			}
		}
	}
}

func allDenied(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "denied/denied"
	}
	return out
}

func (f *registryOf) verdict(credential, repository, actions string) string {
	f.t.Helper()
	a := f.ask(credential, scope(repository, actions))
	switch {
	case a.status == http.StatusForbidden && a.body == saysDenied:
		return "denied"
	case a.status == http.StatusNotImplemented && strings.Contains(a.body, "not implemented by the twin") && strings.Contains(a.body, "K5"):
		return "K5"
	case a.status != http.StatusOK:
		return a.String()
	}
	bearer := f.signIn(credential, scope(repository, actions))
	if a := f.with(bearer, http.MethodGet, manifest(repository)); !a.read() { // a push looks for what is there first
		return "signed in, then " + a.String()
	}
	if actions != "pull" {
		if a := f.with(bearer, http.MethodPut, manifest(repository)); a.status != http.StatusNotImplemented || !strings.Contains(a.body, "a manifest of type") {
			return "signed in, then for a PUT " + a.String()
		}
	}
	return "ok"
}

// read is whether a GET of a manifest got past access: it is there, or it isn't.
func (a answer) read() bool {
	return a.status == http.StatusOK || a.status == http.StatusNotFound && a.body == saysNoManifest
}

// What a viewer can't read is, to the byte, what isn't there: at the challenge,
// at /token, and with a bearer that was good for it.
func TestHiddenIsMissing(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	for _, credential := range []string{"", "erin-packages", "alice-packages"} {
		for what, get := range map[string]func(repository string) answer{
			"the challenge": func(p string) answer { return f.send(http.MethodGet, manifest(p), nil) },
			"/token":        func(p string) answer { return f.ask(credential, scope(p, "pull")) },
			"another's bearer": func(p string) answer {
				return f.with(f.signIn(credential, scope(world.PackageCLI, "pull")), http.MethodGet, manifest(p))
			},
		} {
			hidden := strings.ReplaceAll(get(world.PackageSigner).String(), world.PackageSigner, "NAME")
			none := strings.ReplaceAll(get(missing).String(), missing, "NAME")
			if hidden != none {
				t.Errorf("%q at %s: a private package is\n%s\nand a missing one\n%s", credential, what, hidden, none)
			}
		}
	}
}

// docker login's sequence, and that of the clients (oras, helm) that ask for what
// /v2/ challenged them for, which is nothing real.
func TestLoggingIn(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	for name, scopes := range map[string][]string{"docker": nil, "oras": {scope("user/image", "pull")}} {
		// Any live credential signs in, with no packages scope too.
		for _, credential := range []string{"erin-packages", world.Token(world.Alice), appTok} {
			bearer := f.signIn(credential, scopes...)
			if a := f.with(bearer, http.MethodGet, "/v2/"); a.status != http.StatusOK || a.body != "{}" {
				t.Errorf("%s with %s: /v2/ is %s", name, credential, a)
			}
			if a := f.with(bearer, http.MethodGet, manifest("user/image")); a.status != http.StatusForbidden || a.body != saysDenied {
				t.Errorf("%s with %s: user/image is %s", name, credential, a)
			}
		}
		if a := f.ask("wrong", scopes...); a.status != http.StatusForbidden || a.body != saysDenied {
			t.Errorf("%s with a bad password: %s", name, a)
		}
	}
	if a := f.with(f.signIn(""), http.MethodGet, "/v2/"); a.status != http.StatusOK {
		t.Errorf("nobody at /v2/: %s", a)
	}
	if a := f.ask("", scope("user/image", "pull")); a.status != http.StatusForbidden {
		t.Errorf("nobody asking for user/image: %s", a)
	}
}

func TestTokenRequests(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	if a := f.send(http.MethodPost, "/token", nil); a.status != http.StatusMethodNotAllowed || a.body != `{"errors":[{"code":"UNSUPPORTED","message":"The operation is unsupported."}]}`+"\n" {
		t.Errorf("a POST: %s", a)
	}
	if a := f.send(http.MethodGet, "/token", func(r *http.Request) { r.Header.Set("Authorization", "Bearer owen-packages") }); a.status != http.StatusForbidden || a.body != saysDenied {
		t.Errorf("a bearer at /token: %s", a)
	}
	for _, s := range []string{"registry:catalog:*", scope(world.PackageCLI, "delete"), scope(world.PackageCLI, "*"), "repository:acme/cli", "pull"} {
		if a := f.ask("owen-packages", s); a.status != http.StatusNotImplemented || !strings.Contains(a.body, s) {
			t.Errorf("the scope %s: %s", s, a)
		}
	}

	// Two packages, as a mount asks, in two parameters or in one: all or none.
	cli, server := scope(world.PackageCLI, "pull"), scope(world.PackageServer, "pull,push")
	for _, scopes := range [][]string{{cli, server}, {cli + " " + server}} {
		bearer := f.signIn("alice-packages", scopes...)
		for _, p := range []string{world.PackageCLI, world.PackageServer} {
			if a := f.with(bearer, http.MethodGet, manifest(p)); a.status != http.StatusOK {
				t.Errorf("%v on %s: %s", scopes, p, a)
			}
		}
		if a := f.ask("", scopes...); a.status != http.StatusForbidden {
			t.Errorf("nobody asking for %v: %s", scopes, a)
		}
	}
	// docker's push asks for one package twice at once, which is to ask for both
	// together: the pull alone is refused of a package that isn't there yet.
	twice := []string{scope(missing, "pull"), scope(missing, "pull,push")}
	if a := f.ask("alice-packages", twice[0]); a.status != http.StatusForbidden {
		t.Errorf("a pull of what isn't there: %s", a)
	}
	if a := f.with(f.signIn("alice-packages", twice...), http.MethodGet, manifest(missing)); !a.read() {
		t.Errorf("signed in with %v: %s", twice, a)
	}
	if a := f.ask("alice-packages", scope(world.PackageCLI, "pull"), scope(world.PackageCLI, "pull,push")); a.status != http.StatusForbidden || a.body != saysDenied {
		t.Errorf("a push by who may only pull: %s", a)
	}
	// An owner's name is any case, and the bearer is for the one package.
	if a := f.with(f.signIn("", scope("ACME/cli", "pull")), http.MethodGet, manifest(world.PackageCLI)); a.status != http.StatusOK {
		t.Errorf("ACME's token on acme: %s", a)
	}
}

func TestBearers(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	for _, bearer := range []string{"nonsense", "", "owen-packages"} {
		for _, path := range []string{"/v2/", manifest(world.PackageCLI), manifest(missing)} {
			a := f.with(bearer, http.MethodGet, path)
			if a.status != http.StatusForbidden || a.body != saysInvalid || a.header.Get("Content-Type") != "text/plain; charset=utf-8" || a.header.Get("WWW-Authenticate") != "" {
				t.Errorf("the bearer %q on %s: %s", bearer, path, a)
			}
			f.checkHeaders("a bad bearer on "+path, a, true)
		}
	}
	pull := f.signIn("owen-packages", scope(world.PackageCLI, "pull"))
	for name, a := range map[string]answer{
		"for another package": f.with(pull, http.MethodGet, manifest(world.PackageSigner)),
		"for less":            f.with(pull, http.MethodPut, manifest(world.PackageCLI)),
		"for nothing":         f.with(f.signIn("owen-packages"), http.MethodGet, manifest(world.PackageCLI)),
	} {
		if a.status != http.StatusForbidden || a.body != saysDenied {
			t.Errorf("a bearer %s: %s", name, a)
		}
	}
}

// Who is signed in is asked again on each request.
func TestSignedInAndStopped(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		credential, repository string
		stop                   func(f *registryOf)
		want                   string
		base                   int // /v2/, afterwards
	}{
		"a revoked token": {"alice-packages", world.PackageCLI, func(f *registryOf) {
			f.do(orgdomain.HarnessActor, orgdomain.TokenRevoked{Token: "alice-packages"})
		}, saysInvalid, http.StatusForbidden},
		"an expired installation token": {appTok, world.PackageServer, func(f *registryOf) {
			if _, err := f.twin.AdvanceClock(time.Hour); err != nil {
				f.t.Fatal(err)
			}
		}, saysInvalid, http.StatusForbidden},
		"a package made private": {"alice-packages", world.PackageHandbook, func(f *registryOf) {
			f.do(world.Owner, pkgdomain.PackageVisibilityChanged{Kind: pkgdomain.Container, Package: world.PackageHandbook, Visibility: pkgdomain.Private})
		}, saysDenied, http.StatusOK},
		"a grant taken away": {"dana-packages", world.PackageSigner, func(f *registryOf) {
			f.do(world.Owner, pkgdomain.PackageAccessRemoved{Kind: pkgdomain.Container, Package: world.PackageSigner, User: world.Dana})
		}, saysDenied, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRegistry(t)
			bearer := f.signIn(c.credential, scope(c.repository, "pull"))
			if a := f.with(bearer, http.MethodGet, manifest(c.repository)); a.status != http.StatusOK {
				t.Fatalf("before: %s", a)
			}
			c.stop(f)
			if a := f.with(bearer, http.MethodGet, manifest(c.repository)); a.status != http.StatusForbidden || a.body != c.want {
				t.Errorf("after: %s, want %s", a, c.want)
			}
			if a := f.with(bearer, http.MethodGet, "/v2/"); a.status != c.base {
				t.Errorf("after, at /v2/: %s", a)
			}
			if a := f.ask(c.credential, scope(c.repository, "pull")); a.status != http.StatusForbidden || a.body != saysDenied {
				t.Errorf("signing in again: %s", a)
			}
		})
	}
}

// A suspended installation's token is refused by name (W160), whether it signs in
// or was signed in already, and works again afterwards.
func TestSuspendedInstallation(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	pull := scope(world.PackageServer, "pull")
	bearer := f.signIn(appTok, pull)
	f.do(world.Owner, orgdomain.AppInstallationSuspended{App: pusher, Org: world.Org})
	for name, a := range map[string]answer{
		"signing in": f.ask(appTok, pull),
		"signed in":  f.with(bearer, http.MethodGet, manifest(world.PackageServer)),
	} {
		if a.status != http.StatusNotImplemented || !strings.Contains(a.body, "W160") {
			t.Errorf("%s: %s", name, a)
		}
	}
	f.do(world.Owner, orgdomain.AppInstallationUnsuspended{App: pusher, Org: world.Org})
	if a := f.with(bearer, http.MethodGet, manifest(world.PackageServer)); a.status != http.StatusOK {
		t.Errorf("afterwards: %s", a)
	}
}

// A registry token is a function of the seed, the credential and the scopes, not
// of what was asked before, and leaves nothing in the log.
func TestTokensAreDeterministicAndNoEvent(t *testing.T) {
	t.Parallel()
	a, b := newRegistry(t), newRegistry(t)
	before := a.twin.Status().Seq
	cli := scope(world.PackageCLI, "pull")
	other := a.signIn("alice-packages", cli)
	first, second := a.signIn("", cli), b.signIn("", cli)
	if first != second || a.signIn("", cli) != first {
		t.Errorf("the same request got %s and %s", first, second)
	}
	if other == first || a.signIn("") == first {
		t.Error("different requests got the same token")
	}
	if after := a.twin.Status().Seq; after != before {
		t.Errorf("%d events, and %d after signing in", before, after)
	}
}

// The twin's first oracle: a real client's own way through the challenge.
func TestGoContainerRegistrySignsIn(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	host := strings.TrimPrefix(f.srv.URL, "http://")
	alice := &authn.Basic{Username: "alice", Password: "alice-packages"}
	for _, c := range []struct {
		what       string
		auth       authn.Authenticator
		repository string
		actions    string
		status     int // of the exchange, 200 if it works
	}{
		{"nobody pulls a public package", authn.Anonymous, world.PackageCLI, transport.PullScope, http.StatusOK},
		{"nobody pulls a private one", authn.Anonymous, world.PackageSigner, transport.PullScope, http.StatusForbidden},
		{"nobody pushes", authn.Anonymous, world.PackageCLI, transport.PushScope, http.StatusForbidden},
		{"a writer pushes", alice, world.PackageServer, transport.PushScope, http.StatusOK},
		{"a member pushes a new one", alice, "acme/new", transport.PushScope, http.StatusOK},
		{"a member pulls what they can't see", alice, world.PackageSigner, transport.PullScope, http.StatusForbidden},
	} {
		repo, err := name.NewRepository(host + "/" + c.repository)
		if err != nil {
			t.Fatal(err)
		}
		rt, err := transport.NewWithContext(t.Context(), repo.Registry, c.auth, http.DefaultTransport, []string{repo.Scope(c.actions)})
		if c.status != http.StatusOK {
			var refused *transport.Error
			if !errors.As(err, &refused) || refused.StatusCode != c.status || len(refused.Errors) != 1 || refused.Errors[0].Code != transport.DeniedErrorCode {
				t.Errorf("%s: %v, want a %d DENIED", c.what, err, c.status)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
			continue
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.srv.URL+"/v2/", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := (&http.Client{Transport: rt}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil || res.StatusCode != http.StatusOK {
			t.Errorf("%s: /v2/ is %d, %v", c.what, res.StatusCode, err)
		}
	}
}
