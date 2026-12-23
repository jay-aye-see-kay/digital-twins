package container_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/google/go-containerregistry/pkg/v1/validate"
	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// script scripts a fault rule on the container registry.
func (f *registryOf) script(rule faultdomain.Rule) {
	f.t.Helper()
	rule.Registry = faultdomain.RegistryContainer
	f.do(orgdomain.HarnessActor, faultdomain.FaultScripted{Rule: rule})
}

// allFired is a check that every rule in force faulted something.
func (f *registryOf) allFired(what string) {
	f.t.Helper()
	rules, err := f.twin.Faults(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	for _, r := range rules {
		if r.Fired == 0 {
			f.t.Errorf("%s: %s of %s matched %d and faulted none", what, r.Effect, r.Path, r.Matched)
		}
	}
}

// impatient are the client's options as Alice, with its own retries, but for the real time
// it would wait between them.
func (f *registryOf) impatient() []remote.Option {
	f.t.Helper()
	return append(f.options("alice-packages"), remote.WithRetryBackoff(remote.Backoff{Steps: 3}))
}

const toolRepository = "acme/team/tool"

// pushTool pushes an image of two gzip layers with the options.
func (f *registryOf) pushTool(options []remote.Option) (name.Tag, v1.Image, error) {
	f.t.Helper()
	tag := f.repository(toolRepository).Tag("1.0")
	image := gzipped(f.t, v1.Platform{OS: "linux", Architecture: "amd64"}, noise(1, 200_000), noise(2, 100_000))
	return tag, image, remote.Write(tag, image, options...) //nolint:wrapcheck // a test's own
}

// pullWhole pulls an image and has the client validate all of it.
func pullWhole(tag name.Tag, options []remote.Option) error {
	image, err := remote.Image(tag, options...)
	if err != nil {
		return err //nolint:wrapcheck // a test's own
	}
	return validate.Image(image) //nolint:wrapcheck // a test's own
}

// firstLayer is an image's, by digest and compressed size.
func firstLayer(t *testing.T, image v1.Image) (v1.Hash, int64) {
	t.Helper()
	layers, err := image.Layers()
	if err != nil {
		t.Fatal(err)
	}
	d, err := layers[0].Digest()
	if err != nil {
		t.Fatal(err)
	}
	size, err := layers[0].Size()
	if err != nil {
		t.Fatal(err)
	}
	return d, size
}

// The client's own retry gets an image through failures at each step of a pull
// and of a push. One that doesn't end is the client's error, until it does.
func TestGoContainerRegistryRetries(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	once := 1
	fail := func(method, path string, e faultdomain.Effect) {
		f.script(faultdomain.Rule{Method: method, Path: path, Times: &once, Effect: e})
	}
	fail(http.MethodHead, "/v2/acme/team/tool/blobs/*", faultdomain.ServiceUnavailable)
	fail(http.MethodPost, "/v2/acme/team/tool/blobs/uploads", faultdomain.BadGateway)
	fail(http.MethodPatch, "/v2/acme/team/tool/blobs/uploads/*", faultdomain.TooManyRequests)
	fail(http.MethodPut, "/v2/acme/team/tool/manifests/*", faultdomain.ServiceUnavailable)
	// One upload at a time, so that a layer meets no more failures than it retries.
	tag, _, err := f.pushTool(append(f.impatient(), remote.WithJobs(1), remote.WithRetryBackoff(remote.Backoff{Steps: 5})))
	if err != nil {
		t.Fatal(err)
	}
	f.allFired("the push")

	fail("", "/token", faultdomain.BadGateway)
	fail(http.MethodGet, "/v2/acme/team/tool/manifests/*", faultdomain.ServiceUnavailable)
	fail(http.MethodGet, "/v2/acme/team/tool/blobs/*", faultdomain.TooManyRequests)
	fail(http.MethodGet, "/_blobs/*", faultdomain.ServiceUnavailable)
	if err := pullWhole(tag, f.impatient()); err != nil {
		t.Error(err)
	}
	f.allFired("the pull")

	f.script(faultdomain.Rule{Path: "/v2/**", Effect: faultdomain.BadGateway})
	var failed *transport.Error
	if err := pullWhole(tag, f.impatient()); !errors.As(err, &failed) || failed.StatusCode != http.StatusBadGateway {
		t.Errorf("while all of it fails: %v", err)
	}
	f.do(orgdomain.HarnessActor, faultdomain.FaultsCleared{})
	if err := pullWhole(tag, f.impatient()); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}

// A layer cut off half way fails its pull, and the next one is whole.
func TestGoContainerRegistryPullCutOff(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	as := f.impatient()
	tag, image, err := f.pushTool(as)
	if err != nil {
		t.Fatal(err)
	}
	d, size := firstLayer(t, image)
	once, half := 1, size/2
	f.script(faultdomain.Rule{Method: http.MethodGet, Path: "/_blobs/" + d.String(), Times: &once, Effect: faultdomain.CutOff, Bytes: &half})

	pulled, err := remote.Image(tag, as...)
	if err != nil {
		t.Fatal(err)
	}
	layer, err := pulled.LayerByDigest(d)
	if err != nil {
		t.Fatal(err)
	}
	body, err := layer.Compressed()
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close() //nolint:errcheck // a test's response body
	if got, err := io.ReadAll(body); int64(len(got)) != half || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("the layer cut off is %d bytes of %d, %v", len(got), size, err)
	}
	f.allFired("the pull")
	if err := pullWhole(tag, as); err != nil {
		t.Errorf("the next pull: %v", err)
	}
}

// A push whose blob and manifest are each cut off is whole in the end: this
// client begins the blob again, in another upload.
func TestGoContainerRegistryPushCutOff(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	once, some := 1, int64(100) // less than any blob of it
	f.script(faultdomain.Rule{Method: http.MethodPatch, Path: "/v2/acme/team/tool/blobs/uploads/*", Times: &once, Effect: faultdomain.CutOff, Bytes: &some})
	f.script(faultdomain.Rule{Method: http.MethodPut, Path: "/v2/acme/team/tool/manifests/*", Times: &once, Effect: faultdomain.CutOff, Bytes: new(int64)})
	before := f.twin.Status().Seq
	tag, image, err := f.pushTool(f.impatient())
	if err != nil {
		t.Fatal(err)
	}
	f.allFired("the push")
	if n := f.twin.Status().Seq - before; n != 1 {
		t.Errorf("%d events for one image", n)
	}
	want, err := image.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := remote.Head(tag, f.impatient()...); err != nil || got.Digest != want {
		t.Errorf("%v, %v, want %s", got, err, want)
	}
	if err := pullWhole(tag, f.impatient()); err != nil {
		t.Error(err)
	}
	// What came of the blob cut off is kept, for a client that would go on.
	if _, uploading := f.kept(); len(uploading) != 1 || len(readFile(t, uploading[0])) != int(some) {
		t.Errorf("uploads left: %v", uploading)
	}
}

// A client that asks for the offset goes on from where a rule cut it off.
func TestAnUploadARuleCutsOffGoesOn(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	at, d := f.begin(bearer), digest.FromString("half and half")
	once, five := 1, int64(5)
	f.script(faultdomain.Rule{Method: http.MethodPut, Path: "/v2/acme/new/blobs/uploads/*", Times: &once, Effect: faultdomain.CutOff, Bytes: &five})
	if a, err := f.slowly(bearer, ending(at, d), strings.NewReader("half and half"), 13); err == nil {
		t.Fatalf("a request cut off is answered: %s", a)
	}
	if offset := f.put(bearer, http.MethodGet, at, "", "").header.Get("Range"); offset != "0-4" {
		t.Fatalf("cut off at %q, want 0-4", offset)
	}
	if a := f.put(bearer, http.MethodPut, ending(at, d), "and half", "5-12"); a.status != http.StatusCreated {
		t.Errorf("going on: %s", a)
	}
	if a := f.with(bearer, http.MethodGet, "/v2/"+fresh+"/blobs/"+d.String()); a.body != "half and half" {
		t.Errorf("the blob: %s", a)
	}
}
