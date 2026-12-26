// Package capture has no code: these are the tests of the registry half of
// lib.sh and of registries.sh (docs/raw-captures.md). They reach nothing but a
// server of their own on loopback, which answers as GitHub's registries are
// believed to: what it says is invented, and evidence of nothing.
package capture

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// github is the invented GitHub: ghcr.io, npm.pkg.github.com and where they
// redirect to, by the request's Host.
type github struct {
	mu       sync.Mutex
	asked    []string
	tokens   int
	npm      string // "served", or the status it refuses with
	cdn      string // the host blobs redirect to
	limitAt  int    // the request answered 429
	noTokens bool
	pushed   map[string]pushed // by path, before anything else
}

// pushed is an answer told whole.
type pushed struct {
	status  int
	headers map[string]string
	body    string
}

const (
	image    = "homebrew/core/hello"
	config   = `{"architecture":"amd64","os":"linux"}`
	ociIndex = "application/vnd.oci.image.index.v1+json"
	ociImage = "application/vnd.oci.image.manifest.v1+json"
	npmShort = "application/vnd.npm.install-v1+json; q=1.0, application/json; q=0.8, */*"
)

// Everything here that would be a secret, and how the redirect's URL is saved.
const (
	sig      = "c2lnbmF0dXJlLW9mLWEtYmxvYi0x"
	hmac     = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c"
	signer   = "a1b2c3d4-0000-4000-8000-123456789abc"
	inPath   = "pathsignature9f8e7d6c5b4a39281706"
	cookie   = "cookie1234567890abcdef"
	jwt      = "eyJhbGciOiJIUzI1NiJ9.eyJleHAiOjQxMDAwMDAwMDB9.c2lnbmVkLWp3dC0x"
	signed   = "?se=2030-01-01T00%3A10%3A00Z&sig=" + sig + "%3D&sp=r&hmac=" + hmac + "&st=2030-01-01T00%3A00%3A00Z&skoid=" + signer + "&jwt=" + jwt + "&novel=zq9"
	savedAt  = "https://pkg-containers.githubusercontent.com/ghcr1/<33 characters>/blobs/"
	redacted = "?se=2030-01-01T00%3A10%3A00Z&sig=<redacted>&sp=<redacted>&hmac=<redacted>&st=2030-01-01T00%3A00%3A00Z&skoid=<redacted>&jwt=<redacted,exp=4100000000>&novel=<redacted>"
)

func invented(n int) string {
	return base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "v1:%s:41000000000000000%02d", image, n))
}

func secrets() []string {
	return []string{sig, hmac, signer, inPath, cookie, jwt, invented(1), invented(2), "novel=zq9"}
}

func platformManifest() string {
	return fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q,"size":%d},"layers":[]}`,
		ociImage, digest.FromString(config), len(config))
}

func index() string {
	return fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[{"mediaType":%q,"digest":%q,"size":%d,"platform":{"architecture":"amd64","os":"linux"}}]}`,
		ociIndex, ociImage, digest.FromString(platformManifest()), len(platformManifest()))
}

func (g *github) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	auth := r.Header.Get("Authorization")
	for i := range 3 {
		if auth == "Bearer "+invented(i) {
			auth = fmt.Sprintf("token %d", i)
		}
	}
	if auth == "Bearer ghp_"+strings.Repeat("0", 36) {
		auth = "invalid"
	}
	accept, sent := "(none)", r.Header["Accept"]
	if len(sent) > 0 {
		accept = strings.Join(sent, "|")
	}
	at := r.RequestURI
	if r.Host != "ghcr.io" && r.Host != "npm.pkg.github.com" {
		at, _, _ = strings.Cut(at, "?")
	}
	g.asked = append(g.asked, strings.TrimSpace(fmt.Sprintf("%s %s%s [%s] %s", r.Method, r.Host, at, accept, auth)))
	w.Header().Set("Set-Cookie", "session="+cookie)
	w.Header().Set("X-Github-Edge-Region", "syd")
	if g.limitAt == len(g.asked) {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if p, ok := g.pushed[r.URL.Path]; ok {
		for name, value := range p.headers {
			w.Header().Set(name, value)
		}
		w.WriteHeader(p.status)
		_, _ = fmt.Fprint(w, p.body)
		return
	}
	switch r.Host {
	case "ghcr.io":
		g.container(w, r, auth)
	case "npm.pkg.github.com":
		g.packages(w, r)
	default:
		if auth != "" {
			http.Error(w, "a credential followed the redirect", http.StatusTeapot)
			return
		}
		// Azure's and S3's refusals repeat what was signed.
		w.Header().Set("X-Echo", "https://example.com/x?sig="+sig+"%3D&page=2")
		_, _ = fmt.Fprint(w, strings.TrimSuffix(config, "}")+`,"echo":"signed `+hmac+`"}`)
	}
}

func (g *github) container(w http.ResponseWriter, r *http.Request, auth string) {
	refuse := func(status int, code string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"errors":[{"code":%q,"message":"invented"}]}`, code)
	}
	switch path := r.URL.Path; {
	case path == "/token" && g.noTokens:
		refuse(http.StatusForbidden, "DENIED")
	case path == "/token":
		g.tokens++
		_, _ = fmt.Fprintf(w, `{"token":%q,"expires_in":300,"refresh":"a-new-kind-of-secret-1"}`, invented(g.tokens))
	case auth == "invalid":
		refuse(http.StatusForbidden, "DENIED")
	case auth == "" || path == "/v2/_catalog":
		w.Header().Set("WWW-Authenticate", `Bearer realm="https://ghcr.io/token",service="ghcr.io",scope="repository:user/image:pull"`)
		refuse(http.StatusUnauthorized, "UNAUTHORIZED")
	case strings.HasSuffix(path, "/tags/list"):
		_, _ = fmt.Fprint(w, `{"name":"homebrew/core/hello","tags":["2.10","latest","2.12.2"]}`)
	case strings.Contains(path, "/manifests/"):
		body, media := index(), ociIndex
		if strings.Contains(path, "sha256:") {
			body, media = platformManifest(), ociImage
		}
		if a := r.Header.Get("Accept"); a != "" && a != "*/*" && a != media {
			refuse(http.StatusNotFound, "MANIFEST_UNKNOWN")
			return
		}
		w.Header().Set("Content-Type", media)
		_, _ = fmt.Fprint(w, body)
	default:
		w.Header().Set("Location", "https://"+g.cdn+"/ghcr1/"+inPath+"/blobs/"+digest.FromString(config).String()+signed)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
}

func (g *github) packages(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	switch {
	case g.npm != "served":
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"error":"invented"}`)
	case strings.HasPrefix(r.URL.Path, "/download/"):
		w.Header().Set("Location", "https://pkg-npm.githubusercontent.com/"+inPath+signed)
		w.WriteHeader(http.StatusFound)
	case strings.HasSuffix(r.URL.Path, "nothing-here"):
		w.WriteHeader(http.StatusNotFound)
	default:
		_, _ = fmt.Fprint(w, `{"dist-tags":{"latest":"1.0.0"},"maintainers":[{"email":"someone@example.org"}],"versions":{"1.0.0":{"dist":{"tarball":"https://npm.pkg.github.com/download/@github/mini-throttle/1.0.0/abc"}}}}`)
	}
}

// rig runs bash with a curl that can go nowhere but the server, whatever host
// it is told, and that, like jq and grep, writes down its command line. sleep
// returns at once, after looking for secrets in the temporary files.
type rig struct {
	t                      *testing.T
	dir, bin, tmp, capture string
	env                    []string
}

func newRig(t *testing.T, g *github) *rig {
	t.Helper()
	testinput.Files(t, ".", "config")
	found := map[string]string{}
	for _, tool := range []string{"bash", "curl", "jq", "openssl", "grep", "base64"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
		found[tool] = path
	}
	srv := httptest.NewUnstartedServer(g)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	r := &rig{t: t, dir: t.TempDir()}
	r.bin, r.tmp, r.capture = filepath.Join(r.dir, "bin"), filepath.Join(r.dir, "tmp"), filepath.Join(r.dir, "captures")
	for _, d := range []string{r.bin, r.tmp} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log := `printf '%s\n' "$*" >>` + r.dir + "/commands\n"
	r.shim("jq", found["bash"], log+`exec `+found["jq"]+` "$@"`)
	r.shim("grep", found["bash"], log+`exec `+found["grep"]+` "$@"`)
	r.shim("curl", found["bash"], `echo "curl $*" >>`+r.dir+"/commands\n"+`[ "$1" = -q ] || exit 90
exec `+found["curl"]+` -q --insecure --noproxy '*' --connect-to '::127.0.0.1:`+srv.URL[strings.LastIndex(srv.URL, ":")+1:]+`' "${@:2}"`)
	r.shim("sleep", found["bash"], `echo "$1" >>`+r.dir+"/slept\n"+
		found["grep"]+` -rlF -f `+r.dir+`/secrets `+r.tmp+` >>`+r.dir+"/leaked; true")
	r.write("secrets", strings.Join(secrets(), "\n")+"\n")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CAPTURE_") && !strings.HasPrefix(kv, "REGISTR") && !strings.HasPrefix(kv, "TMPDIR=") && !strings.HasPrefix(kv, "NPM_") {
			r.env = append(r.env, kv)
		}
	}
	r.env = append(r.env, "PATH="+r.bin+":"+os.Getenv("PATH"), "TMPDIR="+r.tmp, "CAPTURE_ROOT="+r.capture, "HTTPS_PROXY=http://127.0.0.1:9")
	return r
}

func (r *rig) write(name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) shim(name, bash, body string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.bin, name), []byte("#!"+bash+"\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // G306: it is run
		r.t.Fatal(err)
	}
}

func (r *rig) read(name string) string {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, name)) //nolint:gosec // G304: the test's own directory
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.t.Fatal(err)
	}
	return string(b)
}

// run is a script's output and exit.
func (r *rig) run(env []string, args ...string) (string, int) {
	r.t.Helper()
	cmd := exec.CommandContext(r.t.Context(), "bash", args...) //nolint:gosec // G204: the repository's own scripts
	cmd.Env = append(slices.Clone(r.env), env...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		r.t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

// clean fails if a secret is in the output, a file, or a command line.
func (r *rig) clean(out string) *fidelity.Capture {
	r.t.Helper()
	dirs, err := filepath.Glob(filepath.Join(r.capture, "*"))
	if err != nil || len(dirs) != 1 {
		r.t.Fatalf("captures: %v, %v\n%s", dirs, err, out)
	}
	c, err := fidelity.LoadCapture(dirs[0])
	if err != nil {
		r.t.Fatal(err)
	}
	places := map[string]string{"the output": out, "a command line": r.read("commands")}
	for _, f := range c.Files {
		places[f.Base] = r.read(filepath.Join("captures", filepath.Base(dirs[0]), f.Base))
	}
	for where, text := range places {
		for _, s := range append(secrets(), "a-new-kind-of-secret-1", "someone@example.org") {
			if strings.Contains(text, s) {
				r.t.Errorf("%q is in %s", s, where)
			}
		}
	}
	if r.read("slept") == "" || r.read("leaked") != "" {
		r.t.Errorf("slept %q, and temporary files with a secret: %q", r.read("slept"), r.read("leaked"))
	}
	return c
}

func probe(t *testing.T, g *github) (*rig, *fidelity.Capture, string, int) {
	t.Helper()
	r := newRig(t, g)
	out, code := r.run([]string{"REGISTRIES_GO=YES"}, "registries.sh")
	return r, r.clean(out), out, code
}

func exchanges(c *fidelity.Capture) (out []fidelity.CaptureFile) {
	for _, f := range c.Files {
		if f.Kind == "exchange" {
			out = append(out, f)
		}
	}
	return out
}

// The whole live run, at GitHub's names, with every branch taken: the requests
// in their order, no secret anywhere, and files that the normaliser reads.
func TestRegistriesProbe(t *testing.T) {
	g := &github{npm: "served", cdn: "pkg-containers.githubusercontent.com"}
	r, c, out, code := probe(t, g)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	m, p, b := "ghcr.io/v2/"+image+"/manifests/2.12.2", "ghcr.io/v2/"+image+"/manifests/"+digest.FromString(platformManifest()).String(), "ghcr.io/v2/"+image+"/blobs/"+digest.FromString(config).String()
	docker, npm := "application/vnd.docker.distribution.manifest.v2+json", "npm.pkg.github.com/@github%2Fmini-throttle"
	ask := "GET ghcr.io/token?service=ghcr.io&scope=repository:" + image + ":pull [(none)]"
	blob := "pkg-containers.githubusercontent.com/ghcr1/" + inPath + "/blobs/" + digest.FromString(config).String()
	tarball := "npm.pkg.github.com/download/@github/mini-throttle/1.0.0/abc"
	want := []string{
		ask, "GET ghcr.io/v2/" + image + "/tags/list [(none)] token 1",
		"GET " + m + " [(none)] token 1", "GET " + m + " [*/*] token 1", "GET " + m + " [" + docker + "] token 1", "GET " + m + " [" + ociIndex + "] token 1",
		"GET " + p + " [(none)] token 1", "GET " + p + " [*/*] token 1", "GET " + p + " [" + docker + "] token 1", "GET " + p + " [" + ociImage + "] token 1",
		"HEAD " + b + " [(none)] token 1", "GET " + b + " [(none)] token 1", "GET " + blob + " [*/*]",
		"GET ghcr.io/v2/_catalog [(none)]", "GET ghcr.io/v2/_catalog [(none)] token 1",
		"GET " + m + " [" + ociIndex + "] invalid", ask,
		"GET " + npm + " [application/json]", "GET " + npm + " [" + npmShort + "]", "HEAD " + npm + " [application/json]",
		"GET " + npm + " [application/json] invalid", "GET " + npm + " [" + npmShort + "] invalid", "HEAD " + npm + " [application/json] invalid",
		"GET npm.pkg.github.com/@github%2Fdigital-twins-probe-nothing-here [application/json]",
		"HEAD " + tarball + " [(none)]", "HEAD pkg-npm.githubusercontent.com/" + inPath + " [*/*]",
		"GET " + tarball + " [(none)]", "GET pkg-npm.githubusercontent.com/" + inPath + " [*/*]",
		"GET " + m + " [" + ociIndex + "] token 1", "GET " + m + " [" + ociIndex + "] token 1",
	}
	if !slices.Equal(g.asked, want) {
		t.Errorf("asked:\n%s\nwant:\n%s", strings.Join(g.asked, "\n"), strings.Join(want, "\n"))
	}
	if len(want) > 30 {
		t.Errorf("%d requests", len(want))
	}

	if left := r.read("slept"); strings.Count(left, "\n") < 29 {
		t.Errorf("paused %d times", strings.Count(left, "\n"))
	}
	checkFiles(t, c)
	checkNotes(t, c)
}

// checkFiles is that the files say what was sent, in the format of
// docs/fidelity.md, and what they redact is alike in a Location and after it.
func checkFiles(t *testing.T, c *fidelity.Capture) {
	t.Helper()
	files := exchanges(c)
	header := func(f fidelity.CaptureFile, name string) string {
		for _, h := range f.Request.Headers {
			if h[0] == name {
				return h[1]
			}
		}
		return "(none)"
	}
	if got := header(files[1], "authorization"); got != fmt.Sprintf("Bearer <the token of %03d>", files[0].N) {
		t.Errorf("authorization %q", got)
	}
	if got := header(files[2], "accept") + header(files[3], "accept") + header(files[3], "x-github-api-version"); got != "(none)*/*(none)" {
		t.Errorf("accept %q", got)
	}
	if got := string(files[0].Response.Body); !strings.Contains(got, `"expires_in": 300`) && !strings.Contains(got, `"expires_in":300`) || !strings.Contains(got, `the token of `) {
		t.Errorf("the token's answer: %s", got)
	}
	location := files[11].Response.Header("location")
	if want := savedAt + digest.FromString(config).String() + redacted; location != want {
		t.Errorf("location\n%s\nwant\n%s", location, want)
	}
	if files[12].Request.URL != location {
		t.Errorf("the redirect says\n%s\nand its request\n%s", location, files[12].Request.URL)
	}
	rec, err := fidelity.Normalise(c, "")
	if err != nil {
		t.Fatalf("the normaliser: %v", err)
	}
	steps, err := json.Marshal(rec.Steps)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{fmt.Sprintf("{{location:%d}}", files[11].N), fmt.Sprintf("{{token:%d}}", files[0].N)} {
		if !bytes.Contains(steps, []byte(want)) {
			t.Errorf("no step has %s", want)
		}
	}
}

func checkNotes(t *testing.T, c *fidelity.Capture) {
	t.Helper()
	notes := notesOf(c)
	for _, want := range []string{
		`base64 of 3 fields with : between them: "v1"; the repository asked for; a number of 19 digits, no time near now`,
		"It isn't the token given before: field 3 is another number", "the URL's parameters: se, sig, sp, hmac, st, skoid, jwt, novel. Its times: se is ",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("no note says %q:\n%s", want, notes)
		}
	}
}

func notesOf(c *fidelity.Capture) string {
	var b strings.Builder
	for _, f := range c.Files {
		_, _ = b.WriteString(f.Text + "\n")
	}
	return b.String()
}

// What the registries may do instead: each ends as it should, and says so.
func TestRegistriesProbeCopes(t *testing.T) {
	const cdn = "pkg-containers.githubusercontent.com"
	for name, tc := range map[string]struct {
		github *github
		sent   int
		code   int
		says   string
	}{
		"npm refuses nobody":  {&github{npm: "401", cdn: cdn}, 26, 0, "K13's tarball isn't asked"},
		"another host":        {&github{npm: "401", cdn: "blobs.example.com"}, 25, 0, "wasn't followed: its host isn't expected (blobs.example.com)"},
		"a look-alike host":   {&github{npm: "401", cdn: "x.githubusercontent.com.example.com"}, 25, 0, "its host isn't expected"},
		"a limit":             {&github{npm: "401", cdn: cdn, limitAt: 3}, 3, 4, "a limit"},
		"no token for nobody": {&github{npm: "401", noTokens: true}, 8, 0, "it gave no token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, c, out, code := probe(t, tc.github)
			out += notesOf(c)
			if code != tc.code || len(tc.github.asked) != tc.sent || !strings.Contains(out, tc.says) {
				t.Errorf("exit %d after %d requests, want %d after %d and %q\n%s", code, len(tc.github.asked), tc.code, tc.sent, tc.says, out)
			}
			if _, err := fidelity.Normalise(c, ""); err != nil {
				t.Errorf("the normaliser: %v", err)
			}
		})
	}
}

// What somebody pushed keeps what looks like an address, if its exact bytes
// have the digest it was asked for by or that its answer names, and nothing
// else does. Secrets are redacted in it all the same.
func TestRegistryKeepsPushedContent(t *testing.T) {
	const address = "203.0.113.7"
	// Spaced as no JSON writer would, and ended by a newline: the digest is of
	// these bytes, not of what is saved.
	content := `{ "clt":"26.3.0.0.1.1771626560",  "version":"10.0.190.41", "dns":["8.8.8.8"],
 "echo":"` + invented(1) + ` ` + invented(2) + ` ` + jwt + `", "source":"https://example.com/1.2.3.4?sig=` + sig + `" }` + "\n"
	const echo = `"echo":"<redacted> <redacted token> <redacted token>","source":"https://example.com/%s?sig=<redacted>"}`
	kept := `{"clt":"26.3.0.0.1.1771626560","version":"10.0.190.41","dns":["8.8.8.8"],` + fmt.Sprintf(echo, "1.2.3.4")
	lost := `{"clt":"<client ip>.1.1771626560","version":"<client ip>","dns":["<client ip>"],` + fmt.Sprintf(echo, "<client ip>")
	refusal := `{"errors":[{"code":"DENIED","message":"` + address + ` may not"}]}`
	refused := `{"errors":[{"code":"DENIED","message":"<client ip> may not"}]}`
	names := func(body string) map[string]string {
		return map[string]string{"Docker-Content-Digest": digest.FromString(body).String(), "X-Caller": address}
	}
	byDigest := "manifests/" + digest.FromString(content).String()
	for name, tc := range map[string]struct {
		at     string
		answer pushed
		want   string
	}{
		"its answer names its digest":     {"manifests/1.0", pushed{200, names(content), content}, kept},
		"asked for by digest":             {byDigest, pushed{200, map[string]string{"X-Caller": address}, content}, kept},
		"text, not JSON":                  {"manifests/1.0", pushed{200, names("v 1.2.3.4.5\n"), "v 1.2.3.4.5\n"}, `"v 1.2.3.4.5\n"`},
		"its digest header is false":      {"manifests/1.0", pushed{200, names(content + " "), content}, lost},
		"no digest":                       {"manifests/1.0", pushed{200, map[string]string{"X-Caller": address}, content}, lost},
		"other bytes than were asked for": {byDigest, pushed{200, map[string]string{"X-Caller": address}, content + " "}, lost},
		"an error":                        {byDigest, pushed{403, map[string]string{"X-Caller": address}, refusal}, refused},
		"an error with a false digest":    {byDigest, pushed{403, names(content), refusal}, refused},
		"an error with its own digest":    {"manifests/1.0", pushed{403, names(refusal), refusal}, refused},
	} {
		t.Run(name, func(t *testing.T) {
			path := "/v2/" + image + "/" + tc.at
			r := newRig(t, &github{pushed: map[string]pushed{path: tc.answer}})
			out, code := r.run(nil, "-c", ". ./lib.sh; capture_start pushed; registry anon GET container '/token?service=ghcr.io&scope=repository:"+image+":pull'; TOKEN_OF=$CAPTURE_N registry anon GET container "+path)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, out)
			}
			got := exchanges(r.clean(out))[1].Response
			var body bytes.Buffer
			if err := json.Compact(&body, got.Body); err != nil {
				t.Fatal(err)
			}
			if body.String() != tc.want {
				t.Errorf("saved\n%s\nwant\n%s", body.String(), tc.want)
			}
			if caller := got.Header("x-caller"); caller != "<client ip>" {
				t.Errorf("a header says %q", caller)
			}
		})
	}
}

// The bytes a redirect leads to are asked for by the digest in its URL.
func TestRegistryKeepsRedirectedContent(t *testing.T) {
	const blob = `{"os.version":"10.0.190.41"}`
	at := "/ghcr1/blobs/" + digest.FromString(blob).String()
	r := newRig(t, &github{pushed: map[string]pushed{
		"/v2/a/b/blobs/x": {307, map[string]string{"Location": "https://pkg-containers.githubusercontent.com" + at + signed}, ""},
		at:                {200, nil, blob},
	}})
	out, code := r.run(nil, "-c", ". ./lib.sh; capture_start pushed; registry anon GET container /v2/a/b/blobs/x; follow GET $CAPTURE_N")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if got := string(exchanges(r.clean(out))[1].Response.Body); !strings.Contains(got, "10.0.190.41") {
		t.Errorf("saved %s", got)
	}
}

// Content with its digest is searched for secrets like anything else. A
// member's name isn't redacted, so a token there has to stop the script.
func TestRegistryPushedContentIsSearched(t *testing.T) {
	body := `{"` + invented(1) + `":"1.2.3.4"}`
	path := "/v2/a/b/manifests/" + digest.FromString(body).String()
	r := newRig(t, &github{pushed: map[string]pushed{path: {200, nil, body}}})
	out, code := r.run(nil, "-c", ". ./lib.sh; capture_start pushed; registry anon GET container '/token?service=ghcr.io&scope=repository:a/b:pull'; registry anon GET container "+path)
	if code != 1 || !strings.Contains(out, "a token or a signature is still in what 002 would save") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if got := exchanges(r.clean(out)); len(got) != 1 {
		t.Errorf("%d exchanges are saved", len(got))
	}
}

// What the library won't send, whatever a script asks, and that a script runs
// only when told to.
func TestRegistryRefusals(t *testing.T) {
	g := &github{npm: "served", cdn: "pkg-containers.githubusercontent.com"}
	r := newRig(t, g)
	if out, code := r.run(nil, "registries.sh"); code != 2 || !strings.Contains(out, "REGISTRIES_GO=YES") {
		t.Errorf("unasked: exit %d\n%s", code, out)
	}
	pull := "/token?service=ghcr.io&scope=repository:a/b:pull"
	for i, ask := range []string{
		"registry anon POST container /v2/a/b/blobs/uploads/", "registry anon DELETE npm /@a%2fb", "registry alpha GET container /v2/", "registry admin GET npm /@a%2fb",
		"registry anon GET container '" + pull + ",push'", "registry anon GET container '" + pull + "&scope=repository:a/b:push'", "registry anon GET container '/token'",
		"registry anon GET container '/v2/../token?service=ghcr.io&scope=repository:a/b:push'", "registry anon GET api /user", "registry anon GET container @example.com/v2/",
		"registry anon GET npm '/@a%2fb?x=1'", "follow GET 001", "TOKEN_OF=001 registry anon GET container /v2/", "set -x; registry anon GET container /v2/",
		"_registry_send anon GET https://example.com/ x ''", "_registry_send anon GET 'https://ghcr.io@example.com/' x ''",
		"REGISTRY_MAX=0 registry anon GET container /v2/", "TOKEN_OF=001 registry invalid GET container /v2/",
	} {
		out, code := r.run(nil, "-c", fmt.Sprintf(". ./lib.sh; capture_start refused-%d; %s", i, ask))
		if code != 2 || !strings.Contains(out, "refused, nothing sent") {
			t.Errorf("%s: exit %d\n%s", ask, code, out)
		}
	}
	if len(g.asked) != 0 || strings.Contains(r.read("commands"), "curl ") {
		t.Errorf("asked %q", g.asked)
	}
}

// How a signed URL and a token are written, by samples: AWS's, Azure's, ones
// that nothing is known of, and what each decodes to.
func TestRegistryRedaction(t *testing.T) {
	testinput.Files(t, "registry.jq")
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq is not on PATH")
	}
	run := func(filter, in string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), jq, "-L", ".", "-r", `include "registry"; `+filter) //nolint:gosec // G204: the test's own filters
		cmd.Stdin = strings.NewReader(in)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s of %s: %v", filter, in, err)
		}
		return strings.TrimSuffix(string(out), "\n")
	}
	quote := func(s string) string {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for in, want := range map[string]string{
		"https://b.s3.amazonaws.com/a/1.2.3?X-Amz-Date=20300101T000000Z&X-Amz-Expires=300&X-Amz-Signature=ab12&X-Amz-Credential=AKIA%2F1&X-Amz-SignedHeaders=host": "https://b.s3.amazonaws.com/a/1.2.3?X-Amz-Date=20300101T000000Z&X-Amz-Expires=300&X-Amz-Signature=<redacted>&X-Amz-Credential=<redacted>&X-Amz-SignedHeaders=<redacted>",
		"https://h/x?se=2030-01-01T00:10Z&st=not-a-time&X-Amz-Expires=ab":                                                                                          "https://h/x?se=2030-01-01T00:10Z&st=<redacted>&X-Amz-Expires=<redacted>",
		"https://h/x?c2lnbmF0dXJl==": "https://h/x?<redacted>=<redacted>",
		"https://h/x?signature&a=":   "https://h/x?<redacted>=<redacted>&<redacted>=<redacted>",
		"https://user:pw@h/x":        "https://<redacted>/x",
		"https://h/x#frag":           "https://h/x#<redacted>",
		"/_blobs/sha256:" + strings.Repeat("a", 64) + "?ticket=Zm9v": "/_blobs/sha256:" + strings.Repeat("a", 64) + "?ticket=<redacted>",
		"https://h/3fa85f64-5717-4562-b3fc-2c963f66afa6/x.tgz":       "https://h/<36 characters>/x.tgz",
	} {
		if got := run("signed_url", quote(in)); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
		if u, err := url.Parse(in); err == nil && u.Fragment == "" && u.User == nil && !strings.Contains(run("signed_url", quote(in)), "characters>") {
			if got, _, _ := strings.Cut(want, "?"); !strings.HasPrefix(in, got) {
				t.Errorf("%s lost its path: %s", in, want)
			}
		}
	}
	if got := run("scrub([])", quote("a "+invented(7)+" b, see https://h/a?key=v.")); got != "a <redacted token> b, see https://h/a?key=<redacted>" {
		t.Errorf("scrubbed: %s", got)
	}
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for name, tc := range map[string]struct{ token, earlier, want string }{
		"nanoseconds":    {b64("v1:a/b:1900000300000000001"), "", `base64 of 3 fields with : between them: "v1"; the repository asked for; a number of 19 digits, as nanoseconds 5 min after the request`},
		"seconds before": {b64("v1:a/b:1899999400"), "", `"v1"; the repository asked for; a number of 10 digits, as seconds 10 min before the request`},
		"something else": {b64("v1:a/b:hunter2"), "", "7 characters, left out"},
		"another's":      {b64("v1:c/d:12"), "", `"v1"; 3 characters, left out; a number of 2 digits, no time near now`},
		"opaque":         {"\x01\x02", "", "2 characters that aren't base64 of text"},
		"later":          {b64("v1:a/b:1900000330000000001"), b64("v1:a/b:1900000300000000001"), "It isn't the token given before: field 3 is 30 s later"},
		"the same":       {b64("v1:a/b:12"), b64("v1:a/b:12"), "It is the token given before"},
		"a JWT":          {"eyJhbGciOiJIUzI1NiJ9." + strings.TrimRight(b64(`{"exp":1900000300,"sub":"hunter2"}`), "=") + ".c2ln", "", "a JWT, whose times are exp 5 min after the request"},
	} {
		in := fmt.Sprintf(`{"token":%s,"repository":"a/b","now":1900000000,"earlier":%s}`, quote(tc.token), map[bool]string{true: "null", false: quote(tc.earlier)}[tc.earlier == ""])
		got := run("describe_token", in)
		if !strings.Contains(got, tc.want) || strings.Contains(got, "hunter2") || strings.Contains(got, "1900000300") || strings.Contains(got, "c/d") {
			t.Errorf("%s: %s", name, got)
		}
	}
}
