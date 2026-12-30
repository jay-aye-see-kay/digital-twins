package registry_test

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
)

const (
	probe     = "../../../captures/20261225T053648Z-registries"
	ghcr      = "https://ghcr.io"
	npmGitHub = "https://npm.pkg.github.com"
)

// append adds an event of alice's.
func (f *fixture) append(p eventlog.Payload) {
	f.t.Helper()
	line, err := json.Marshal(map[string]any{"actor": "alice", "type": p.EventType(), "payload": p})
	if err != nil {
		f.t.Fatal(err)
	}
	if _, _, err := f.twin.Append(bytes.NewReader(line)); err != nil {
		f.t.Fatal(err)
	}
}

// probed is a twin with public packages by the names of those the probe asked for,
// asked what the probe asked.
type probed struct {
	*fixture

	hosts  map[string]string // each of GitHub's, and the twin's in its place
	tokens map[string]string // what the capture calls a token, and the twin's
	// digests are GitHub's and the twin's in turn, and bodies what is under each
	// of the twin's: an index, a platform's manifest and its config.
	digests []string
	bodies  map[string]string
	at      string // where the last redirect led
}

func newProbed(t *testing.T, capture *fidelity.Capture) *probed {
	t.Helper()
	p := &probed{
		fixture: newFixture(t, func(*fixture) http.HandlerFunc { return nil }),
		tokens:  map[string]string{"an invalid token": "nobody-issued-this-one"},
		bodies:  map[string]string{},
	}
	docker, node := httptest.NewServer(container.New(p.twin.Twin, ghcr)), httptest.NewServer(npm.New(p.twin.Twin, npmGitHub))
	t.Cleanup(docker.Close)
	t.Cleanup(node.Close)
	p.hosts = map[string]string{ghcr: docker.URL, npmGitHub: node.URL}

	for _, org := range []string{"homebrew", "github"} {
		p.append(orgdomain.OrgCreated{Login: org})
	}
	const hello, throttle = "homebrew/core/hello", "@github/mini-throttle"
	image := pkgtest.Image(hello, "", nil, []byte("a layer"))
	p.append(image)
	index := pkgtest.Index(hello, "", nil, image)
	for _, tag := range tagsOf(t, capture) {
		index.Tag = tag
		p.append(index)
	}
	p.append(pkgdomain.PackageVisibilityChanged{Kind: pkgdomain.Container, Package: hello, Visibility: pkgdomain.Public})
	p.append(pkgtest.NPM(throttle, "1.0.0", "", "", "latest"))
	p.append(pkgdomain.PackageVisibilityChanged{Kind: pkgdomain.NPM, Package: throttle, Visibility: pkgdomain.Public})

	config := image.Layers[0]
	for step, is := range map[int]string{10: string(index.Manifest.Data), 15: string(image.Manifest.Data), 18: string(config.Data)} {
		d := map[int]string{10: index.Manifest.Digest.String(), 15: image.Manifest.Digest.String(), 18: config.Digest.String()}[step]
		p.digests = append(p.digests, capture.Files[step-1].Response.Header("docker-content-digest"), d)
		p.bodies[d] = is
	}
	return p
}

// tagsOf are the tags the probe was listed.
func tagsOf(t *testing.T, capture *fidelity.Capture) []string {
	t.Helper()
	var list struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(capture.Files[4].Response.Body, &list); err != nil || len(list.Tags) == 0 {
		t.Fatalf("no tags in %s: %v", capture.Files[4].Base, err)
	}
	return list.Tags
}

// ask sends the twin a request of the probe's, as it was sent.
func (p *probed) ask(e fidelity.CaptureFile) answer {
	p.t.Helper()
	url := p.at
	for github, twins := range p.hosts {
		if path, ok := strings.CutPrefix(e.Request.URL, github); ok {
			url = twins + strings.NewReplacer(p.digests...).Replace(path)
		}
	}
	req, err := http.NewRequestWithContext(p.t.Context(), e.Request.Method, url, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	for _, h := range e.Request.Headers {
		if called, ok := strings.CutPrefix(h[1], "Bearer <"); ok {
			token := p.tokens[strings.TrimSuffix(called, ">")]
			if token == "" {
				p.t.Fatalf("%s: no token for %s", e.Base, h[1])
			}
			h[1] = "Bearer " + token
		}
		req.Header.Set(h[0], h[1])
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	body, err := io.ReadAll(res.Body)
	if err != nil {
		p.t.Fatal(err)
	}
	return answer{res.StatusCode, res.Header, string(body)}
}

// body is what the twin's answer has to have, and its length: GitHub's, but where
// that is of what is in a package, or is a token.
func (p *probed) body(e fidelity.CaptureFile, got answer) (body, length string) {
	p.t.Helper()
	digest := got.header.Get("Docker-Content-Digest")
	switch {
	case strings.Contains(e.Request.URL, "/token?"):
		var is struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal([]byte(got.body), &is); err != nil || is.Token == "" {
			p.t.Fatalf("%s: no token: %s", e.Base, got.body)
		}
		p.tokens["the token of "+e.Base[:3]] = is.Token
		body = `{"token":"` + is.Token + "\"}\n"
		return body, strconv.Itoa(len(body))
	case e.Response.Status == http.StatusOK && digest != "":
		body, length = p.bodies[digest], strconv.Itoa(len(p.bodies[digest]))
	case string(e.Response.Body) == "null":
		length = e.Response.Header("content-length")
	default:
		// The file has the JSON alone. That GitHub's is a byte longer is its length.
		var compact bytes.Buffer
		if err := json.Compact(&compact, e.Response.Body); err != nil {
			p.t.Fatal(err)
		}
		body, length = compact.String()+"\n", e.Response.Header("content-length")
	}
	if e.Request.Method == http.MethodHead {
		body = ""
	}
	return body, length
}

// TestTheProbesAnswers asks the twin all that the probe of the public registries
// asked GitHub (docs/packages.md#captured), and compares each answer with the
// capture's file: its status, every header, that there is no other, and its body
// with its length.
func TestTheProbesAnswers(t *testing.T) {
	t.Parallel()
	capture, err := fidelity.LoadCapture(probe)
	if err != nil {
		t.Fatal(err)
	}
	p := newProbed(t, capture)
	asked := 0
	for _, e := range capture.Files {
		if e.Kind != "exchange" {
			continue
		}
		asked++
		got := p.ask(e)
		if got.status != e.Response.Status {
			t.Errorf("%s: %d %s, want %d", e.Base, got.status, got.body, e.Response.Status)
			continue
		}
		if body, length := p.body(e, got); got.body != body || got.header.Get("Content-Length") != length {
			t.Errorf("%s: %q of %s bytes, want %q of %s", e.Base, got.body, got.header.Get("Content-Length"), body, length)
		}
		p.checkHeaders(e, got)
		if to := got.header.Get("Location"); to != "" {
			p.at = strings.Replace(to, ghcr, p.hosts[ghcr], 1)
		}
	}
	if asked != 26 {
		t.Errorf("%d exchanges, want the probe's 26", asked)
	}
}

// checkHeaders is that an answer has the headers of GitHub's and no other, each with
// all of its values and no more. Those that differ each time are only counted, and a
// redirect's Location is compared by its digest.
func (p *probed) checkHeaders(e fidelity.CaptureFile, got answer) {
	p.t.Helper()
	github := http.Header{}
	for _, h := range e.Response.Headers {
		github.Add(h[0], strings.NewReplacer(p.digests...).Replace(h[1]))
	}
	names := slices.AppendSeq(slices.Collect(maps.Keys(github)), maps.Keys(got.header))
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		want, is := github[name], got.header[name]
		switch name {
		case "X-Github-Edge-Region": // whose value is redacted, so the twin sends none
			want = nil
		case "Date", "X-Github-Request-Id", "Content-Length": // the last is checked with the body
			if len(is) == len(want) {
				continue
			}
		case "Location":
			want, is = digestsIn(want), digestsIn(is)
		}
		// GitHub's blobs are another service's, so of its headers only these say
		// anything of the twin's.
		if strings.Contains(e.Base, "-follow-") && name != "Content-Type" && name != "Accept-Ranges" {
			continue
		}
		if !slices.Equal(is, want) {
			p.t.Errorf("%s: %s is %q, want %q", e.Base, name, is, want)
		}
	}
}

// digestsIn is the digest that each address ends in, before its query.
func digestsIn(addresses []string) []string {
	out := make([]string, 0, len(addresses))
	for _, to := range addresses {
		to, _, _ = strings.Cut(to, "?")
		out = append(out, to[strings.LastIndex(to, "/")+1:])
	}
	return out
}
