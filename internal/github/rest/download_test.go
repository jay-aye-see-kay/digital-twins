package rest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

func TestDownloadURLRoundTrip(t *testing.T) {
	target := localDownloadURL("http://twin.test", mediaRaw, "acme/ops", "feature/a & b", "dir/a #%.txt")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	rewritten, ok := downloadRequest(req)
	if !ok {
		t.Fatal("download URL rejected")
	}
	d, ok := rewritten.Context().Value(downloadKey{}).(download)
	if !ok || d.ref != "feature/a & b" || d.path != "dir/a #%.txt" || rewritten.URL.Query().Get("ref") != d.ref {
		t.Fatalf("download round trip: %+v %s", d, rewritten.URL)
	}
	if rewritten.URL.Path != "/repos/acme/ops/contents/dir/a #%.txt" {
		t.Fatalf("path: %s", rewritten.URL.Path)
	}
}

func TestArchiveModesAndBinary(t *testing.T) {
	c := &gitmodel.Commit{Files: map[string]string{"script": "\x00\xff\n", "link": "script"}, Modes: map[string]gitmodel.Mode{"script": gitmodel.ModeExec, "link": gitmodel.ModeSymlink}}
	c.Committer.When = time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	paths := []string{"link", "script"}
	var b bytes.Buffer
	if err := archiveTar(&b, c, paths, "repo/"); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	link, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if link.Typeflag != tar.TypeSymlink || link.Linkname != "script" {
		t.Fatalf("tar symlink: %+v", link)
	}
	script, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	if script.Mode != 0o755 || string(data) != c.Files["script"] {
		t.Fatalf("tar executable: %+v %q", script, data)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	checkZipModesAndBinary(t, c, paths)
}

func checkZipModesAndBinary(t *testing.T, c *gitmodel.Commit, paths []string) {
	t.Helper()
	var b bytes.Buffer
	if err := archiveZip(&b, c, paths, "repo/"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 2 || z.File[0].Mode()&os.ModeSymlink == 0 || z.File[1].Mode().Perm() != 0o755 {
		t.Fatalf("zip modes: %+v", z.File)
	}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		if string(data) != c.Files[f.Name[len("repo/"):]] {
			t.Errorf("zip %s: %q", f.Name, data)
		}
	}
}
