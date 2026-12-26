package container_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/google/go-containerregistry/pkg/v1/validate"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgimage"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	saysNoBlob    = `{"errors":[{"code":"BLOB_UNKNOWN","message":"blob unknown to registry"}]}` + "\n"
	saysBadDigest = `{"errors":[{"code":"DIGEST_INVALID","message":"provided digest did not match uploaded content"}]}` + "\n"
)

// pushed is the package's last push under the tag, from the log.
func (f *registryOf) pushed(repository, tag string) pkgdomain.ContainerManifestPushed {
	f.t.Helper()
	var found pkgdomain.ContainerManifestPushed
	for _, e := range f.twin.EventsAfter(0) {
		if p, ok := e.Payload.(pkgdomain.ContainerManifestPushed); ok && p.Package == repository && p.Tag == tag {
			found = p
		}
	}
	if found.Package == "" {
		f.t.Fatalf("no push of %s:%s", repository, tag)
	}
	return found
}

func (f *registryOf) repository(repository string) name.Repository {
	f.t.Helper()
	repo, err := name.NewRepository(strings.TrimPrefix(f.srv.URL, "http://") + "/" + repository)
	if err != nil {
		f.t.Fatal(err)
	}
	return repo
}

// options are the real client's, with the GitHub token or with nothing for "".
func (f *registryOf) options(credential string) []remote.Option {
	f.t.Helper()
	var who authn.Authenticator = &authn.Basic{Username: "anyone", Password: credential}
	if credential == "" {
		who = authn.Anonymous
	}
	return []remote.Option{remote.WithContext(f.t.Context()), remote.WithAuth(who)}
}

// getWith sends a GET with one header more than its bearer.
func (f *registryOf) getWith(bearer, path, header string, values ...string) answer {
	f.t.Helper()
	return f.send(http.MethodGet, path, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header[header] = values
	})
}

var errDiffID = errors.New("a layer isn't its diff ID")

// wholeImage pulls all of an image whose layers are plain tars, as the story's
// are. validate reads a layer only as gzip, so it checks all but their bytes
// here; the client itself checks those against the digest as it reads them.
func wholeImage(image v1.Image) error {
	if err := validate.Image(image, validate.Fast); err != nil {
		return err //nolint:wrapcheck // a test's own
	}
	layers, err := image.Layers()
	if err != nil {
		return err //nolint:wrapcheck // a test's own
	}
	for _, l := range layers {
		want, err := l.DiffID()
		if err != nil {
			return err //nolint:wrapcheck // a test's own
		}
		r, err := l.Uncompressed()
		if err != nil {
			return err //nolint:wrapcheck // a test's own
		}
		got, _, err := v1.SHA256(r)
		if err := errors.Join(err, r.Close()); err != nil {
			return err
		}
		if got != want {
			return errDiffID
		}
	}
	return nil
}

// A gzip image, as docker pushes, passes the client's whole validation.
func TestGoContainerRegistryValidates(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	layer, err := pkgimage.Layer("bin/tool", "a tool\n")
	if err != nil {
		t.Fatal(err)
	}
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	if _, err := z.Write(layer); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(ocispec.Image{
		OS: "linux", Architecture: "amd64",
		RootFS: ocispec.RootFS{Type: "layers", DiffIDs: []digest.Digest{digest.FromBytes(layer)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, l := blob.NewRef(config), blob.NewRef(zipped.Bytes())
	m := ocispec.Manifest{
		MediaType: ocispec.MediaTypeImageManifest,
		Config:    pkgtest.Descriptor(ocispec.MediaTypeImageConfig, c),
		Layers:    []ocispec.Descriptor{pkgtest.Descriptor(ocispec.MediaTypeImageLayerGzip, l)},

		SchemaVersion: 2}
	image := pkgtest.Push(world.PackageSigner, "zipped", m.MediaType, m, c, l)
	f.do(world.Owner, image)
	f.do(world.Owner, pkgtest.Index(world.PackageSigner, "zipped-all", nil, image))
	index, err := remote.Index(f.repository(world.PackageSigner).Tag("zipped-all"), f.options("dana-packages")...)
	if err != nil {
		t.Fatal(err)
	}
	if err := validate.Index(index); err != nil {
		t.Error(err)
	}
}

// A real client pulls and checks every digest, as someone who may, and is refused
// as someone who may not.
func TestGoContainerRegistryPulls(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	for _, c := range []struct {
		what, credential, repository, tag string
		tags                              []string
	}{
		{"an owner, a private image", "owen-packages", world.PackageServer, "latest", []string{"1.0", "1.1", "latest", "nightly"}},
		{"a reader of the repository", "tom-packages", world.PackageServer, "1.0", []string{"1.0", "1.1", "latest", "nightly"}},
		{"a grant", "dana-packages", world.PackageSigner, "1.0", []string{"1.0"}},
		{"an App", appTok, world.PackageServer, "1.1", []string{"1.0", "1.1", "latest", "nightly"}},
		{"a user's own", "frank-packages", world.PackageShell, "latest", []string{"latest"}},
		{"nobody, a public one for their platform", "", world.PackageCLI, "latest", []string{"1.0", "latest"}},
	} {
		repo, with := f.repository(c.repository), f.options(c.credential)
		image, err := remote.Image(repo.Tag(c.tag), with...)
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
			continue
		}
		if err := wholeImage(image); err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
		if tags, err := remote.List(repo, with...); err != nil || !slices.Equal(tags, c.tags) {
			t.Errorf("%s lists %v, %v; want %v", c.what, tags, err, c.tags)
		}
		if tags, err := remote.List(repo, append(with, remote.WithPageSize(1))...); err != nil || !slices.Equal(tags, c.tags) {
			t.Errorf("%s lists %v, %v, in pages of one; want %v", c.what, tags, err, c.tags)
		}
	}

	for _, credential := range []string{"", "erin-packages", "alice-packages", world.Token(world.Owner)} {
		signer := f.repository(world.PackageSigner)
		_, pull := remote.Image(signer.Tag("1.0"), f.options(credential)...)
		_, list := remote.List(signer, f.options(credential)...)
		for _, err := range []error{pull, list} {
			var refused *transport.Error
			if !errors.As(err, &refused) || refused.StatusCode != http.StatusForbidden || len(refused.Errors) != 1 || refused.Errors[0].Code != transport.DeniedErrorCode {
				t.Errorf("%q on a private package: %v, want DENIED", credential, err)
			}
		}
	}
}

// Nobody pulls the public package's every platform, or the one they ask for.
func TestGoContainerRegistryPullsAnIndex(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	cli := f.repository(world.PackageCLI)
	index, err := remote.Index(cli.Tag("1.0"), f.options("")...)
	if err != nil {
		t.Fatal(err)
	}
	if err := validate.Index(index, validate.Fast); err != nil {
		t.Error(err)
	}
	arm, err := remote.Image(cli.Tag("1.0"), append(f.options(""), remote.WithPlatform(v1.Platform{OS: "linux", Architecture: "arm64"}))...)
	if err != nil {
		t.Fatal(err)
	}
	if err := wholeImage(arm); err != nil {
		t.Error(err)
	}
	if config, err := arm.ConfigFile(); err != nil || config.Architecture != "arm64" {
		t.Errorf("the arm64 image is %+v, %v", config, err)
	}

	// Referrers fall back to a tag, which there isn't.
	d := cli.Digest(f.pushed(world.PackageCLI, "1.0").Manifest.Digest.String())
	referring, err := remote.Referrers(d, f.options("")...)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := referring.IndexManifest(); err != nil || len(m.Manifests) != 0 {
		t.Errorf("referrers %+v, %v", m, err)
	}
}

func TestManifests(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	latest := f.pushed(world.PackageServer, "latest").Manifest
	bearer := f.signIn("owen-packages", scope(world.PackageServer, "pull"))
	at := "/v2/" + world.PackageServer + "/manifests/"
	for _, reference := range []string{"latest", latest.Digest.String()} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			a := f.with(bearer, method, at+reference)
			body := string(latest.Data)
			if method == http.MethodHead {
				body = ""
			}
			if a.status != http.StatusOK || a.body != body {
				t.Errorf("%s %s: %s", method, reference, a)
			}
			for h, want := range map[string]string{
				"Content-Type":          ocispec.MediaTypeImageManifest,
				"Content-Length":        strconv.FormatInt(latest.Size, 10),
				"Docker-Content-Digest": latest.Digest.String(),
				"Etag":                  `"` + latest.Digest.String() + `"`,
			} {
				if got := a.header.Get(h); got != want {
					t.Errorf("%s %s: %s is %q, want %q", method, reference, h, got, want)
				}
			}
			if got, ok := a.header["Accept-Ranges"]; ok {
				t.Errorf("%s %s: Accept-Ranges is %q", method, reference, got)
			}
			f.checkHeaders(method+" "+reference, a, false)
		}
	}
	held := func(r *http.Request) {
		r.Header = http.Header{"Authorization": {"Bearer " + bearer}, "Accept": {ocispec.MediaTypeImageManifest}, "If-None-Match": {`"` + latest.Digest.String() + `"`}}
	}
	if a := f.send(http.MethodGet, at+"latest", held); a.status != http.StatusNotModified || a.body != "" {
		t.Errorf("one the client has: %s", a)
	}

	other := f.pushed(world.PackageSigner, "1.0")
	for reference, want := range map[string]answer{
		"none":                               {status: 404, body: saysNoManifest},
		other.Manifest.Digest.String():       {status: 404, body: saysNoManifest}, // another package's
		latestLayer(f):                       {status: 404, body: saysNoManifest}, // a blob
		"sha256:00":                          {status: 400, body: saysBadDigest},
		"sha512:" + strings.Repeat("0", 128): {status: 501},
		"md5:" + strings.Repeat("0", 32):     {status: 501},
	} {
		if a := f.with(bearer, http.MethodGet, at+reference); a.status != want.status || want.body != "" && a.body != want.body {
			t.Errorf("%s: %s, want %d", reference, a, want.status)
		}
	}
}

// pushDockers pushes an image and a list of it, of Docker's types, under the tags
// docker and docker-list.
func (f *registryOf) pushDockers(repository string) {
	f.t.Helper()
	config, layer := blob.NewRef([]byte(`{"architecture":"amd64","os":"linux"}`)), blob.NewRef([]byte("docker's layer"))
	pushed := pkgtest.Push(repository, "docker", pkgdomain.DockerManifest, ocispec.Manifest{
		MediaType: pkgdomain.DockerManifest, Config: pkgtest.Descriptor(pkgdomain.DockerConfig, config),
		Layers:        []ocispec.Descriptor{pkgtest.Descriptor("application/vnd.docker.image.rootfs.diff.tar.gzip", layer)},
		SchemaVersion: 2,
	}, config, layer)
	f.do(world.Owner, pushed)
	f.do(world.Owner, pkgtest.Push(repository, "docker-list", pkgdomain.DockerManifestList, ocispec.Index{
		MediaType: pkgdomain.DockerManifestList, Manifests: []ocispec.Descriptor{pkgtest.Descriptor(pkgdomain.DockerManifest, pushed.Manifest)}, SchemaVersion: 2,
	}))
}

// What asking for a manifest gives: it, GitHub's 404, or the twin's own refusal.
const found, none, named = "found", "none", "named"

type acceptCase struct {
	accept []string
	want   string
}

// acceptCases are what each Accept gets of a manifest of the type is, where other is
// another manifest's type, and refused what an Accept of other types alone gets.
func acceptCases(is, other, refused string) []acceptCase {
	return []acceptCase{
		{[]string{is}, found},
		{[]string{other, is}, found},
		{[]string{other + ";q=0.5, " + is + ";q=0.9"}, found},
		{[]string{"*/*, " + is}, found},
		{[]string{"application/*", is}, found},
		{nil, refused},
		{[]string{""}, refused},
		{[]string{"*/*"}, refused},
		{[]string{other}, refused},
		{[]string{"*/*;q=0.8"}, refused},
		{[]string{"application/json;q=0.5", other + ";q=0.9"}, refused},
		{[]string{"application/*"}, named},
		{[]string{"text/*"}, named},
		{[]string{"*/*", "application/*;q=0.1"}, named},
		{[]string{"application/*;q"}, named},
		{[]string{"application/*+json"}, named},
		{[]string{"*/json"}, named},
		{[]string{"*"}, named},
		{[]string{"nonsense"}, named},
		{[]string{other, "nonsense/"}, named},
		{[]string{is + ";q=0.5;foo"}, named},
		{[]string{is + ";q=0.5;q=0.9"}, named},
		{[]string{is + ";q=0.5;foo", is}, found},
	}
}

// What an Accept gets of each type a manifest can have. GitHub's words are compared
// with its capture in the registry package (TestTheProbesAnswers).
func TestManifestsByAccept(t *testing.T) {
	t.Parallel()
	const (
		index, image = ocispec.MediaTypeImageIndex, ocispec.MediaTypeImageManifest
		dockerImage  = pkgdomain.DockerManifest
		dockerList   = pkgdomain.DockerManifestList
	)
	f := newRegistry(t)
	f.pushDockers(world.PackageSigner)
	for path, c := range map[string]struct{ is, says string }{
		"/v2/" + world.PackageCLI + "/manifests/1.0":            {index, "OCI index found, but Accept header does not support OCI indexes"},
		"/v2/" + world.PackageServer + "/manifests/latest":      {image, "OCI manifest found, but Accept header does not support OCI manifests"},
		"/v2/" + world.PackageSigner + "/manifests/docker":      {dockerImage, ""},
		"/v2/" + world.PackageSigner + "/manifests/docker-list": {dockerList, ""},
	} {
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/v2/"), "/manifests"+path[strings.LastIndex(path, "/"):])
		bearer := f.signIn("owen-packages", scope(name, "pull"))
		other := map[string]string{index: image, image: index, dockerImage: dockerList, dockerList: dockerImage}[c.is]
		refused := none
		if c.says == "" { // no capture has one of Docker's
			refused = named
		}
		for _, a := range acceptCases(c.is, other, refused) {
			want := map[string]answer{found: {status: 200}, none: {status: 404}, named: {status: 501}}[a.want]
			got := f.getWith(bearer, path, "Accept", a.accept...)
			if got.status != want.status || a.want == none && got.body != `{"errors":[{"code":"MANIFEST_UNKNOWN","message":"`+c.says+"\"}]}\n" ||
				a.want == named && !strings.Contains(got.body, "(K10)") {
				t.Errorf("%s, Accept %q: %s, want %d", path, a.accept, got, want.status)
			}
			head := f.send(http.MethodHead, path, func(r *http.Request) {
				r.Header.Set("Authorization", "Bearer "+bearer)
				r.Header["Accept"] = a.accept
			})
			head.body = got.body // it has none
			if head.String() != got.String() {
				t.Errorf("%s, Accept %q: a HEAD is %s, and a GET %s", path, a.accept, head, got)
			}
		}
		// What isn't there is said to be so, whatever is asked for.
		for _, accept := range [][]string{nil, {"application/*"}, {c.is}} {
			if got := f.getWith(bearer, path+"-not", "Accept", accept...); got.status != http.StatusNotFound || got.body != saysNoManifest {
				t.Errorf("%s-not, Accept %q: %s", path, accept, got)
			}
		}
	}
}

// The list of every repository is a 401 with no token, and with an anonymous one to
// pull. What another token gets isn't known, so it is refused by name.
func TestTheCatalog(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	const path = "/v2/_catalog"
	for what, a := range map[string]answer{
		"an owner's":                 f.with(f.signIn("owen-packages", scope(world.PackageCLI, "pull")), http.MethodGet, path),
		"an owner's, for nothing":    f.with(f.signIn("owen-packages"), http.MethodGet, path),
		"an App's":                   f.with(f.signIn(appTok, scope(world.PackageServer, "pull")), http.MethodGet, path),
		"nobody's, for nothing":      f.with(f.signIn(""), http.MethodGet, path),
		"one that nobody issued":     f.with("nonsense", http.MethodGet, path),
		"a GitHub token":             f.with("owen-packages", http.MethodGet, path),
		"a GitHub token, as Basic":   f.send(http.MethodGet, path, func(r *http.Request) { r.SetBasicAuth("owen", "owen-packages") }),
		"a HEAD, with no token":      f.send(http.MethodHead, path, nil),
		"a token for the catalog":    f.ask("owen-packages", "registry:catalog:*"),
		"nobody's, for the catalog":  f.ask("", "registry:catalog:*"),
		"a POST, which nothing says": f.send(http.MethodPost, path, nil),
	} {
		if a.status != http.StatusNotImplemented || a.body != "" && !strings.Contains(a.body, "not implemented by the twin") {
			t.Errorf("%s: %s", what, a)
		}
	}
	a := f.with(f.signIn("", scope(world.PackageCLI, "pull")), http.MethodGet, path+"?n=1")
	if a.status != http.StatusUnauthorized || a.header.Get("WWW-Authenticate") == "" {
		t.Errorf("nobody's, to pull: %s", a)
	}
	f.checkHeaders("nobody's, to pull", a, false)
	a = f.send(http.MethodGet, path, nil)
	if a.status != http.StatusUnauthorized || a.body != saysUnauthorized {
		t.Errorf("no token: %s", a)
	}
	f.checkHeaders("no token", a, true)
}

func latestLayer(f *registryOf) string {
	return f.pushed(world.PackageServer, "latest").Blobs()[1].Digest.String()
}

// noRedirect sends a request and doesn't follow its redirect.
func (f *registryOf) noRedirect(method, url, bearer string) answer {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, url, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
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
	f.dated(res)
	return answer{res.StatusCode, res.Header, string(body)}
}

func TestBlobs(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	layer := f.pushed(world.PackageServer, "latest").Blobs()[1]
	bearer := f.signIn("owen-packages", scope(world.PackageServer, "pull"))
	at := "/v2/" + world.PackageServer + "/blobs/"
	path := at + layer.Digest.String()

	a := f.noRedirect(http.MethodGet, f.srv.URL+path, bearer)
	location := a.header.Get("Location")
	if a.status != http.StatusTemporaryRedirect || a.body != "" || a.header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(location, f.srv.URL+"/_blobs/"+layer.Digest.String()+"?ticket=") {
		t.Fatalf("a blob is %s", a)
	}
	head := f.noRedirect(http.MethodHead, f.srv.URL+path, bearer)
	for what, a := range map[string]answer{
		"HEAD":                 head,
		"the redirect, HEAD":   f.noRedirect(http.MethodHead, location, ""),
		"the redirect, GET":    f.noRedirect(http.MethodGet, location, ""),
		"following it, signed": f.with(bearer, http.MethodGet, path),
	} {
		body := string(layer.Data)
		if strings.HasSuffix(what, "HEAD") {
			body = ""
		}
		if a.status != http.StatusOK || a.body != body || a.header.Get("Content-Length") != strconv.FormatInt(layer.Size, 10) ||
			a.header.Get("Docker-Content-Digest") != layer.Digest.String() || a.header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("%s: %s", what, a)
		}
		// Only where the redirect leads is there any part to ask for.
		ranges := "bytes"
		if what == "HEAD" {
			ranges = ""
		}
		if got := a.header.Get("Accept-Ranges"); got != ranges {
			t.Errorf("%s: Accept-Ranges is %q, want %q", what, got, ranges)
		}
	}
	part := f.send(http.MethodHead, path, func(r *http.Request) {
		r.Header = http.Header{"Authorization": {"Bearer " + bearer}, "Range": {"bytes=3-9"}}
	})
	if part.String() != head.String() {
		t.Errorf("a HEAD of a range: %s, want all of it, %s", part, head)
	}
	if a := f.getWith(bearer, path, "Range", "bytes=3-9"); a.status != http.StatusPartialContent || a.body != string(layer.Data[3:10]) ||
		a.header.Get("Content-Range") != "bytes 3-9/"+strconv.FormatInt(layer.Size, 10) {
		t.Errorf("a range: %s", a)
	}
	if a := f.getWith(bearer, path, "Range", "bytes=999999-"); a.status != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("a range past the end: %s", a)
	}
}

// By digest alone nothing is served, nor said: a package has to name it, and a
// ticket is one blob's.
func TestBlobsByDigestAlone(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	layer := latestLayer(f)
	bearer := f.signIn("owen-packages", scope(world.PackageServer, "pull"))
	at := "/v2/" + world.PackageServer + "/blobs/"
	location := f.noRedirect(http.MethodGet, f.srv.URL+at+layer, bearer).header.Get("Location")
	other := f.pushed(world.PackageSigner, "1.0").Blobs()[1].Digest.String()
	for reference, want := range map[string]answer{
		other: {status: 404, body: saysNoBlob},
		digest.FromString("nobody has it").String():                   {status: 404, body: saysNoBlob},
		f.pushed(world.PackageServer, "1.0").Manifest.Digest.String(): {status: 404, body: saysNoBlob}, // a manifest
		"sha256:00": {status: 400, body: saysBadDigest},
		"":          {status: 404, body: "404 page not found"},
	} {
		if a := f.with(bearer, http.MethodGet, at+reference); a.status != want.status || a.body != want.body || reference == "" && a.header.Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("the blob %q: %s, want %d", reference, a, want.status)
		}
	}
	_, ticket, _ := strings.Cut(location, "?")
	for what, path := range map[string]string{
		"no ticket":        "/_blobs/" + layer,
		"another's ticket": "/_blobs/" + other + "?" + ticket,
		"a made up ticket": "/_blobs/" + other + "?ticket=AAAA",
		"nothing's":        "/_blobs/",
		// Its bits to spare are changed, which would decode the same.
		"one altered at its end": "/_blobs/" + layer + "?" + ticket[:len(ticket)-1] + string(ticket[len(ticket)-1]+1),
		"one nobody stored":      "/_blobs/" + digest.FromString("nobody has it").String() + "?" + ticket,
	} {
		if a := f.with(bearer, http.MethodGet, path); a.status != http.StatusForbidden || a.body != saysDenied {
			t.Errorf("%s: %s", what, a)
		}
	}
	if a := f.noRedirect(http.MethodPut, location, ""); a.status != http.StatusNotImplemented {
		t.Errorf("a PUT of a ticket's: %s", a)
	}
}

func TestTags(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("owen-packages", scope(world.PackageServer, "pull"))
	path := "/v2/" + world.PackageServer + "/tags/list"
	body := func(tags string) string { return `{"name":"acme/depot/server","tags":[` + tags + "]}\n" }
	next := func(query string) string { return "<" + path + "?" + query + `>; rel="next"` }
	for _, c := range []struct{ query, tags, link string }{
		{"", `"1.0","1.1","latest","nightly"`, ""},
		{"?n=2", `"1.0","1.1"`, next("last=1.1&n=2")},
		{"?last=1.1&n=2", `"latest","nightly"`, ""},
		{"?last=1.1&n=1", `"latest"`, next("last=latest&n=1")},
		{"?last=1.05", `"1.1","latest","nightly"`, ""}, // which isn't a tag
		{"?last=nightly&n=2", ``, ""},
		{"?n=4", `"1.0","1.1","latest","nightly"`, ""},
		{"?n=0", ``, ""},
	} {
		a := f.with(bearer, http.MethodGet, path+c.query)
		if a.status != http.StatusOK || a.body != body(c.tags) || a.header.Get("Link") != c.link || a.header.Get("Content-Type") != "application/json" {
			t.Errorf("%s: %s, want %s and %q", c.query, a, c.tags, c.link)
		}
	}
	for _, n := range []string{"-1", "two"} {
		if a := f.with(bearer, http.MethodGet, path+"?n="+n); a.status != http.StatusBadRequest || !strings.Contains(a.body, "PAGINATION_NUMBER_INVALID") {
			t.Errorf("n=%s: %s", n, a)
		}
	}
}

// Whoever may make a package finds nothing there yet, on every path.
func TestLookingBeforeAPush(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope("acme/new", "push,pull"))
	for path, want := range map[string]string{
		"manifests/1.0":               saysNoManifest,
		"blobs/" + latestLayer(f):     saysNoBlob, // which another package names
		"tags/list":                   `{"errors":[{"code":"NAME_UNKNOWN","message":"repository name not known to registry"}]}` + "\n",
		"referrers/" + latestLayer(f): saysNoManifest,
	} {
		if a := f.with(bearer, http.MethodGet, "/v2/acme/new/"+path); a.status != http.StatusNotFound || a.body != want {
			t.Errorf("%s: %s", path, a)
		}
	}
	if a := f.with(bearer, http.MethodGet, "/v2/acme/new/blobs/uploads/7"); a.status != http.StatusNotFound || a.body != saysNoUpload {
		t.Errorf("an upload's offset: %s", a)
	}
}

// A pull that has begun ends well, though the package is deleted and the
// layer's file is taken away, which is more than a delete does. The layer is far
// more than the sockets hold, so the server is still in the middle of it.
func TestAPullOutlivesItsPackage(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	layer := bytes.Repeat([]byte("0123456789abcdef"), 2<<20) // 32 MiB
	d := digest.FromBytes(layer)
	if err := f.blobs.Put(d, int64(len(layer)), bytes.NewReader(layer)); err != nil {
		t.Fatal(err)
	}
	f.do(world.Owner, pkgtest.Image(world.PackageHandbook, "big", nil, layer))
	bearer := f.signIn("alice-packages", scope(world.PackageHandbook, "pull"))
	path := f.srv.URL + "/v2/" + world.PackageHandbook + "/blobs/" + d.String()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	got := make([]byte, 1000, len(layer))
	if _, err := io.ReadFull(res.Body, got); err != nil {
		t.Fatal(err)
	}
	ticketed := f.noRedirect(http.MethodGet, path, bearer).header.Get("Location")

	f.do(world.Owner, pkgdomain.PackageDeleted{Kind: pkgdomain.Container, Package: world.PackageHandbook})
	if a := f.noRedirect(http.MethodGet, path, bearer); a.status != http.StatusForbidden || a.body != saysDenied {
		t.Errorf("a pull that begins now: %s", a)
	}
	// A redirect given before is good still (K7).
	if a := f.noRedirect(http.MethodHead, ticketed, ""); a.status != http.StatusOK {
		t.Errorf("a ticket given before: %s", a)
	}
	if err := os.Remove(filepath.Join(f.dir, "sha256", d.Encoded()[:2], d.Encoded())); err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(res.Body)
	if err != nil || !bytes.Equal(append(got, rest...), layer) {
		t.Errorf("the pull ended with %d bytes more, %v", len(rest), err)
	}
}

// Pulling is no event, and the same seed gives the same tickets.
func TestPullsAreDeterministicAndNoEvent(t *testing.T) {
	t.Parallel()
	tickets := make([]string, 0, 2)
	for range 2 {
		f := newRegistry(t)
		before := f.twin.Status().Seq
		bearer := f.signIn("owen-packages", scope(world.PackageServer, "pull"))
		f.with(bearer, http.MethodGet, manifest(world.PackageServer))
		a := f.noRedirect(http.MethodGet, f.srv.URL+"/v2/"+world.PackageServer+"/blobs/"+latestLayer(f), bearer)
		tickets = append(tickets, strings.TrimPrefix(a.header.Get("Location"), f.srv.URL))
		if after := f.twin.Status().Seq; after != before {
			t.Errorf("%d events, and %d after a pull", before, after)
		}
	}
	if tickets[0] == "" || tickets[0] != tickets[1] {
		t.Errorf("tickets %v", tickets)
	}
}
