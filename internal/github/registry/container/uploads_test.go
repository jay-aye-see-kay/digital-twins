package container_test

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	fresh        = "acme/new" // which isn't there yet
	saysRange    = `{"errors":[{"code":"RANGE_INVALID","message":"invalid content range"}]}` + "\n"
	saysSize     = `{"errors":[{"code":"SIZE_INVALID","message":"provided length did not match content length"}]}` + "\n"
	notByTheTwin = "not implemented by the twin"
)

// put sends a request with a body, and a Content-Range unless it is "", to a path
// or to a Location.
func (f *registryOf) put(bearer, method, at, body, contentRange string) answer {
	f.t.Helper()
	return f.send(method, strings.TrimPrefix(at, f.srv.URL), func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+bearer)
		if body != "" { // whose length would be left out
			r.Body, r.ContentLength = io.NopCloser(strings.NewReader(body)), int64(len(body))
		}
		if contentRange != "" {
			r.Header.Set("Content-Range", contentRange)
		}
	})
}

// slowly PUTs a body whose first byte is read from it when the twin asks for it,
// having let the request in: that is what the client's 100 Continue waits for.
func (f *registryOf) slowly(bearer, at string, body io.Reader, length int64) (answer, error) {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), http.MethodPut, at, body)
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Expect", "100-continue")
	req.ContentLength = length
	client := http.Transport{ExpectContinueTimeout: time.Hour}
	defer client.CloseIdleConnections()
	res, err := client.RoundTrip(req)
	if err != nil {
		return answer{}, err //nolint:wrapcheck // a test's own
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	b, err := io.ReadAll(res.Body)
	return answer{res.StatusCode, res.Header, string(b)}, err //nolint:wrapcheck // a test's own
}

// begin begins an upload to the new package, and is where it goes on.
func (f *registryOf) begin(bearer string) string {
	f.t.Helper()
	a := f.with(bearer, http.MethodPost, "/v2/"+fresh+"/blobs/uploads/")
	at := a.header.Get("Location")
	if a.status != http.StatusAccepted || !strings.HasPrefix(at, f.srv.URL+"/v2/"+fresh+"/blobs/uploads/") {
		f.t.Fatalf("beginning an upload: %s", a)
	}
	return at
}

// upload uploads a blob to the new package with one POST and one PUT.
func (f *registryOf) upload(bearer, body string) {
	f.t.Helper()
	d := digest.FromString(body)
	if a := f.put(bearer, http.MethodPut, ending(f.begin(bearer), d), body, ""); a.status != http.StatusCreated {
		f.t.Fatalf("uploading %s: %s", d, a)
	}
}

func ending(at string, d digest.Digest) string { return at + "?digest=" + d.String() }

// kept are the digests of the blobs, and the sizes of the uploads in progress.
func (f *registryOf) kept() (stored []string, uploading []int64) {
	f.t.Helper()
	if err := f.twin.Blobs().Source(func(db projection.DB) error {
		for n := 0; ; n++ {
			var d sql.NullString
			var size int64
			if !db.Get(`SELECT digest, size FROM blobs ORDER BY id LIMIT 1 OFFSET ?`, []any{n}, &d, &size) {
				return nil
			}
			if d.Valid {
				stored = append(stored, d.String)
			} else {
				uploading = append(uploading, size)
			}
		}
	}); err != nil {
		f.t.Fatal(err)
	}
	return stored, uploading
}

// uploaded is what the one upload in progress has.
func (f *registryOf) uploaded() string {
	f.t.Helper()
	var data []byte
	if err := f.twin.Blobs().Source(func(db projection.DB) error {
		var id int64
		db.Get(`SELECT blob FROM registry_uploads`, nil, &id)
		r, err := blob.Uploaded(db, id)
		if err == nil {
			data, err = blob.In(db).Bytes(r)
		}
		return err //nolint:wrapcheck // for the test to see
	}); err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

// unchanged is a check that since it was made nothing was appended, no blob was
// stored, and no upload is left.
func (f *registryOf) unchanged() func(what string) {
	f.t.Helper()
	seq := f.twin.Status().Seq
	before, _ := f.kept()
	return func(what string) {
		f.t.Helper()
		after, uploading := f.kept()
		if now := f.twin.Status().Seq; now != seq || len(after) != len(before) || len(uploading) != 0 {
			f.t.Errorf("%s: %d events and %d blobs became %d and %d, with %d uploads", what, seq, len(before), now, len(after), len(uploading))
		}
	}
}

func TestUploadInPieces(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	seq := f.twin.Status().Seq
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	at := f.begin(bearer)
	d := digest.FromString("one two three")
	for _, c := range []struct {
		what, method, at, body, contentRange string
		status                               int
		offset                               string // the Range of the answer
		says                                 string
	}{
		{"its offset", http.MethodGet, at, "", "", 204, "0-0", ""},
		{"a chunk with no range", http.MethodPatch, at, "one ", "", 202, "0-3", ""},
		{"a chunk", http.MethodPatch, at, "two ", "4-7", 202, "0-7", ""},
		{"the chunk again", http.MethodPatch, at, "two ", "4-7", 416, "", saysRange},
		{"one too far on", http.MethodPatch, at, "three", "9-13", 416, "", saysRange},
		{"HTTP's kind of range", http.MethodPatch, at, "three", "bytes 8-12/13", 416, "", saysRange},
		{"a range that ends early", http.MethodPatch, at, "", "8-7", 416, "", saysRange},
		{"a range too long", http.MethodPatch, at, "three", "8-13", 400, "", saysSize},
		{"its offset, still", http.MethodHead, at, "", "", 204, "0-7", ""},
		{"an end with no digest", http.MethodPut, at, "", "", 400, "", saysBadDigest},
		{"an end with sha512", http.MethodPut, ending(at, digest.SHA512.FromString("one two three")), "", "", 501, "", ""},
		{"an end out of order", http.MethodPut, ending(at, d), "three", "7-11", 416, "", saysRange},
		{"the end", http.MethodPut, ending(at, d), "three", "8-12", 201, "", ""},
		{"its offset, afterwards", http.MethodGet, at, "", "", 404, "", saysNoUpload},
		{"a chunk, afterwards", http.MethodPatch, at, "four", "", 404, "", saysNoUpload},
		{"the end again", http.MethodPut, ending(at, d), "", "", 404, "", saysNoUpload},
		{"a cancel, afterwards", http.MethodDelete, at, "", "", 404, "", saysNoUpload},
		{"a POST on an upload", http.MethodPost, at, "", "", 501, "", ""},
	} {
		a := f.put(bearer, c.method, c.at, c.body, c.contentRange)
		if a.status != c.status || a.header.Get("Range") != c.offset || c.says != "" && a.body != c.says {
			t.Errorf("%s: %s, want %d, %q %s", c.what, a, c.status, c.offset, c.says)
		}
		if c.offset != "" && (a.header.Get("Location") != at || !strings.HasSuffix(at, "/"+a.header.Get("Docker-Upload-Uuid"))) {
			t.Errorf("%s: %s goes on at another place than %s", c.what, a, at)
		}
		if c.status == http.StatusCreated && (a.header.Get("Location") != f.srv.URL+"/v2/"+fresh+"/blobs/"+d.String() || a.header.Get("Docker-Content-Digest") != d.String()) {
			t.Errorf("%s: %s", c.what, a)
		}
	}
	// It is there for its package before a manifest names it, and for no other.
	path := "/blobs/" + d.String()
	if a := f.with(bearer, http.MethodHead, "/v2/"+fresh+path); a.status != http.StatusOK || a.header.Get("Content-Length") != "13" {
		t.Errorf("the blob: %s", a)
	}
	if a := f.with(bearer, http.MethodGet, "/v2/"+fresh+path); a.status != http.StatusOK || a.body != "one two three" {
		t.Errorf("the blob: %s", a)
	}
	other := f.signIn("alice-packages", scope("acme/other", "push,pull"))
	if a := f.with(other, http.MethodHead, "/v2/acme/other"+path); a.status != http.StatusNotFound {
		t.Errorf("the blob, in another package: %s", a)
	}
	if now := f.twin.Status().Seq; now != seq {
		t.Errorf("uploading appended %d events", now-seq)
	}
}

// What ends badly leaves nothing: no event, no blob and no part of one.
func TestUploadsThatFail(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	unchanged := f.unchanged()

	at := f.begin(bearer)
	f.put(bearer, http.MethodPatch, at, "some", "")
	if a := f.put(bearer, http.MethodPut, ending(at, digest.FromString("other")), "thing", ""); a.status != http.StatusBadRequest || a.body != saysBadDigest {
		t.Errorf("a wrong digest: %s", a)
	}
	unchanged("a wrong digest")
	if a := f.with(bearer, http.MethodGet, strings.TrimPrefix(at, f.srv.URL)); a.status != http.StatusNotFound {
		t.Errorf("after a wrong digest: %s", a)
	}

	for what, body := range map[string]string{"a body shorter than its range": "123", "a longer one": "123456"} {
		at = f.begin(bearer)
		a := f.send(http.MethodPatch, strings.TrimPrefix(at, f.srv.URL), func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+bearer)
			r.Header.Set("Content-Range", "0-4")
			r.Body, r.ContentLength = io.NopCloser(strings.NewReader(body)), -1 // its length isn't said
		})
		if a.status != http.StatusBadRequest || a.body != saysSize {
			t.Errorf("%s: %s", what, a)
		}
		unchanged(what)
	}

	at = f.begin(bearer)
	if a := f.put(bearer, http.MethodPatch, at, "", "0-10737418240"); a.status != http.StatusBadRequest {
		t.Errorf("a length and a range that differ: %s", a)
	}
	a := f.send(http.MethodPatch, strings.TrimPrefix(at, f.srv.URL), func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Content-Range", "0-10737418240")
		r.Body, r.ContentLength = io.NopCloser(strings.NewReader("1")), -1
	})
	if a.status != http.StatusNotImplemented || !strings.Contains(a.body, "(K12)") {
		t.Errorf("over 10 GB: %s", a)
	}
	unchanged("over 10 GB")

	at = f.begin(bearer)
	f.put(bearer, http.MethodPatch, at, "some", "")
	if a := f.with(bearer, http.MethodDelete, strings.TrimPrefix(at, f.srv.URL)); a.status != http.StatusNoContent {
		t.Errorf("a cancel: %s", a)
	}
	unchanged("a cancel")

	// An upload is its package's.
	at = f.begin(bearer)
	other := f.signIn("alice-packages", scope("acme/other", "push,pull"))
	if a := f.put(other, http.MethodPatch, strings.Replace(at, fresh, "acme/other", 1), "some", ""); a.status != http.StatusNotFound || a.body != saysNoUpload {
		t.Errorf("another package's upload: %s", a)
	}
}

// Whoever may no longer push, when all of it has come, has stored nothing.
func TestATokenRevokedOnTheWay(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	at := f.begin(bearer)
	body, client := io.Pipe()
	go func() {
		_, _ = io.WriteString(client, "some")
		f.do(orgdomain.HarnessActor, orgdomain.TokenRevoked{Token: "alice-packages"})
		_ = client.Close()
	}()
	a, err := f.slowly(bearer, ending(at, digest.FromString("some")), body, -1)
	if err != nil || a.status != http.StatusForbidden || a.body != saysInvalid {
		t.Errorf("%s, %v", a, err)
	}
	if stored, uploading := f.kept(); len(uploading) != 0 || strings.Contains(strings.Join(stored, " "), digest.FromString("some").Encoded()) {
		t.Errorf("it left %v %v", stored, uploading)
	}
}

var errCut = errors.New("cut off")

// An upload that is cut off stores nothing, and goes on from what had come.
func TestAnUploadCutOffGoesOn(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	before, _ := f.kept()
	at := f.begin(bearer)

	body, client := io.Pipe()
	go func() {
		_, _ = io.WriteString(client, "half ")
		_ = client.CloseWithError(errCut)
	}()
	if a, err := f.slowly(bearer, ending(at, digest.FromString("half and half")), body, 13); !errors.Is(err, errCut) {
		t.Fatalf("a request cut off: %s, %v", a, err)
	}
	// This waits for the twin to be done with that one.
	if offset := f.put(bearer, http.MethodGet, at, "", "").header.Get("Range"); offset != "0-4" {
		t.Fatalf("cut off at %q, want 0-4", offset)
	}
	if after, _ := f.kept(); len(after) != len(before) {
		t.Errorf("a blob was stored: %v", after)
	}
	if a := f.put(bearer, http.MethodPut, ending(at, digest.FromString("half and half")), "and half", "5-12"); a.status != http.StatusCreated {
		t.Errorf("going on: %s", a)
	}
}

// An upload that is half done, and the token it is made with, go on in a twin of the image.
func TestAnUploadGoesOnFromAnImage(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	at := f.begin(bearer)
	if a := f.put(bearer, http.MethodPatch, at, "half ", ""); a.status != http.StatusAccepted {
		t.Fatalf("a chunk: %s", a)
	}
	again := reloaded(t, f)
	for _, r := range []*registryOf{f, again} {
		path := strings.TrimPrefix(at, f.srv.URL)
		if offset := r.put(bearer, http.MethodGet, path, "", "").header.Get("Range"); offset != "0-4" {
			t.Errorf("it has %q, want 0-4", offset)
		}
		if a := r.put(bearer, http.MethodPut, ending(path, digest.FromString("half and half")), "and half", "5-12"); a.status != http.StatusCreated {
			t.Errorf("going on: %s", a)
		}
	}
	if a, b := strings.TrimPrefix(f.begin(bearer), f.srv.URL), strings.TrimPrefix(again.begin(bearer), again.srv.URL); a != b {
		t.Errorf("the next are %s and %s", a, b)
	}
}

// Requests at once on one upload take turns, so none of a body is in another's.
func TestAtOnceOnOneUpload(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	at := f.begin(bearer)
	const length = 200_000
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			if a := f.put(bearer, http.MethodPatch, at, strings.Repeat(strconv.Itoa(i), length), ""); a.status != http.StatusAccepted {
				t.Errorf("a chunk: %s", a)
			}
			if a := f.put(bearer, http.MethodGet, at, "", ""); a.status != http.StatusNoContent {
				t.Errorf("the offset: %s", a)
			}
		})
	}
	all.Wait()
	_, uploading := f.kept()
	if len(uploading) != 1 {
		t.Fatalf("uploads %v", uploading)
	}
	got := f.uploaded()
	if len(got) != 8*length {
		t.Fatalf("%d bytes, want %d", len(got), 8*length)
	}
	for i := 0; i < len(got); i += length {
		if got[i:i+length] != strings.Repeat(got[i:i+1], length) {
			t.Errorf("the bytes from %d are more than one request's", i)
		}
	}
}

func TestMounts(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	layerOf := func(repository string) string { return f.pushed(repository, "1.0").Blobs()[1].Digest.String() }
	server, signer := layerOf(world.PackageServer), layerOf(world.PackageSigner)
	both := f.signIn("alice-packages", scope(fresh, "push,pull"), scope(world.PackageServer, "pull"))
	one := f.signIn("alice-packages", scope(fresh, "push,pull"))
	for _, c := range []struct {
		what, bearer, query, blob string
		mounted                   bool
	}{
		{"from one they weren't signed in for", one, "mount=" + server + "&from=" + world.PackageServer, server, false},
		{"from one they can't see", both, "mount=" + signer + "&from=" + world.PackageSigner, signer, false},
		{"what that one doesn't have", both, "mount=" + signer + "&from=" + world.PackageServer, signer, false},
		{"from nowhere", both, "mount=" + server, server, false},
		{"not a digest", both, "mount=sha256:00&from=" + world.PackageServer, server, false},
		{"a POST with the digest and no mount", both, "digest=" + server, server, false},
		{"from one they can pull", both, "mount=" + server + "&from=" + world.PackageServer, server, true},
	} {
		a := f.with(c.bearer, http.MethodPost, "/v2/"+fresh+"/blobs/uploads/?"+c.query)
		status, there := http.StatusAccepted, http.StatusNotFound
		if c.mounted {
			status, there = http.StatusCreated, http.StatusOK
		}
		if a.status != status || c.mounted != (a.header.Get("Docker-Content-Digest") == c.blob) {
			t.Errorf("%s: %s, want %d", c.what, a, status)
		}
		if a := f.with(c.bearer, http.MethodHead, "/v2/"+fresh+"/blobs/"+c.blob); a.status != there {
			t.Errorf("%s: the blob is then %d, want %d", c.what, a.status, there)
		}
	}
}

// Who may only pull may do none of it, and is told so before anything is looked
// for. A delete is nobody's.
func TestWhoMayNotPush(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	unchanged := f.unchanged()
	puller := f.signIn("alice-packages", scope(world.PackageCLI, "pull"))
	owner := f.signIn("owen-packages", scope(world.PackageCLI, "pull,push"))
	at := "/v2/" + world.PackageCLI
	for _, c := range []struct {
		method, path string
		owner        int
	}{
		{http.MethodPost, "/blobs/uploads/", 202},
		{http.MethodGet, "/blobs/uploads/7", 404},
		{http.MethodPatch, "/blobs/uploads/7", 404},
		{http.MethodPut, "/blobs/uploads/7", 404},
		{http.MethodDelete, "/blobs/uploads/7", 404},
		{http.MethodPut, "/manifests/2.0", 501}, // a manifest with no type
		{http.MethodDelete, "/manifests/1.0", 405},
		{http.MethodDelete, "/manifests/" + latestLayer(f), 405},
		{http.MethodDelete, "/blobs/" + latestLayer(f), 405},
	} {
		if a := f.with(puller, c.method, at+c.path); a.status != http.StatusForbidden || a.body != saysDenied {
			t.Errorf("who may pull: %s %s: %s", c.method, c.path, a)
		}
		a := f.with(owner, c.method, at+c.path)
		if a.status == http.StatusAccepted {
			f.with(owner, http.MethodDelete, strings.TrimPrefix(a.header.Get("Location"), f.srv.URL))
		}
		if a.status != c.owner {
			t.Errorf("who may push: %s %s: %s, want %d", c.method, c.path, a, c.owner)
		}
	}
	unchanged("refusals")
}

// The names of uploads are the seed's.
func TestUploadsAreDeterministic(t *testing.T) {
	t.Parallel()
	var names [2][2]string
	for i := range names {
		f := newRegistry(t)
		bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
		for j := range names[i] {
			names[i][j] = strings.TrimPrefix(f.begin(bearer), f.srv.URL)
		}
	}
	if names[0] != names[1] || names[0][0] == names[0][1] {
		t.Errorf("uploads %v", names)
	}
}

// TestLargeLayer pushes and pulls an image of one large layer (blobtest.LargeSize),
// and bounds what is in memory at once on the way, of the twin and the client
// together.
//
// It isn't parallel: a test beside it would be measured too.
func TestLargeLayer(t *testing.T) { //nolint:paralleltest // it measures the process
	const bound = 32 << 20
	size := blobtest.LargeSize(t)
	layer := blobtest.PatternDigest(t, size)
	f := newRegistry(t)
	bearer := f.signIn("alice-packages", scope(fresh, "push,pull"))
	in, out := blobtest.NewPattern(size), blobtest.NewPattern(size)
	stream := func(method, path string, body io.Reader) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		if body != nil {
			req.ContentLength = size
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	peak := blobtest.Peak(func() {
		at := f.begin(bearer)
		res := stream(http.MethodPatch, at, in)
		if err := res.Body.Close(); err != nil || res.StatusCode != http.StatusAccepted || res.Header.Get("Range") != "0-"+strconv.FormatInt(size-1, 10) {
			t.Fatalf("the layer: %d %v, %v", res.StatusCode, res.Header, err)
		}
		if a := f.put(bearer, http.MethodPut, ending(at, layer), "", ""); a.status != http.StatusCreated {
			t.Fatalf("its end: %s", a)
		}
		f.upload(bearer, "{}")
		image := imageOf(ocispec.MediaTypeEmptyJSON, blob.NewRef([]byte("{}")), blob.Ref{Digest: layer, Size: size})
		if a := f.putManifest(bearer, fresh, "1", image); a.status != http.StatusCreated {
			t.Fatalf("its manifest: %s", a)
		}
		res = stream(http.MethodGet, f.srv.URL+"/v2/"+fresh+"/blobs/"+layer.String(), nil)
		if n, err := io.Copy(out, res.Body); errors.Join(err, res.Body.Close()) != nil || n != size {
			t.Fatalf("got %d bytes of %d, %v", n, size, err)
		}

	})
	t.Logf("%d MiB pushed and pulled, %d KiB in memory at once", size>>20, peak>>10)
	if peak > bound {
		t.Errorf("%d bytes in memory at once for a layer of %d, want %d at most", peak, size, bound)
	}
}

// imageOf is a manifest of an image with the config, of the type, and layers.
func imageOf(configType string, config blob.Ref, layers ...blob.Ref) ocispec.Manifest {
	m := ocispec.Manifest{MediaType: ocispec.MediaTypeImageManifest, Config: pkgtest.Descriptor(configType, config), Layers: []ocispec.Descriptor{},
		SchemaVersion: 2}
	for _, l := range layers {
		m.Layers = append(m.Layers, pkgtest.Descriptor(ocispec.MediaTypeImageLayer, l))
	}
	return m
}
