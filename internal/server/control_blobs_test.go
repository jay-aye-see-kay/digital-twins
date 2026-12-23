package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// newBlobFixture is a twin with a blob store, which is in dir.
func newBlobFixture(t *testing.T) (f *fixture, dir string) {
	t.Helper()
	dir = t.TempDir()
	f, err := loadBlobFixture(t, dir, seed)
	if err != nil {
		t.Fatal(err)
	}
	return f, dir
}

// loadBlobFixture is a twin of a saved world, with its blobs in dir, or why the
// world can't be loaded.
func loadBlobFixture(t *testing.T, dir, events string) (*fixture, error) {
	t.Helper()
	store, err := blob.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(events), Blobs: store})
	if err != nil {
		return nil, errors.Join(err, store.Close())
	}
	h, err := New(tw)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		if err := errors.Join(tw.Close(), store.Close()); err != nil {
			t.Error(err)
		}
	})
	return &fixture{t: t, twin: tw, srv: srv}, nil
}

// pushLine is a push as a line for /_twin/events, dated at, or now if it is "".
func pushLine(t *testing.T, at string, p pkgdomain.ContainerManifestPushed) string {
	t.Helper()
	line, err := json.Marshal(struct {
		At      string                            `json:"at,omitempty"`
		Actor   string                            `json:"actor"`
		Type    eventlog.Type                     `json:"type"`
		Payload pkgdomain.ContainerManifestPushed `json:"payload"`
	}{at, "alice", p.EventType(), p})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

func (f *fixture) put(data []byte) {
	f.t.Helper()
	if r := f.do(http.MethodPut, blobPath+digest.FromBytes(data).String(), "", string(data)); r.status != http.StatusCreated {
		f.t.Fatalf("put: %d %s", r.status, r.body)
	}
}

// webTags is how many tags acme/web has.
func (f *fixture) webTags() int {
	f.t.Helper()
	var tags []pkgproj.Tag
	if err := f.twin.Exclusive(func() (err error) {
		tags, _, err = f.twin.Packages().Tags(f.t.Context(), "alice", pkgdomain.Name{Kind: pkgdomain.Container, Owner: "acme", Name: "web"}, "", -1)
		return err //nolint:wrapcheck // for the test to report
	}); err != nil {
		f.t.Fatal(err)
	}
	return len(tags)
}

func TestEventsThatNameBlobs(t *testing.T) {
	t.Parallel()
	f, _ := newBlobFixture(t)
	x, y, z := pkgtest.Large('x'), pkgtest.Large('y'), pkgtest.Large('z')
	first := pkgtest.Image("acme/web", "1", nil, x, y, []byte("small"))
	second := pkgtest.Image("acme/web", "2", nil, y, x)
	later := pkgtest.Image("acme/web", "3", nil, z)

	bad := first
	bad.Manifest.Digest = "sha512:00"
	for body, want := range map[string]string{
		pushLine(t, "", first): "blob not found: " + digest.FromBytes(x).String(),
		pushLine(t, "", bad):   "invalid digest",
	} {
		if r := f.do(http.MethodPost, "/_twin/events", "", body); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, want) {
			t.Errorf("%d %s, want %s", r.status, r.body, want)
		}
	}
	for _, data := range [][]byte{x, y, z} {
		f.put(data)
	}
	if r := f.do(http.MethodPost, "/_twin/events", "", pushLine(t, "", first)+pushLine(t, "", second)+pushLine(t, "2026-01-01T02:00:00Z", later)); r.status != http.StatusOK {
		t.Fatalf("push: %d %s", r.status, r.body)
	}

	// Each blob once, where the log first names it, the scheduled event's last.
	refs := []blob.Ref{first.Manifest, first.Layers[0], first.Layers[1], first.Layers[2], first.Layers[3], second.Manifest, second.Layers[0], later.Manifest, later.Layers[0], later.Layers[1]}
	list := make([]string, 0, len(refs))
	for _, r := range refs {
		list = append(list, fmt.Sprintf(`{"digest":%q,"size":%d,"inline":%v}`, r.Digest, r.Size, r.Size <= blob.InlineMax))
	}
	if r := f.do(http.MethodGet, "/_twin/blobs", "", ""); r.body != `{"blobs":[`+strings.Join(list, ",")+`]}` {
		t.Errorf("the log names %s, want %s", r.body, list)
	}
	if r := f.do(http.MethodGet, blobPath+first.Manifest.Digest.String(), "", ""); r.body != string(first.Manifest.Data) {
		t.Errorf("a pushed manifest: %d %s", r.status, r.body)
	}
}

// TestMoveAWorldWithBlobs: a world of packages is its log, which has the small
// blobs, and the large ones the log names, which are put before it is loaded.
func TestMoveAWorldWithBlobs(t *testing.T) {
	t.Parallel()
	f, _ := newBlobFixture(t)
	x, y, z := pkgtest.Large('x'), pkgtest.Large('y'), pkgtest.Large('z')
	for _, data := range [][]byte{x, y, z} {
		f.put(data)
	}
	if r := f.do(http.MethodPost, "/_twin/events", "", pushLine(t, "", pkgtest.Image("acme/web", "1", nil, x, y))+
		pushLine(t, "", pkgtest.Image("acme/web", "2", nil, y, x))+
		pushLine(t, "2026-01-01T02:00:00Z", pkgtest.Image("acme/web", "3", nil, z))); r.status != http.StatusOK {
		t.Fatalf("push: %d %s", r.status, r.body)
	}
	saved := f.do(http.MethodGet, "/_twin/events", "", "").body

	dir := t.TempDir()
	_, err := loadBlobFixture(t, dir, saved)
	lacks := fmt.Sprintf("The whole log lacks 3: %s (65537 bytes), %s (65537 bytes), %s (65537 bytes)", digest.FromBytes(x), digest.FromBytes(y), digest.FromBytes(z))
	if !errors.Is(err, blob.ErrMissing) || !strings.Contains(err.Error(), "line 10: ") || !strings.HasSuffix(err.Error(), lacks) {
		t.Fatalf("a load without its blobs: %v\nwant the line, and %s", err, lacks)
	}
	bare, err := loadBlobFixture(t, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{x, y, z} {
		bare.put(data)
	}
	moved, err := loadBlobFixture(t, dir, saved)
	if err != nil {
		t.Fatal(err)
	}
	if again := moved.do(http.MethodGet, "/_twin/events", "", "").body; again != saved {
		t.Error("the moved world is saved to other bytes")
	}
	if n := moved.webTags(); n != 2 {
		t.Errorf("%d tags, want the 2 pushed so far", n)
	}
	if r := moved.do(http.MethodPost, "/_twin/clock", "", `{"set":"2026-01-01T02:00:00Z"}`); r.status != http.StatusOK || moved.webTags() != 3 {
		t.Errorf("the push that was due: %d %s", r.status, r.body)
	}
}

// stream sends a request whose body, and answer, are streamed. size is the
// Content-Length, or -1 to send chunks.
func (f *fixture) stream(method string, d digest.Digest, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.srv.URL+blobPath+d.String(), body) //nolint:gosec // G704: the test's own server
	if err != nil {
		f.t.Fatal(err)
	}
	req.ContentLength = size
	return f.srv.Client().Do(req) //nolint:gosec,wrapcheck // G704: the test's own server, and its caller looks at the error
}

func storedBlobs(t *testing.T, dir string) int {
	t.Helper()
	stored, err := filepath.Glob(filepath.Join(dir, "sha256", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(stored)
}

func TestBlobEndpoints(t *testing.T) {
	t.Parallel()
	f, dir := newBlobFixture(t)
	hello := digest.FromString("hello")
	path := blobPath + hello.String()

	if r := f.do(http.MethodGet, path, "", ""); r.status != http.StatusNotFound || !strings.Contains(r.body, "blob not found: "+hello.String()) {
		t.Errorf("before it is put: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodPut, path, "", "jello"); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "blob doesn't match") {
		t.Errorf("other bytes: %d %s", r.status, r.body)
	}
	for _, bad := range []string{"hello", "sha512:" + strings.Repeat("a", 128), hello.String() + "/x"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			if r := f.do(method, blobPath+bad, "", "hello"); r.status != http.StatusBadRequest || !strings.Contains(r.body, "invalid digest") {
				t.Errorf("%s %q: %d %s", method, bad, r.status, r.body)
			}
		}
	}
	if n := storedBlobs(t, dir); n != 0 {
		t.Errorf("%d blobs stored by requests that were refused", n)
	}

	if r := f.do(http.MethodPut, path, "", "hello"); r.status != http.StatusCreated || r.body != fmt.Sprintf(`{"digest":%q,"size":5}`, hello) {
		t.Errorf("put: %d %s", r.status, r.body)
	}
	r := f.do(http.MethodGet, path, "", "")
	if r.status != http.StatusOK || r.body != "hello" || r.header.Get("Content-Length") != "5" ||
		r.header.Get("Content-Type") != "application/octet-stream" || r.header.Get("ETag") != `"`+hello.String()+`"` {
		t.Errorf("get: %d %q %v", r.status, r.body, r.header)
	}
	if r := f.do(http.MethodDelete, path, "", ""); r.status != http.StatusMethodNotAllowed || r.header.Get("Allow") != "GET, PUT" {
		t.Errorf("delete: %d %s", r.status, r.body)
	}
	// The log names none: a blob in the store is not one of the world's.
	if r := f.do(http.MethodGet, "/_twin/blobs", "", ""); r.status != http.StatusOK || r.body != `{"blobs":[]}` {
		t.Errorf("list: %d %s", r.status, r.body)
	}
}

func TestBlobsWithoutAStore(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		if r := f.do(method, blobPath+digest.FromString("hello").String(), "", "hello"); r.status != http.StatusNotImplemented {
			t.Errorf("%s: %d %s", method, r.status, r.body)
		}
	}
	if r := f.do(http.MethodGet, "/_twin/blobs", "", ""); r.status != http.StatusOK || r.body != `{"blobs":[]}` {
		t.Errorf("list: %d %s", r.status, r.body)
	}
}

// A client that goes away part way leaves nothing.
func TestBlobPutCutOff(t *testing.T) {
	t.Parallel()
	f, dir := newBlobFixture(t)
	for _, size := range []int64{1 << 20, -1} {
		body := io.MultiReader(newPattern(1<<19), brokenReader{})
		res, err := f.stream(http.MethodPut, digest.FromString("whole"), body, size)
		if err == nil {
			closeBody(t, res)
			t.Errorf("a body cut off, of size %d, was answered %d", size, res.StatusCode)
		}
	}
	f.srv.Close() // waits for the handlers
	if n := storedBlobs(t, dir); n != 0 {
		t.Errorf("%d blobs stored", n)
	}
	uploads, err := filepath.Glob(filepath.Join(dir, "uploads", "*", "*"))
	if err != nil || len(uploads) != 0 {
		t.Errorf("uploads left: %v, %v", uploads, err)
	}
}

var errBroken = errors.New("the client is gone")

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errBroken }

// A client half way through a blob, either way, holds nothing up: the twin
// answers and records meanwhile.
func TestBlobsAreStreamedWithoutTheLock(t *testing.T) {
	t.Parallel()
	f, _ := newBlobFixture(t)
	const size = 32 << 20 // far more than the sockets hold
	d := patternDigest(t, size)
	others := func(when string) {
		if r := f.do(http.MethodGet, "/users/alice", "alice-token", ""); r.status != http.StatusOK {
			t.Errorf("%s: a read is %d %s", when, r.status, r.body)
		}
		if r := f.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob","type":"token_issued","payload":{"token":"`+strings.ReplaceAll(when, " ", "-")+`","login":"bob","scopes":["repo"]}}`); r.status != http.StatusOK {
			t.Errorf("%s: a write is %d %s", when, r.status, r.body)
		}
	}

	in := newPattern(size)
	body := io.MultiReader(io.LimitReader(in, size/2), hook(func() { others("half way in") }), in)
	res, err := f.stream(http.MethodPut, d, body, size)
	if err != nil {
		t.Fatal(err)
	}
	closeBody(t, res)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("put: %d", res.StatusCode)
	}

	res, err = f.stream(http.MethodGet, d, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBody(t, res)
	out := newPattern(size)
	if _, err := io.CopyN(out, res.Body, 1000); err != nil {
		t.Fatal(err)
	}
	others("half way out")
	if n, err := io.Copy(out, res.Body); err != nil || n != size-1000 {
		t.Errorf("read %d more bytes, %v", n, err)
	}
}

// hook is an empty reader that runs a function when it is read.
type hook func()

func (h hook) Read([]byte) (int, error) { h(); return 0, io.EOF }

// TestBlobMemoryIsBounded puts a blob and gets it over HTTP, and bounds all that
// is allocated on the way, by the twin and the client together. It is 1 GiB, or
// 64 MiB with -short, or as many GiB as TWIN_BLOB_GIB says, which can be more
// than memory holds: 10 is the largest layer GitHub takes.
//
// It isn't parallel: a test beside it would be measured too.
func TestBlobMemoryIsBounded(t *testing.T) { //nolint:paralleltest // it measures the process
	size := int64(1 << 30)
	if testing.Short() {
		size = 64 << 20
	}
	if gib := os.Getenv("TWIN_BLOB_GIB"); gib != "" {
		n, err := strconv.ParseInt(gib, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		size = n << 30
	}
	const bound = 4 << 20

	f, _ := newBlobFixture(t)
	d := patternDigest(t, size)
	in, out := newPattern(size), newPattern(size)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	res, err := f.stream(http.MethodPut, d, in, size)
	if err != nil {
		t.Fatal(err)
	}
	closeBody(t, res)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("put: %d", res.StatusCode)
	}
	if res, err = f.stream(http.MethodGet, d, nil, 0); err != nil {
		t.Fatal(err)
	}
	defer closeBody(t, res)
	n, err := io.Copy(out, res.Body)
	if err != nil || n != size {
		t.Fatalf("got %d bytes of %d, %v", n, size, err)
	}

	runtime.ReadMemStats(&after)
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("%d MiB in and out, %d KiB allocated", size>>20, allocated>>10)
	if allocated > bound {
		t.Errorf("%d bytes allocated for a blob of %d, want %d at most", allocated, size, bound)
	}
}

// pattern is a stream of bytes that takes no room: blocks of noise, each with
// its number. Read it to send it, or write to it to check what came back.
type pattern struct {
	block     []byte
	off, size int64
}

func newPattern(size int64) *pattern {
	p := &pattern{block: make([]byte, 64<<10), size: size}
	r := rng.New(1)
	for i := 0; i < len(p.block); i += 8 {
		binary.LittleEndian.PutUint64(p.block[i:], r.Uint64())
	}
	return p
}

// rest is what follows of the current block.
func (p *pattern) rest() []byte {
	n := int64(len(p.block))
	binary.LittleEndian.PutUint64(p.block, uint64(p.off/n)) //nolint:gosec // G115: an offset isn't negative
	from := p.off % n
	return p.block[from:min(n, from+p.size-p.off)]
}

func (p *pattern) Read(b []byte) (int, error) {
	if p.off == p.size {
		return 0, io.EOF
	}
	n := copy(b, p.rest())
	p.off += int64(n)
	return n, nil
}

var errPattern = errors.New("not the pattern's bytes")

func (p *pattern) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		want := p.rest()
		n := min(len(want), len(b))
		if n == 0 || !bytes.Equal(b[:n], want[:n]) {
			return written, fmt.Errorf("%w: at %d", errPattern, p.off)
		}
		p.off += int64(n)
		written += n
		b = b[n:]
	}
	return written, nil
}

func patternDigest(t *testing.T, size int64) digest.Digest {
	t.Helper()
	d, err := digest.FromReader(newPattern(size))
	if err != nil {
		t.Fatal(err)
	}
	return d
}
