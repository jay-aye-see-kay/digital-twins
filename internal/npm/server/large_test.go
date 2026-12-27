package server_test

import (
	"archive/tar"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

// noise writes a tarball with one file of that many bytes, which don't compress.
func noise(to io.Writer, size int64) error {
	z, err := gzip.NewWriterLevel(to, gzip.NoCompression)
	if err != nil {
		return err //nolint:wrapcheck // for the test to see
	}
	files := tar.NewWriter(z)
	if err := files.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "package/noise", Size: size, Mode: 0o644, ModTime: npmpack.Modified()}); err != nil {
		return err //nolint:wrapcheck // likewise
	}
	_, err = io.Copy(files, blobtest.NewPattern(size))
	return errors.Join(err, files.Close(), z.Close())
}

// large is a publish of such a tarball, made as it is read, and the tarball's hashes.
func large(t *testing.T, name string, size int64) (io.Reader, npmdoc.Dist) {
	t.Helper()
	h := npmdoc.NewDistHash()
	if err := noise(h, size); err != nil {
		t.Fatal(err)
	}
	dist := h.Dist()
	data, encoded := io.Pipe()
	go func() {
		enc := base64.NewEncoder(base64.StdEncoding, encoded)
		encoded.CloseWithError(errors.Join(noise(enc, size), enc.Close()))
	}()
	t.Cleanup(func() { _ = data.Close() })
	manifest, err := json.Marshal(map[string]any{"name": name, "version": "1.0.0", "dist": map[string]string{"shasum": dist.Shasum, "integrity": dist.Integrity}})
	if err != nil {
		t.Fatal(err)
	}
	return io.MultiReader(strings.NewReader(`{"_attachments":{"x.tgz":{"data":"`), data, strings.NewReader(`"}},"name":"`+name+`","versions":{"1.0.0":`+string(manifest)+`},"dist-tags":{"latest":"1.0.0"}}`)), dist
}

func (f *fixture) stream(name string, body io.Reader) answer {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), http.MethodPut, f.url+path(name), body)
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer alice-ci")
	return f.do(req)
}

// TestALargePublishIsStreamed: a tarball of 100 MB is published, read back, and refused to
// who may not publish it, with all that the twin and its client allocate bounded. One that
// is too large is refused, and leaves nothing. It isn't parallel: a test beside it would be
// measured too.
func TestALargePublishIsStreamed(t *testing.T) { //nolint:paralleltest // it measures the process
	const (
		size  = 100 << 20
		bound = 12 << 20
	)
	f := serve(t, base().Do("alice", ci("alice", "*")), manual(t))
	allocated := func(do func()) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		do()
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	body, dist := large(t, "noise", size)
	if got := allocated(func() { f.want("a large one", f.stream("noise", body), 200, success) }); got > bound {
		t.Errorf("%d bytes allocated to publish %d, want %d at most", got, size, bound)
	} else {
		t.Logf("%d KiB allocated to publish %d MiB", got>>10, size>>20)
	}
	if raw := f.send(http.MethodGet, "/noise/1.0.0", "", "").raw; !strings.Contains(raw, fmt.Sprintf(`"fileCount":1,"integrity":%q,"unpackedSize":%d}`, dist.Integrity, size)) {
		t.Errorf("it is %s", raw)
	}
	read := npmdoc.NewDistHash()
	if got := allocated(func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.url+"/noise/-/noise-1.0.0.tgz", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close() //nolint:errcheck // a test's
		if _, err := io.Copy(read, resp.Body); err != nil {
			t.Fatal(err)
		}
	}); got > bound || read.Dist() != dist {
		t.Errorf("read back: %d bytes allocated, %v", got, read.Dist())
	}
	// The log has its name alone, and a twin of that log and the same store has it.
	if events := f.send(http.MethodGet, "/_twin/events", "", "").raw; len(events) > 1<<20 || !strings.Contains(events, `"tarball":{"digest":"sha256:`) {
		t.Errorf("the log is %d bytes", len(events))
	}

	files := f.stored()
	for _, c := range []struct {
		name   string
		size   int64
		status int
	}{{"huge", pkgdomain.MaxTarball, 413}, {"@bob/noise", size, 404}} {
		seq := f.twin.Status().Seq
		body, _ := large(t, c.name, c.size)
		if got := f.stream(c.name, body); got.status != c.status || f.twin.Status().Seq != seq || f.stored() != files {
			t.Errorf("%s: %d %s, with %d files more", c.name, got.status, got.raw, f.stored()-files)
		}
	}
}

// stored is how many files the store has, whole or not.
func (f *fixture) stored() int {
	f.t.Helper()
	n := 0
	if err := filepath.WalkDir(f.blobs, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// releases is a package of many versions, whose packument is some 20 KB for each.
func releases(versions int) *story.World {
	w := story.New(newYear()).Do("alice", orgdomain.UserCreated{Name: "alice", Email: "alice@acme.test"}).Step(0)
	dependencies := map[string]string{}
	for i := range 460 {
		dependencies[fmt.Sprintf("@acme/a-package-with-a-name-%d", i)] = "^1.0.0"
	}
	for i := range versions {
		w.Publish("alice", npmpack.Package{Name: "web", Version: fmt.Sprintf("1.0.%d", i), Fields: []npmdoc.Member{{Key: "devDependencies", Value: dependencies}}})
	}
	return w.Do("alice", ci("alice", "*"))
}

// TestAPackumentIsNotMadeAgain: once it was asked for, a packument of megabytes is a 304,
// or is sent, with little allocated; and so it is after one more version, as the rest is as
// it was.
func TestAPackumentIsNotMadeAgain(t *testing.T) { //nolint:paralleltest // it measures the process
	f := serve(t, releases(300), manual(t))
	size := len(f.ask(http.MethodGet, "/web").raw)
	if size < 4<<20 {
		t.Fatalf("it is %d bytes", size)
	}
	least := func(what string, bound uint64, do func()) {
		t.Helper()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		do()
		runtime.ReadMemStats(&after)
		if got := after.TotalAlloc - before.TotalAlloc; got > bound {
			t.Errorf("%s: %d bytes allocated of a packument of %d, want %d at most", what, got, size, bound)
		}
	}
	etag := ""
	least("a HEAD", 1<<20, func() { etag = f.ask(http.MethodHead, "/web").header.Get("ETag") })
	least("a 304", 1<<20, func() {
		if got := f.ask(http.MethodGet, "/web", "If-None-Match", etag); got.status != 304 {
			t.Errorf("%d", got.status)
		}
	})
	body := document(t, pack("web", "2.0.0"), nil)
	least("after a publish", 2<<20, func() {
		if got, _ := f.publish("alice-ci", "web", body); got.raw != success {
			t.Errorf("%s", got.raw)
		}
		if got := f.ask(http.MethodHead, "/web"); got.header.Get("ETag") == etag {
			t.Error("it has the same ETag")
		}
	})
}

// BenchmarkPackument is a package of a thousand versions and some 20 MB, as it is polled.
//
//	go test ./internal/npm/server -run '^$' -bench Packument
func BenchmarkPackument(b *testing.B) {
	f := serve(b, releases(1000), manual(b))
	full := f.ask(http.MethodGet, "/web")
	short := f.ask(http.MethodGet, "/web", "Accept", shortForm)
	b.Logf("%d bytes, and %d for an install", len(full.raw), len(short.raw))
	version := 0
	// say sends the package back as npm's client does, as it was but for a member of those
	// versions whose number has a beginning.
	say := func(number string) int {
		version++
		at := `"version":"` + number
		return f.send(http.MethodPut, "/web", "Bearer alice-ci", strings.ReplaceAll(full.raw, at, fmt.Sprintf(`"deprecated":"%d",`, version)+at)).status
	}
	for _, c := range []struct {
		name string
		do   func() int
	}{
		{"304", func() int { return f.ask(http.MethodGet, "/web", "If-None-Match", full.header.Get("ETag")).status }},
		{"full", func() int { return f.ask(http.MethodGet, "/web").status }},
		{"for an install", func() int { return f.ask(http.MethodGet, "/web", "Accept", shortForm).status }},
		{"one version", func() int { return f.ask(http.MethodGet, "/web/1.0.500").status }},
		{"dist-tags", func() int { return f.ask(http.MethodGet, "/-/package/web/dist-tags").status }},
		{"the first time", func() int {
			req, w := httptest.NewRequestWithContext(b.Context(), http.MethodHead, "/web", nil), httptest.NewRecorder()
			server.New(f.twin, "").Registry.ServeHTTP(w, req)
			return w.Code
		}},
		{"publish and HEAD", func() int {
			version++
			got, _ := f.publish("alice-ci", "web", document(b, pack("web", fmt.Sprintf("2.0.%d", version)), nil))
			f.ask(http.MethodHead, "/web")
			return got.status
		}},
		{"move a tag and HEAD", func() int {
			version++
			f.send(http.MethodPut, tagsOf("web")+"/next", "Bearer alice-ci", fmt.Sprintf(`"1.0.%d"`, version%1000))
			return f.ask(http.MethodHead, "/web").status
		}},
		{"deprecate one", func() int { return say("1.0.500") }},
		{"deprecate all", func() int { return say("1.0.") }},
	} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if status := c.do(); status != 200 && status != 304 {
					b.Fatal(status)
				}
			}
		})
	}
}
