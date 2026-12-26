package container_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/google/go-containerregistry/pkg/v1/validate"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgimage"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	saysNotThere = `{"errors":[{"code":"MANIFEST_BLOB_UNKNOWN","message":"blob unknown to registry"}]}` + "\n"
	saysBadImage = `{"errors":[{"code":"MANIFEST_INVALID","message":"manifest invalid"}]}` + "\n"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: a file of the test's own directory
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// noise is a file that gzip makes no smaller.
func noise(seed uint64, size int) string {
	r, b := rng.New(seed), make([]byte, size)
	for i := range b {
		b[i] = byte(r.IntN(256)) //nolint:gosec // G115: it fits
	}
	return string(b)
}

// gzipped is an image as docker builds one, a gzip layer for each file.
func gzipped(t *testing.T, platform v1.Platform, files ...string) v1.Image {
	t.Helper()
	image := mutate.MediaType(empty.Image, types.OCIManifestSchema1)
	image = mutate.ConfigMediaType(image, types.OCIConfigJSON)
	image, err := mutate.ConfigFile(image, &v1.ConfigFile{OS: platform.OS, Architecture: platform.Architecture, RootFS: v1.RootFS{Type: "layers"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		tar, err := pkgimage.Layer("bin/tool", file)
		if err != nil {
			t.Fatal(err)
		}
		layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(tar)), nil }, tarball.WithMediaType(types.OCILayer))
		if err != nil {
			t.Fatal(err)
		}
		if image, err = mutate.AppendLayers(image, layer); err != nil {
			t.Fatal(err)
		}
	}
	return image
}

// multi is an index of the images, by platform.
func multi(t *testing.T) v1.ImageIndex {
	t.Helper()
	index := mutate.IndexMediaType(empty.Index, types.OCIImageIndex)
	shared := noise(1, 300_000) // a layer they all have
	for i, arch := range []string{"amd64", "arm64", "riscv64"} {
		p := v1.Platform{OS: "linux", Architecture: arch}
		index = mutate.AppendManifests(index, mutate.IndexAddendum{
			Add: gzipped(t, p, shared, noise(uint64(i+2), 100_000), "for "+arch), Platform: &p,
		})
	}
	return index
}

// samePulled is whether what is under the reference is the index, to the byte,
// with every blob of it whole.
func samePulled(t *testing.T, ref name.Reference, want v1.ImageIndex, options []remote.Option) {
	t.Helper()
	got, err := remote.Index(ref, options...)
	if err != nil {
		t.Fatal(err)
	}
	wanted, err := want.RawManifest()
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := got.RawManifest(); err != nil || !bytes.Equal(raw, wanted) {
		t.Errorf("%s is %s, %v, want %s", ref, raw, err, wanted)
	}
	if err := validate.Index(got); err != nil {
		t.Errorf("%s: %v", ref, err)
	}
}

// mounts counts the mounts a client is given.
type mounts struct{ made atomic.Int64 }

func (m *mounts) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && r.URL.Query().Has("mount") && res.StatusCode == http.StatusCreated {
		m.made.Add(1)
	}
	return res, err //nolint:wrapcheck // a test's own
}

// saved is the log.
func saved(t *testing.T, tw *twin.Twin) []byte {
	t.Helper()
	var log bytes.Buffer
	if err := tw.Save(&log); err != nil {
		t.Fatal(err)
	}
	return log.Bytes()
}

// A real client pushes an index and an image, uploading in parallel, to a name
// that isn't there, as a member who may make it. What it pulls is what it pushed,
// and so it is from a twin that loads the log, with a copy of the blobs.
func TestGoContainerRegistryPushes(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	repo, as := f.repository("acme/team/tool"), f.options("alice-packages")
	parallel := append(as, remote.WithJobs(8)) //nolint:gocritic // another list
	index := multi(t)
	before := f.twin.Status().Seq
	if err := remote.WriteIndex(repo.Tag("1.0"), index, parallel...); err != nil {
		t.Fatal(err)
	}
	if n := f.twin.Status().Seq - before; n != 4 {
		t.Errorf("%d events for an index of three images, want 4", n)
	}
	samePulled(t, repo.Tag("1.0"), index, as)

	image := gzipped(t, v1.Platform{OS: "linux", Architecture: "amd64"}, noise(9, 200_000))
	if err := remote.Write(repo.Tag("image"), image, parallel...); err != nil {
		t.Fatal(err)
	}
	got, err := remote.Image(repo.Tag("image"), as...)
	if err != nil {
		t.Fatal(err)
	}
	if err := validate.Image(got); err != nil {
		t.Error(err)
	}
	// From there to another package, whose config and layer are mounted.
	var asked mounts
	if err := remote.Write(f.repository("acme/team/copy").Tag("1"), got, append(parallel, remote.WithTransport(&asked))...); err != nil {
		t.Fatal(err)
	}
	if n := asked.made.Load(); n != 2 {
		t.Errorf("%d blobs mounted, want 2", n)
	}
	if _, uploading := f.kept(); len(uploading) != 0 {
		t.Errorf("uploads are left: %v", uploading)
	}

	again := reloaded(t, f)
	samePulled(t, again.repository("acme/team/tool").Tag("1.0"), index, again.options("alice-packages"))
	if copied, err := remote.Image(again.repository("acme/team/copy").Tag("1"), again.options("alice-packages")...); err != nil {
		t.Error(err)
	} else if err := validate.Image(copied); err != nil {
		t.Error(err)
	}
}

// reloaded is another twin with the same log and a copy of the blobs.
func reloaded(t *testing.T, f *registryOf) *registryOf {
	t.Helper()
	log := saved(t, f.twin)
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(f.dir)); err != nil {
		t.Fatal(err)
	}
	store, err := blob.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(log), Blobs: store})
	if err != nil {
		t.Fatal(err)
	}
	again := &registryOf{t: t, twin: tw, blobs: store, dir: dir, srv: httptest.NewServer(container.New(tw, ""))}
	t.Cleanup(func() {
		again.srv.Close()
		if err := errors.Join(tw.Close(), store.Close()); err != nil {
			t.Error(err)
		}
	})
	if !bytes.Equal(saved(t, tw), log) {
		t.Error("the log isn't the same once loaded")
	}
	return again
}

// Who may not make a package, or write to one, pushes nothing.
func TestGoContainerRegistryIsRefused(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	unchanged := f.unchanged()
	image := gzipped(t, v1.Platform{OS: "linux", Architecture: "amd64"}, "a tool")
	for _, c := range []struct{ what, credential, repository string }{
		{"nobody", "", fresh},
		{"no member", "erin-packages", fresh},
		{"a member, to another user", "alice-packages", "frank/new"},
		{"a member, to one they can't see", "alice-packages", world.PackageSigner},
		{"a member, to one they can read", "alice-packages", world.PackageHandbook},
		{"a reader of the repository", "tom-packages", world.PackageServer},
		{"a token without the scope", world.Token(world.Owner), fresh},
	} {
		err := remote.Write(f.repository(c.repository).Tag("9"), image, f.options(c.credential)...)
		var refused *transport.Error
		if !errors.As(err, &refused) || refused.StatusCode != http.StatusForbidden || len(refused.Errors) != 1 || refused.Errors[0].Code != transport.DeniedErrorCode {
			t.Errorf("%s: %v, want DENIED", c.what, err)
		}
	}
	unchanged("refused pushes")
}

// putManifest pushes a document as the type it says it is.
func (f *registryOf) putManifest(bearer, repository, reference string, m ocispec.Manifest) answer {
	f.t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.putBytes(bearer, repository, reference, m.MediaType, data)
}

func (f *registryOf) putBytes(bearer, repository, reference, mediaType string, data []byte) answer {
	f.t.Helper()
	return f.send(http.MethodPut, "/v2/"+repository+"/manifests/"+reference, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+bearer)
		if mediaType != "" {
			r.Header.Set("Content-Type", mediaType)
		}
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
	})
}

// changed is a manifest of an image of {} and "a layer", after a change.
func changed(t *testing.T, change func(m *ocispec.Manifest)) string {
	t.Helper()
	m := imageOf(ocispec.MediaTypeImageConfig, blob.NewRef([]byte("{}")), blob.NewRef([]byte("a layer")))
	change(&m)
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func nothing(*ocispec.Manifest) {}

// longer makes a manifest too large for its event, so it is a file of the store's.
func longer(m *ocispec.Manifest) {
	m.Annotations = map[string]string{"long": strings.Repeat("x", blob.InlineMax)}
}

// A manifest that is refused appends nothing and is stored nowhere.
func TestManifestsRefused(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	with := func(change func(m *ocispec.Manifest)) string { return changed(t, change) }
	good, oci := with(nothing), ocispec.MediaTypeImageManifest
	if a := f.putBytes(bearer, fresh, "1", oci, []byte(good)); a.status != http.StatusBadRequest || a.body != saysNotThere {
		t.Errorf("a manifest before its blobs: %s", a)
	}
	f.upload(bearer, "{}")
	f.upload(bearer, "a layer")
	labelled := blob.NewRef([]byte(`{"config":{"Labels":{"org.opencontainers.image.source":"https://github.com/frank/dotfiles"}}}`))
	f.upload(bearer, string(labelled.Data))

	d := digest.FromString(good).String()
	otherLayer := f.pushed(world.PackageServer, "1.0").Blobs()[1]

	unchanged := f.unchanged()
	for _, c := range []struct {
		what, reference, mediaType, body string
		status                           int
		says                             string // all of the body, or for a 501 some of it
	}{
		{"another digest", digest.FromString("other").String(), oci, good, 400, saysBadDigest},
		{"a malformed digest", "sha256:00", oci, good, 400, saysBadDigest},
		{"sha512", digest.SHA512.FromString(good).String(), oci, good, 501, "sha256"},
		{"a tag beside the digest", d + "?tag=1", oci, good, 501, "?tag="},
		{"not a tag", ".hidden", oci, good, 404, "404 page not found"},
		{"no type", "1", "", good, 501, "a manifest of type"},
		{"schema 1", "1", "application/vnd.docker.distribution.manifest.v1+prettyjws", good, 501, "a manifest of type"},
		{"another type than it says", "1", pkgdomain.DockerManifest, good, 400, saysBadImage},
		{"not JSON", "1", oci, "{", 400, saysBadImage},
		{"nothing", "1", oci, "", 400, saysBadImage},
		{"over 4 MiB", "1", oci, good + strings.Repeat(" ", pkgdomain.MaxDocument), 501, "a manifest over"},
		{"a layer that isn't there", "1", oci, with(func(m *ocispec.Manifest) { m.Layers[0].Digest = digest.FromString("no") }), 400, saysNotThere},
		{"another package's layer", "1", oci, with(func(m *ocispec.Manifest) { m.Layers[0].Digest, m.Layers[0].Size = otherLayer.Digest, otherLayer.Size }), 400, saysNotThere},
		{"a layer of another size", "1", oci, with(func(m *ocispec.Manifest) { m.Layers[0].Size++ }), 400, saysBadImage},
		{"a foreign layer", "1", oci, with(func(m *ocispec.Manifest) { m.Layers[0].URLs = []string{"https://example.com"} }), 501, "foreign"},
		{"a long one, of another size", "1", oci, strings.Replace(with(longer), `"size":7`, `"size":8`, 1), 400, saysBadImage},
		{"another's repository as its source", "1", oci, with(func(m *ocispec.Manifest) { m.Config.Digest, m.Config.Size = labelled.Digest, labelled.Size }), 501, "K1"},
		{"an index of what isn't there", "1", ocispec.MediaTypeImageIndex, `{"schemaVersion":2,"manifests":[{"digest":"` + d + `","size":1}]}`, 400, saysNotThere},
	} {
		a := f.putBytes(bearer, fresh, c.reference, c.mediaType, []byte(c.body))
		if a.status != c.status || a.body != c.says && (c.status != http.StatusNotImplemented || !strings.Contains(a.body, notByTheTwin) || !strings.Contains(a.body, c.says)) {
			t.Errorf("%s: %s, want %d %s", c.what, a, c.status, c.says)
		}
		unchanged(c.what)
	}
}

func TestManifestsPushed(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	f.upload(bearer, "{}")
	f.upload(bearer, "a layer")
	good, oci := changed(t, nothing), ocispec.MediaTypeImageManifest
	d := digest.FromString(good).String()
	for _, c := range []struct{ what, reference, mediaType, body string }{
		{"by digest", d, oci, good},
		{"by tag", "1", oci + "; charset=utf-8", good},
		{"the same again", "1", oci, good},
		{"a long one", "long", oci, changed(t, longer)},
	} {
		seq := f.twin.Status().Seq
		a := f.putBytes(bearer, fresh, c.reference, c.mediaType, []byte(c.body))
		pushed := digest.FromString(c.body).String()
		if a.status != http.StatusCreated || a.body != "" || a.header.Get("Docker-Content-Digest") != pushed ||
			a.header.Get("Location") != f.srv.URL+"/v2/"+fresh+"/manifests/"+pushed {
			t.Errorf("%s: %s", c.what, a)
		}
		if now := f.twin.Status().Seq; now != seq+1 {
			t.Errorf("%s: %d events", c.what, now-seq)
		}
		if a := f.with(bearer, http.MethodGet, "/v2/"+fresh+"/manifests/"+c.reference); a.status != http.StatusOK || a.body != c.body {
			t.Errorf("%s, pulled: %d, %d bytes", c.what, a.status, len(a.body))
		}
	}
	if a := f.with(bearer, http.MethodHead, "/v2/"+fresh+"/blobs/"+digest.FromString("a layer").String()); a.status != http.StatusOK {
		t.Errorf("a layer, once it is named: %s", a)
	}
}
