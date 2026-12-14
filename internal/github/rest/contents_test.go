package rest

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Contents over REST (card 111), on the base world's acme/api: bob has
// write and dana read. The shapes are git-rest's (captured 264 to 296).

// TestContentsReads: a file, the root directory by both of its paths, the
// raw media type, the readme, and an archive's 302.
func TestContentsReads(t *testing.T) {
	f := newBase(t)
	file := f.get(world.Dana, "/repos/acme/api/contents/README.md")
	wantStatus(t, file, http.StatusOK, "")
	o := file.object(t)
	body, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(str(t, o, "content"), "\n", ""))
	if err != nil || o["type"] != "file" || o["encoding"] != "base64" || !strings.Contains(string(body), "Running") && !strings.Contains(string(body), "Rnuning") {
		t.Errorf("README.md: %s (%v)", file.Raw, err)
	}
	raw := f.get(world.Dana, "/repos/acme/api/contents/README.md", accept("application/vnd.github.raw+json")...)
	wantStatus(t, raw, http.StatusOK, "")
	if raw.Raw != string(body) {
		t.Errorf("raw README.md: %q, want %q", raw.Raw, body)
	}
	for _, path := range []string{"/repos/acme/api/contents/", "/repos/acme/api/contents"} {
		dir := f.get(world.Dana, path)
		wantStatus(t, dir, http.StatusOK, "")
		names := map[string]bool{}
		for _, e := range dir.list(t) {
			names[str(t, e, "name")] = true
		}
		if !names["README.md"] || !names["handlers.go"] {
			t.Errorf("%s: %s", path, dir.Raw)
		}
	}
	readme := f.get(world.Dana, "/repos/acme/api/readme")
	wantStatus(t, readme, http.StatusOK, "")
	if readme.object(t)["path"] != "README.md" {
		t.Errorf("readme: %s", readme.Raw)
	}
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/contents/no-such.md"), http.StatusNotFound, "Not Found")

	archive := f.get(world.Dana, "/repos/acme/api/tarball/main")
	wantStatus(t, archive, http.StatusFound, "")
	if !strings.Contains(archive.Header.Get("Location"), "/legacy.tar.gz/") || archive.Header.Get("Expires") == "" ||
		archive.Header.Get("Cache-Control") != "public, must-revalidate, max-age=0" {
		t.Errorf("tarball: %v", archive.Header)
	}
}

// TestContentsWrites: a create (201), an update (200), a stale SHA's 409, a
// delete, and a reader's 404.
func TestContentsWrites(t *testing.T) {
	f := newBase(t)
	const path = "/repos/acme/api/contents/NOTES.md"
	wantStatus(t, f.send(http.MethodPut, world.Dana, path, `{"message":"Add notes","content":"aGkK"}`), http.StatusNotFound, "Not Found")
	created := f.send(http.MethodPut, world.Bob, path, `{"message":"Add notes","content":"aGkK"}`)
	wantStatus(t, created, http.StatusCreated, "")
	sha := str(t, sub(t, created.object(t), "content"), "sha")
	if m := str(t, sub(t, created.object(t), "commit"), "message"); m != "Add notes" {
		t.Errorf("the create's commit: %s", created.Raw)
	}
	updated := f.send(http.MethodPut, world.Bob, path, `{"message":"More notes","content":"aGkgdGhlcmUK","sha":"`+sha+`"}`)
	wantStatus(t, updated, http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPut, world.Bob, path, `{"message":"Stale","content":"aGkK","sha":"`+sha+`"}`), http.StatusConflict, "NOTES.md does not match "+sha)
	now := str(t, sub(t, updated.object(t), "content"), "sha")
	deleted := f.send(http.MethodDelete, world.Bob, path, `{"message":"Drop notes","sha":"`+now+`"}`)
	wantStatus(t, deleted, http.StatusOK, "")
	if deleted.object(t)["content"] != nil {
		t.Errorf("the delete: %s", deleted.Raw)
	}
	wantStatus(t, f.get(world.Dana, path), http.StatusNotFound, "Not Found")
}
