package fidelity

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // npm's shasum
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// syntheticPath is a recording of the twin itself, in the form a capture of the
// registries will have. It is NOT evidence of anything GitHub does: it is how the
// replay of a registry is exercised with no capture there. SYNTHETIC=write makes
// it again, after a change to what the twin answers.
const syntheticPath = "testdata/synthetic/registries.jsonl"

// taker is a client of a twin that writes down its exchanges as the capture
// library would: what the replay is given, from a twin with other random values.
type taker struct {
	t       *testing.T
	hosts   map[string]http.Handler
	clk     *clock.Clock
	secrets []string // old and new, in turn
	capture *Capture
	last    *httptest.ResponseRecorder
}

func newTaker(t *testing.T, seed []byte) *taker {
	t.Helper()
	clk, err := clock.NewManual(time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blobs.Close() })
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(2), Seed: bytes.NewReader(seed), Blobs: blobs})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	api, err := server.New(tw.Twin, server.WithAPIURL(githubAPI))
	if err != nil {
		t.Fatal(err)
	}
	k := &taker{t: t, clk: clk, hosts: map[string]http.Handler{githubAPI: api}, capture: &Capture{Name: "synthetic-registries", Synthetic: true}}
	for _, o := range registryOrigins() {
		k.hosts[o.url] = o.serve(tw.Twin, o.url)
	}
	return k
}

func (k *taker) add(f CaptureFile) {
	f.N = len(k.capture.Files) + 1
	f.Base = fmt.Sprintf("%03d-synthetic.json", f.N)
	k.capture.Files = append(k.capture.Files, f)
}

func (k *taker) note(text string) { k.add(CaptureFile{Kind: "note", Text: text}) }

// redact takes the tokens, tickets and credentials out of what is written down.
func (k *taker) redact(s string) string { return strings.NewReplacer(k.secrets...).Replace(s) }

func jsonOf(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// send sends a request, and is its number. auth is what is sent, and said what the
// capture says of it. A body that isn't text is written down as base64.
func (k *taker) send(persona, auth, said, method, at string, body []byte, headers ...[2]string) int {
	k.t.Helper()
	if err := k.clk.AdvanceBy(time.Second); err != nil {
		k.t.Fatal(err)
	}
	host := at[:strings.Index(at[len("https://"):], "/")+len("https://")]
	req := httptest.NewRequestWithContext(k.t.Context(), method, at, bytes.NewReader(body))
	f := CaptureFile{Kind: "exchange", Persona: persona, Request: CaptureRequest{Method: method, URL: k.redact(at)}}
	if auth != "" {
		req.Header.Set("Authorization", auth)
		f.Request.Headers = append(f.Request.Headers, [2]string{"authorization", said})
	}
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
		f.Request.Headers = append(f.Request.Headers, h)
	}
	switch {
	case body == nil:
	case bytes.ContainsRune(body, 0):
		f.Request.Body = jsonOf(map[string]any{"base64": body})
	default:
		f.Request.Body = jsonOf(string(body))
	}
	k.last = httptest.NewRecorder()
	k.hosts[host].ServeHTTP(k.last, req)
	res := k.last.Result()
	_ = res.Body.Close()
	k.learn(at, res)
	f.Response.Status = res.StatusCode
	for name, vs := range res.Header {
		if strings.HasPrefix(name, "X-Twin-") {
			continue
		}
		for _, v := range vs {
			f.Response.Headers = append(f.Response.Headers, [2]string{strings.ToLower(name), k.redact(v)})
		}
	}
	slices.SortFunc(f.Response.Headers, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	if raw := k.redact(k.last.Body.String()); json.Valid([]byte(raw)) {
		f.Response.Body = json.RawMessage(raw)
	} else if raw != "" {
		f.Response.Body = jsonOf(strings.ToValidUTF8(raw, "\uFFFD"))
	}
	k.add(f)
	return len(k.capture.Files)
}

// learn keeps what an answer gave that isn't to be written down.
func (k *taker) learn(at string, res *http.Response) {
	if strings.HasPrefix(at, githubContainer+tokenPath) && res.StatusCode == http.StatusOK {
		k.secrets = append(k.secrets, k.token(), "<redacted token>")
	}
	if _, ticket, ok := strings.Cut(res.Header.Get("Location"), "ticket="); ok {
		k.secrets = append(k.secrets, ticket, "<redacted>")
	}
}

func (k *taker) token() string {
	k.t.Helper()
	var body struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(k.last.Body.Bytes(), &body); err != nil || body.Token == "" {
		k.t.Fatalf("no token: %s", k.last.Body)
	}
	return body.Token
}

func (k *taker) location() string { return k.last.Header().Get("Location") }

// as is a persona's GitHub token, as npm and the API are sent it, and what a
// capture says of it.
func as(persona string) (auth, said string) {
	name := persona
	if persona == "invalid" {
		name = "an invalid"
	}
	return "Bearer " + lab.PackagesPersonas()[persona], "Bearer <" + name + " token>"
}

func basic(persona string) (auth, said string) {
	bearer, says := as(persona)
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("x:"+strings.TrimPrefix(bearer, "Bearer "))), strings.Replace(says, "Bearer", "Basic", 1)
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

const ociManifest = "application/vnd.oci.image.manifest.v1+json"

// sender sends a request as somebody who has signed in.
type sender func(method, at string, body []byte, headers ...[2]string)

func (k *taker) sender(persona, auth, said string) sender {
	return func(method, at string, body []byte, headers ...[2]string) {
		k.t.Helper()
		k.send(persona, auth, said, method, at, body, headers...)
	}
}

// takePull is refused, signs in and pulls, as a capture would. It gives who is
// signed in, and the digest of a layer.
func takePull(k *taker) (sender, string) {
	const repo = githubContainer + "/v2/" + lab.PackageWeb
	const vault = githubContainer + "/v2/" + lab.PackageVault
	k.note("signing in")
	k.send("anon", "", "", http.MethodGet, githubContainer+"/v2/", nil)
	auth, said := as("invalid")
	k.send("invalid", auth, said, http.MethodGet, githubContainer+"/v2/", nil)
	k.send("alpha", "", "", http.MethodGet, vault+"/manifests/1.0", nil)
	auth, said = basic("alpha")
	k.send("alpha", auth, said, http.MethodGet, githubContainer+"/token?service=ghcr.io&scope=repository:"+lab.PackageVault+":pull", nil)
	gave := k.send("alpha", auth, said, http.MethodGet, githubContainer+"/token?service=ghcr.io&scope=repository:"+lab.PackageWeb+":pull,push&scope=repository:"+lab.PackageTools+":pull", nil)
	auth, said = "Bearer "+k.token(), fmt.Sprintf("Bearer <the token of %03d>", gave)
	alpha := k.sender("alpha", auth, said)
	alpha(http.MethodGet, githubContainer+"/v2/", nil)

	k.note("reads: pulling")
	image := [2]string{"accept", ociManifest}
	alpha(http.MethodGet, repo+"/manifests/1.0", nil, [2]string{"accept", "application/vnd.oci.image.index.v1+json"})
	alpha(http.MethodHead, repo+"/manifests/1.1", nil, image)
	alpha(http.MethodGet, repo+"/manifests/nothing", nil)
	alpha(http.MethodGet, repo+"/manifests/1.1", nil, image)
	var pulled struct {
		Layers []struct {
			Digest string `json:"digest"`
		} `json:"layers"`
	}
	if err := json.Unmarshal(k.last.Body.Bytes(), &pulled); err != nil || len(pulled.Layers) == 0 {
		k.t.Fatalf("no image: %v %d %s", err, k.last.Code, k.last.Body)
	}
	layer := repo + "/blobs/" + pulled.Layers[0].Digest
	alpha(http.MethodHead, layer, nil)
	alpha(http.MethodGet, layer, nil)
	k.send("anon", "", "", http.MethodGet, k.location(), nil)
	alpha(http.MethodGet, repo+"/tags/list?n=1", nil)
	alpha(http.MethodGet, repo+"/referrers/"+pulled.Layers[0].Digest, nil)
	alpha(http.MethodGet, githubContainer+"/v2/_catalog", nil) // refused by name (K11)
	return alpha, pulled.Layers[0].Digest
}

// takePush pushes an image to the package takePull pulled from.
func takePush(k *taker, alpha sender, mounted string) {
	const repo = githubContainer + "/v2/" + lab.PackageWeb
	k.note("pushing")
	bytesOf := []byte("a layer\x00\xff that isn't text")
	alpha(http.MethodPost, repo+"/blobs/uploads/", nil)
	alpha(http.MethodPatch, k.location(), bytesOf[:9], [2]string{"content-range", "0-8"})
	alpha(http.MethodGet, k.location(), nil)
	alpha(http.MethodPut, k.location()+"?digest="+digestOf(bytesOf), bytesOf[9:])
	alpha(http.MethodPost, repo+"/blobs/uploads/", nil)
	config := []byte(`{ "architecture": "amd64", "os": "linux", "created": "2020-02-02T02:02:02Z", "rootfs": {"type": "layers", "diff_ids": ["` + digestOf(bytesOf) + `"]} }`)
	alpha(http.MethodPut, k.location()+"?digest="+digestOf(config), config)
	alpha(http.MethodPost, repo+"/blobs/uploads/", nil)
	alpha(http.MethodDelete, k.location(), nil)
	alpha(http.MethodPost, repo+"/blobs/uploads/?mount="+mounted+"&from="+lab.PackageWeb, nil)
	// Its digest is of these bytes, spaces and order of members included.
	manifest := fmt.Appendf(nil, "{\n  \"schemaVersion\": 2, \"mediaType\": %q,\n  \"layers\": [{\"size\": %d, \"mediaType\": \"application/vnd.oci.image.layer.v1.tar\", \"digest\": %q}],\n"+
		"  \"config\": {\"mediaType\": \"application/vnd.oci.image.config.v1+json\", \"digest\": %q, \"size\": %d}\n}\n",
		ociManifest, len(bytesOf), digestOf(bytesOf), digestOf(config), len(config))
	alpha(http.MethodPut, repo+"/manifests/2.0", manifest, [2]string{"content-type", ociManifest})
	alpha(http.MethodGet, repo+"/manifests/"+digestOf(manifest), nil, [2]string{"accept", ociManifest})
	alpha(http.MethodGet, repo+"/blobs/"+digestOf(config), nil)
	k.send("anon", "", "", http.MethodGet, k.location(), nil)
	alpha(http.MethodDelete, repo+"/manifests/2.0", nil)
}

// takeAPI reads what was pushed over the API, whose IDs are placeholders beside
// digests that aren't.
func takeAPI(k *taker) {
	k.note("reads: the versions over REST")
	auth, said := as("bravo")
	const versions = githubAPI + "/orgs/" + lab.Org + "/packages/container/sandbox-a%2Fweb/versions"
	k.send("bravo", auth, said, http.MethodGet, versions, nil)
	var list []struct {
		ID json.Number `json:"id"`
	}
	if err := json.Unmarshal(k.last.Body.Bytes(), &list); err != nil || len(list) == 0 {
		k.t.Fatalf("versions: %v %s", err, k.last.Body)
	}
	k.send("bravo", auth, said, http.MethodGet, versions+"/"+list[0].ID.String(), nil)
}

func takeNPM(k *taker) {
	const web, secrets = githubNPM + "/@" + lab.Org + "%2fweb", githubNPM + "/@" + lab.Org + "%2fsecrets"
	const tags = githubNPM + "/-/package/@" + lab.Org + "%2fweb/dist-tags"
	k.note("reads: installing")
	auth, said := as("alpha")
	alpha := k.sender("alpha", auth, said)
	k.send("anon", "", "", http.MethodGet, githubNPM+"/-/ping", nil)
	alpha(http.MethodGet, secrets, nil)
	alpha(http.MethodGet, web, nil, [2]string{"accept", mediaShortPackument})
	alpha(http.MethodGet, web, nil)
	var packument struct {
		Versions map[string]struct {
			Dist struct {
				Tarball string `json:"tarball"`
			} `json:"dist"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(k.last.Body.Bytes(), &packument); err != nil {
		k.t.Fatal(err)
	}
	alpha(http.MethodGet, packument.Versions["1.0.0"].Dist.Tarball, nil)
	k.send("anon", "", "", http.MethodGet, k.location(), nil)

	k.note("publishing")
	tarball := []byte("a tarball, near enough")
	one, five := sha1.Sum(tarball), sha512.Sum512(tarball) //nolint:gosec // npm's shasum
	body := fmt.Appendf(nil, `{"_id":"@%[1]s/web","name":"@%[1]s/web","dist-tags":{"latest":"3.0.0"},"versions":{"3.0.0":{"name":"@%[1]s/web","version":"3.0.0","dist":{"shasum":%[2]q,"integrity":%[3]q,"tarball":"http://x/web.tgz"}}},"access":null,"_attachments":{"@%[1]s/web-3.0.0.tgz":{"content_type":"application/octet-stream","data":%[4]q,"length":%[5]d}}}`,
		lab.Org, hex.EncodeToString(one[:]), "sha512-"+base64.StdEncoding.EncodeToString(five[:]), base64.StdEncoding.EncodeToString(tarball), len(tarball))
	k.send("anon", "", "", http.MethodPut, web, body, [2]string{"content-type", "application/json"})
	alpha(http.MethodPut, web, body, [2]string{"content-type", "application/json"})
	alpha(http.MethodPut, tags+"/next", []byte(`"3.0.0"`), [2]string{"content-type", "application/json"})
	alpha(http.MethodGet, tags, nil)
	alpha(http.MethodDelete, tags+"/next", nil)
	alpha(http.MethodGet, web, nil)
}

func packagesSeed(t *testing.T) []byte {
	t.Helper()
	plan, err := lab.NewPackagesPlan()
	if err != nil {
		t.Fatal(err)
	}
	return plan.Seed()
}

func readSynthetic(t *testing.T) *Recording {
	t.Helper()
	raw, err := os.ReadFile(syntheticPath)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := ReadRecording(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Header.Synthetic {
		t.Fatal("a recording of the twin that doesn't say so")
	}
	return rec
}

// TestSyntheticRecording makes a recording of the twin's registries, by way of a
// capture, and checks that the one kept is it.
func TestSyntheticRecording(t *testing.T) {
	k := newTaker(t, packagesSeed(t))
	alpha, layer := takePull(k)
	takePush(k, alpha, layer)
	takeAPI(k)
	takeNPM(k)
	made, err := Normalise(k.capture, "none: made by TestSyntheticRecording")
	if err != nil {
		t.Fatal(err)
	}
	text, err := made.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SYNTHETIC") == "write" {
		if err := os.WriteFile(syntheticPath, text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if have, err := os.ReadFile(syntheticPath); err != nil || !bytes.Equal(have, text) {
		t.Fatalf("%s isn't what the twin answers now (%v): make it again with SYNTHETIC=write", syntheticPath, err)
	}
}

// replaySynthetic replays the synthetic recording, with a change to its steps,
// against a twin whose tokens, tickets and upload sessions aren't those of the one
// it was made from. It gives the divergences by step.
func replaySynthetic(t *testing.T, seed []byte, change func([]Step)) map[int][]Divergence {
	t.Helper()
	rec := readSynthetic(t)
	change(rec.Steps)
	results, err := Replay(t.Context(), rec, World{Seed: seed, Tokens: lab.PackagesPersonas(), JWTs: lab.JWTs()}, Area)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int][]Divergence{}
	for _, r := range results {
		if len(r.Divergences) > 0 {
			out[r.Step.N] = r.Divergences
		}
	}
	return out
}

// TestReplayRegistries shows that a registry's recording replays, and that the
// replay sees what is wrong in one. It shows nothing of GitHub.
func TestReplayRegistries(t *testing.T) {
	seed, rec := packagesSeed(t), readSynthetic(t)
	step := func(method, path string) int {
		t.Helper()
		i := slices.IndexFunc(rec.Steps, func(s Step) bool {
			return s.Request.Method == method && strings.Contains(s.Request.Path, path) && s.Response.Status != http.StatusForbidden
		})
		if i < 0 {
			t.Fatalf("no step %s %s", method, path)
		}
		return i
	}
	head, token, catalog := step(http.MethodHead, "/manifests/1.1"), step(http.MethodGet, tokenPath), step(http.MethodGet, "/_catalog")
	const scope = tokenPath + "?scope="

	if got := replaySynthetic(t, seed, func([]Step) {}); len(got) > 0 {
		t.Errorf("as it was made: %v", got)
	}
	for _, c := range []struct {
		name     string
		change   func([]Step)
		at       int    // the step that diverges
		alone    bool   // and no other does
		where    string // its one divergence
		kind     string
		declined string // what explains it
	}{
		{"what the twin declines", func(s []Step) { s[catalog].Response.Status = http.StatusNotFound },
			catalog, true, "status", DivValue, "container registry: GET /v2/_catalog"},
		{"another digest", func(s []Step) {
			for i, h := range s[head].Response.Headers {
				if h[0] == headerDigest {
					s[head].Response.Headers[i][1] = digestOf([]byte("another"))
				}
			}
		}, head, true, "header docker-content-digest", DivValue, ""},
		{"a token the twin refuses", func(s []Step) { s[token].Request.Path = scope + "repository:" + lab.PackageVault + ":pull" },
			head, false, WhereRequest, DivUnbound, ""},
		{"a token the twin declines", func(s []Step) { s[token].Request.Path = scope + "registry:catalog:*" },
			head, false, WhereRequest, DivUnbound, "container registry: a token for the scope registry:catalog:*"},
	} {
		got := replaySynthetic(t, seed, c.change)
		ds := got[rec.Steps[c.at].N]
		if len(ds) != 1 || ds[0].Where != c.where || ds[0].Kind != c.kind || ds[0].NotImplemented != c.declined || c.alone && len(got) != 1 {
			t.Errorf("%s: %v, among %d steps that diverge", c.name, ds, len(got))
		}
	}
}

// A synthetic recording can't be scored, wherever it is put, and none is among
// the recordings.
func TestSyntheticIsNoEvidence(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(syntheticPath)
	if err != nil {
		t.Fatal(err)
	}
	s, dir := Scenario{Name: "sneaked"}, t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "recordings"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.RecordingPath(dir), raw, 0o600); err != nil { //nolint:gosec // G703: a directory of the test's
		t.Fatal(err)
	}
	if _, err := loadRecording(dir, s); !errors.Is(err, ErrSynthetic) {
		t.Errorf("loaded a synthetic recording: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(root, "recordings", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("recordings: %v, %d", err, len(files))
	}
	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // G304: a recording of the repository
		if err != nil {
			t.Fatal(err)
		}
		var h RecordingHeader
		if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&h); err != nil || h.Synthetic {
			t.Errorf("%s: %v, synthetic %t", f, err, h.Synthetic)
		}
	}
}

func registryExchange(n int, method, url, auth string, status int, body string, headers ...[2]string) CaptureFile {
	f := exchange(n, method, url, "Fri, 25 Dec 2026 00:00:01 GMT", body)
	f.Response.Status = status
	f.Response.Headers = append(f.Response.Headers, headers...)
	if auth != "" {
		f.Request.Headers = [][2]string{{"authorization", auth}}
	}
	return f
}

// TestNormaliseRegistry: digests and what was pushed are kept; tokens, tickets,
// upload sessions and GitHub's own times aren't.
func TestNormaliseRegistry(t *testing.T) {
	t.Parallel()
	digest := "sha256:" + strings.Repeat("7", 64)
	const shasum, repo = "7777777777777777777777777777777777777777", githubContainer + "/v2/acme/web"
	const store = "https://pkg-containers.githubusercontent.com/ghcr1/blobs/"
	c := &Capture{Name: "x", Files: []CaptureFile{
		// 7 is an ID, which no digest holds.
		registryExchange(1, "GET", githubAPI+"/versions", "", 200, `{"id":7,"name":"`+digest+`","url":"https://api.github.com/versions/7"}`),
		registryExchange(2, "GET", githubContainer+"/token?scope=x", "Basic <alpha token>", 200, `{"token":"secret"}`),
		registryExchange(3, "GET", repo+"/blobs/"+digest, "Bearer <the token of 002>", 307, ``, [2]string{"location", store + digest + "?se=1&sig=ab"}),
		registryExchange(4, "GET", store+digest+"?se=1&sig=ab", "", 200, `{"created":"2020-01-01T00:00:00Z","id":7}`, [2]string{"etag", `"0x8D"`}, [2]string{"content-length", "9"}),
		registryExchange(5, "POST", repo+"/blobs/uploads/", "", 202, ``, [2]string{"location", "/v2/acme/web/blobs/upload/aa-77?_state=zz"}, [2]string{"docker-upload-uuid", "aa-77"}),
		registryExchange(6, "PUT", repo+"/blobs/upload/aa-77?_state=zz&digest="+digest, "", 201, ``, [2]string{"location", repo + "/blobs/" + digest}),
		registryExchange(7, "HEAD", repo+"/manifests/1", "", 200, ``, [2]string{"docker-content-digest", digest}, [2]string{"etag", `"` + digest + `"`}, [2]string{"content-length", "9"}),
		registryExchange(8, "GET", githubNPM+"/@acme%2fweb", "Bearer <alpha token>", 200,
			`{"modified":"2026-12-24T00:00:00.000Z","time":{"1.0.0":"2026-12-23T00:00:00.000Z"},"versions":{"1.0.0":{"built":"2020-01-01T00:00:00Z","dist":{"shasum":"`+shasum+`"}}}}`),
	}}
	rec, err := Normalise(c, "x")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ origin, path, auth, location, body string }{
		{"", "/versions", "", "", `{"id":"{{id:1:num}}","name":"` + digest + `","url":"https://api.github.com/versions/{{id:1}}"}`},
		{"container", "/token?scope=x", "Basic {{credential}}", "", `{"token":"{{token}}"}`},
		{"container", "/v2/acme/web/blobs/" + digest, "Bearer {{token:2}}", "https://{{signed}}" + digest + "{{signed}}", `null`},
		{"container", "{{location:3}}", "", "", `{"created":"2020-01-01T00:00:00Z","id":7}`},
		{"container", "/v2/acme/web/blobs/uploads/", "", "/v2/acme/web/blobs/upload/{{upload:1}}?{{signed}}", `null`},
		{"container", "{{location:5}}&digest=" + digest, "", repo + "/blobs/" + digest, `null`},
		{"container", "/v2/acme/web/manifests/1", "", "", `null`},
		{"npm", "/@acme%2fweb", "Bearer {{credential}}", "", `{"modified":"{{time:2:iso-ms}}","time":{"1.0.0":"{{time:1:iso-ms}}"},"versions":{"1.0.0":{"built":"2020-01-01T00:00:00Z","dist":{"shasum":"` + shasum + `"}}}}`},
	} {
		s := rec.Steps[i]
		got := struct{ origin, path, auth, location, body string }{
			s.Origin, s.Request.Path, header(s.Request.Headers, "authorization"), header(s.Response.Headers, "location"), string(jsonOf(s.Response.Body)),
		}
		if got != want {
			t.Errorf("step %d\n got %+v\nwant %+v", s.N, got, want)
		}
	}
	for i, want := range map[int][3]string{3: {`{{etag:1:strong}}`, "", ""}, 6: {`"` + digest + `"`, "9", digest}} {
		hs := rec.Steps[i].Response.Headers
		if got := [3]string{header(hs, "etag"), header(hs, "content-length"), header(hs, "docker-content-digest")}; got != want {
			t.Errorf("step %d's headers %q, want %q", i+1, got, want)
		}
	}
}

// What can't be replayed, or might be a secret, is refused as it is recorded.
func TestNormaliseRegistryRefuses(t *testing.T) {
	t.Parallel()
	pushed := registryExchange(1, "PUT", githubContainer+"/v2/acme/web/manifests/1", "", 201, ``)
	pushed.Request.Body = json.RawMessage(`{"schemaVersion":2}`)
	for name, f := range map[string]CaptureFile{
		"a credential itself":         registryExchange(1, "GET", githubContainer+"/v2/", "Bearer hunter2", 200, `{}`),
		"another persona's":           registryExchange(1, "GET", githubContainer+"/v2/", "Bearer <bravo token>", 200, `{}`),
		"a token no exchange gave":    registryExchange(1, "GET", githubContainer+"/v2/", "Bearer <the token of 009>", 200, `{}`),
		"a host no registry led to":   registryExchange(1, "GET", "https://example.com/blob", "", 200, `{}`),
		"a manifest that was parsed":  pushed,
		"the marker of a placeholder": registryExchange(1, "GET", githubContainer+"/v2/", "", 200, `{"a":"{{id:1}}"}`),
	} {
		_, err := Normalise(&Capture{Name: "x", Files: []CaptureFile{f}}, "x")
		if !errors.Is(err, ErrCapture) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMatchRegistryPlaceholders(t *testing.T) {
	t.Parallel()
	digest, other := digestOf([]byte("a")), digestOf([]byte("b"))
	for _, tc := range []struct{ name, rec, twin, want string }{
		{"a ticket", `"https://{{signed}}` + digest + `{{signed}}"`, `"https://ghcr.io/_blobs/` + digest + `?ticket=x"`, ""},
		{"a ticket for other bytes", `"https://{{signed}}` + digest + `{{signed}}"`, `"https://ghcr.io/_blobs/` + other + `?ticket=x"`, "body value"},
		{"a session", `["{{upload:1}}","/uploads/{{upload:1}}"]`, `["a","/uploads/a"]`, ""},
		{"a session that changed", `["{{upload:1}}","/uploads/{{upload:1}}"]`, `["a","/uploads/b"]`, "body[1] value"},
		{"two sessions in one", `["{{upload:1}}","{{upload:2}}"]`, `["a","a"]`, "body[1] identity"},
		{"a token", `"{{token}}"`, `"any"`, ""},
		{"no token", `"{{token}}"`, `""`, "body format"},
	} {
		c := &comparison{b: newBinder(), stepAt: "step 001"}
		var rec, twin any
		if err := errors.Join(json.Unmarshal([]byte(tc.rec), &rec), json.Unmarshal([]byte(tc.twin), &twin)); err != nil {
			t.Fatal(err)
		}
		c.value("body", rec, twin)
		got := ""
		if len(c.divs) > 0 {
			got = c.divs[0].Where + " " + c.divs[0].Kind
		}
		if got != tc.want || len(c.divs) > 1 {
			t.Errorf("%s: %v, want %q", tc.name, c.divs, tc.want)
		}
	}
}

// The block counts a registry's requests by who made them, and holds the
// milestone back until each is recorded both ways.
func TestProtocolBlock(t *testing.T) {
	t.Parallel()
	block := func(calls []ProtocolCall) string {
		var b strings.Builder
		for _, r := range protocolResults(calls, nil) {
			r.write(func(f string, a ...any) { fmt.Fprintf(&b, f, a...) })
		}
		return b.String()
	}
	// The repository has no recording of a registry, so this is what it prints.
	if got := block(nil); strings.Count(got, " 0 recorded as a viewer who may, 0 of ") != 2 || strings.Contains(got, "not recorded:") {
		t.Errorf("the empty block:\n%s", got)
	}

	// Every request in scope is one the synthetic recording makes, so none is a
	// pattern that nothing matches. Its counts are only of this test.
	calls := protocolCalls(readSynthetic(t))
	for _, p := range protocolRequests() {
		if !slices.ContainsFunc(calls, func(c ProtocolCall) bool { return c.Origin == p.origin && c.ID == p.id && c.May }) {
			t.Errorf("no step is %s's %s", p.origin, p.id)
		}
	}
	for _, r := range protocolResults(calls, nil) {
		if r.recorded() || r.May != r.Requests || r.MayNot == 0 {
			t.Errorf("%+v: want each as a viewer who may, and only some as one who may not", r)
		}
	}

	m := MilestoneResult{Operations: 1, Implemented: 1, Scenarios: 1, Compared: 1, Recorded: map[string]int{Versions()[0]: 1, Versions()[1]: 1}}
	if !m.Met() {
		t.Fatal("without protocols: not met")
	}
	if m.Protocols = protocolResults(calls, nil); m.Met() {
		t.Error("met with a protocol's requests not recorded")
	}
	m.Protocols = []ProtocolResult{{Requests: 2, May: 2, Refusable: 1, MayNot: 1}}
	if !m.Met() {
		t.Error("not met with everything recorded")
	}
}

// A replayed registry write takes its act's place, as an API write does.
func TestRegistryWritesClaimTheirEvents(t *testing.T) {
	t.Parallel()
	got := slices.Sorted(maps.Keys(sent(readSynthetic(t), nil, nil)))
	if want := "container/push-manifest npm/publish npm/remove-dist-tag npm/set-dist-tag"; strings.Join(got, " ") != want {
		t.Errorf("writes %q, want %q", got, want)
	}
}
