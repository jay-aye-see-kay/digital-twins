package server

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
)

const maxBody = control.MaxBody

// TestEventsThatNameBlobs: a write brings its blobs or names ones that are there, and one that
// is refused leaves none.
func TestEventsThatNameBlobs(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	x, y := pkgtest.Large('x'), pkgtest.Large('y')
	whole := pkgtest.Image("acme/web", "1", nil, x, y, []byte("small"))
	named := whole
	named.Layers = append(named.Layers[:0:0], named.Layers...)
	for i := range named.Layers {
		named.Layers[i].Data = nil
	}
	before := f.twin.Stored(t)
	bad, forged := whole, whole
	bad.Manifest.Digest = "sha512:00"
	forged.Layers = append(forged.Layers[:0:0], forged.Layers...)
	forged.Layers[1].Data = y
	for _, c := range []struct {
		all   []eventlog.Payload
		words string
	}{
		{[]eventlog.Payload{named}, "blob not found: " + whole.Layers[0].Digest.String()},
		{[]eventlog.Payload{bad}, "invalid digest"},
		{[]eventlog.Payload{forged}, "blob doesn't match"},
		{[]eventlog.Payload{whole, bad}, "invalid digest"},
	} {
		drafts := make([]eventlog.Draft, len(c.all))
		for i, p := range c.all {
			drafts[i] = eventlog.By("alice", p)
		}
		if _, failed, err := f.twin.Do(drafts...); err == nil || failed != len(drafts)-1 || !strings.Contains(err.Error(), c.words) {
			t.Errorf("number %d: %.300v, want %s", failed, err, c.words)
		}
		if n := f.twin.Stored(t); n != before {
			t.Errorf("%s: %d blobs, and there were %d", c.words, n, before)
		}
	}
	f.tell(eventlog.By("alice", whole), eventlog.By("alice", named))
}

// TestArtifactsAreStreamedIn: a client half way through a large artifact holds nothing up, and
// one that goes away leaves nothing.
func TestArtifactsAreStreamedIn(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	const size = 40 << 20 // more than is read of any other body
	stored := f.twin.Stored(t)
	others := func() {
		if r := f.do(http.MethodGet, "/users/alice", "alice-token", ""); r.status != http.StatusOK {
			t.Errorf("a read meanwhile is %d %s", r.status, r.body)
		}
	}
	in := blobtest.NewPattern(size)
	body := io.MultiReader(io.LimitReader(in, size/2), hook(others), in)
	res, err := f.stream(http.MethodPost, artifactsPath+"?job=1&name=a", body)
	if err != nil {
		t.Fatal(err)
	}
	said, err := io.ReadAll(res.Body)
	closeBody(t, res)
	if err != nil || res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(said), "job 1") { // which there isn't
		t.Errorf("%d %s, %v", res.StatusCode, said, err)
	}
	if res, err := f.stream(http.MethodPost, artifactsPath+"?job=1&name=a", io.MultiReader(blobtest.NewPattern(1<<20), brokenReader{})); err == nil {
		closeBody(t, res)
		t.Errorf("one that is cut off was answered %d", res.StatusCode)
	}
	f.srv.Close() // waits for the handlers
	if n := f.twin.Stored(t); n != stored {
		t.Errorf("%d blobs, and there were %d", n, stored)
	}
}

// stream sends a request whose body is streamed.
func (f *fixture) stream(method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.srv.URL+path, body)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.srv.Client().Do(req) //nolint:wrapcheck // its caller looks at the error
}

var errBroken = errors.New("the client is gone")

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errBroken }

// hook is an empty reader that runs a function when it is read.
type hook func()

func (h hook) Read([]byte) (int, error) { h(); return 0, io.EOF }
