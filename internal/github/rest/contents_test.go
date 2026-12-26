package rest

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Contents over REST (card 111), on the base world's repositories: bob has
// write and dana read. The shapes are git-rest's (captured 264 to 296).

// TestContentsReads: a file, the root directory by both of its paths, the
// raw media type, the readme, and an archive's 302.
func TestContentsReads(t *testing.T) {
	f := readBase(t)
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
	if !strings.Contains(archive.Header.Get("Location"), "/_downloads?") || archive.Header.Get("Expires") == "" ||
		archive.Header.Get("Cache-Control") != "public, must-revalidate, max-age=0" {
		t.Errorf("tarball: %v", archive.Header)
	}
}

// Canonical origins are retained only for recording replay, which compares
// the URL but does not follow it.
func TestContentsCanonicalReplayURLs(t *testing.T) {
	f := newBase(t)
	f.h.apiURL = "https://api.github.com"
	file := f.get(world.Dana, "/repos/acme/api/contents/README.md")
	wantStatus(t, file, http.StatusOK, "")
	if got := str(t, file.object(t), "download_url"); !strings.HasPrefix(got, rawURL) {
		t.Errorf("raw URL: %s", got)
	}
	archive := f.get(world.Dana, "/repos/acme/api/tarball/main")
	wantStatus(t, archive, http.StatusFound, "")
	if got := archive.Header.Get("Location"); !strings.HasPrefix(got, codeloadURL) {
		t.Errorf("archive URL: %s", got)
	}
}

func TestArchiveSpendsOneCoreRequest(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	first := f.get(world.Bob, "/repos/acme/ops/tarball/main")
	loc := first.Header.Get("Location")
	if first.Status != http.StatusFound || loc == "" {
		t.Fatalf("expected archive redirect, got %d", first.Status)
	}
	second := f.get(world.Bob, loc)
	const used = "X-Ratelimit-Used"
	if second.Status != http.StatusOK || first.Header.Get(used) == "" || first.Header.Get(used) != second.Header.Get(used) {
		t.Fatalf("status %d, used before and after download: %q, %q", second.Status, first.Header.Get(used), second.Header.Get(used))
	}
}

func TestDownloadRefMovement(t *testing.T) {
	f := newBase(t)
	file := f.get(world.Bob, "/repos/acme/ops/contents/README.md")
	wantStatus(t, file, http.StatusOK, "")
	raw := str(t, file.object(t), "download_url")
	sha := str(t, file.object(t), "sha")
	redirect := f.get(world.Bob, "/repos/acme/ops/zipball/main")
	wantStatus(t, redirect, http.StatusFound, "")
	loc := redirect.Header.Get("Location")
	before := f.get(world.Bob, loc)
	wantStatus(t, before, http.StatusOK, "")
	updated := f.send(http.MethodPut, world.Bob, "/repos/acme/ops/contents/README.md", `{"message":"Change","content":"bmV3Cg==","sha":"`+sha+`"}`)
	wantStatus(t, updated, http.StatusOK, "")
	after := f.get(world.Bob, loc)
	wantStatus(t, after, http.StatusOK, "")
	if before.Raw != after.Raw {
		t.Error("archive redirect did not pin the commit")
	}
	fileAfter := f.get(world.Bob, raw)
	wantStatus(t, fileAfter, http.StatusOK, "")
	if fileAfter.Raw != "new\n" {
		t.Errorf("raw ref did not move: %q", fileAfter.Raw)
	}
}

func TestDownloadInstallationPermissions(t *testing.T) {
	f := newBase(t)
	file := f.get(world.Bob, "/repos/acme/ops/contents/README.md")
	wantStatus(t, file, http.StatusOK, "")
	raw := str(t, file.object(t), "download_url")
	archive := f.get(world.Bob, "/repos/acme/ops/tarball/main")
	wantStatus(t, archive, http.StatusFound, "")
	loc := archive.Header.Get("Location")
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	path := "/app/installations/" + inst + "/access_tokens"
	for _, tc := range []struct {
		body    string
		status  int
		message string
	}{
		{`{"repositories":["api"],"permissions":{"contents":"read"}}`, http.StatusNotFound, "Not Found"},
		{`{"permissions":{"metadata":"read"}}`, http.StatusForbidden, "Resource not accessible by integration"},
	} {
		issued := f.send(http.MethodPost, jwt, path, tc.body)
		wantStatus(t, issued, http.StatusCreated, "")
		tok := "token:" + str(t, issued.object(t), "token")
		wantStatus(t, f.get(tok, raw), tc.status, tc.message)
		wantStatus(t, f.get(tok, loc), tc.status, tc.message)
	}
	wantStatus(t, f.get(world.AppBot, raw), http.StatusOK, "")
	wantStatus(t, f.get(world.AppBot, loc), http.StatusOK, "")
}

// TestCommitSearchNeedsContents (card 328): a search of commits takes no permission,
// and doesn't show an installation token without contents:read the commits of a
// private repository (believed).
func TestCommitSearchNeedsContents(t *testing.T) {
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	for permissions, private := range map[string]bool{`{}`: false, `{"contents":"read"}`: true} {
		issued := f.send(http.MethodPost, jwt, "/app/installations/"+inst+"/access_tokens", `{"permissions":`+permissions+`}`)
		wantStatus(t, issued, http.StatusCreated, "")
		tok := "token:" + str(t, issued.object(t), "token")
		for repo, found := range map[string]bool{"acme/api": true, "acme/ops": private} {
			r := f.get(tok, "/search/commits?q=initial+repo:"+repo)
			wantStatus(t, r, http.StatusOK, "")
			if n, _ := r.object(t)["total_count"].(float64); (n > 0) != found {
				t.Errorf("with %s, %v commits of %s", permissions, n, repo)
			}
		}
	}
}

// TestContentsWrites: a create (201), an update (200), a stale SHA's 409, a
// delete, and a reader's 404.
func TestContentsWrites(t *testing.T) {
	f := newBase(t)
	// Exercise ordinary writer access on an unprotected default branch.
	const path = "/repos/acme/ops/contents/NOTES.md"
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
