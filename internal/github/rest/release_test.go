package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const relPath = "/repos/acme/api/releases"

// releaseID is the ID of a release in a 2xx answer.
func releaseID(t *testing.T, r reply) int64 {
	t.Helper()
	id, _ := r.object(t)["id"].(float64)
	if id == 0 {
		t.Fatalf("no release: %d %s", r.Status, r.Raw)
	}
	return int64(id)
}

// A release published at once (card 357): the 201 with its Location, the tag
// it made, which the git API has too, and each way of reading it.
func TestCreateRelease(t *testing.T) { //nolint:funlen // one release, read each way, then each refusal
	t.Parallel()
	f := newBase(t)
	main := str(t, sub(t, f.get(alice, "/repos/acme/api/git/ref/heads/main").object(t), "object"), "sha")
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, alice, relPath, `{"tag_name":"v1.0.0","name":"One","body":"The first."}`)
	}, twintest.Want{Actor: alice, Payload: prdomain.ReleaseCreated{Repo: "acme/api", TagName: "v1.0.0", Name: new("One"), Body: new("The first.")}})
	wantStatus(t, r, http.StatusCreated, "")
	o := r.object(t)
	id := releaseID(t, r)
	self := fmt.Sprintf("http://twin.test%s/%d", relPath, id)
	for key, want := range map[string]any{
		"url": self, "assets_url": self + "/assets", "upload_url": self + "/assets{?name,label}",
		"html_url":    "https://github.com/acme/api/releases/tag/v1.0.0",
		"tarball_url": "http://twin.test/repos/acme/api/tarball/v1.0.0", "zipball_url": "http://twin.test/repos/acme/api/zipball/v1.0.0",
		"tag_name": "v1.0.0", "target_commitish": "main", "name": "One", "body": "The first.", "draft": false, "prerelease": false,
	} {
		if o[key] != want {
			t.Errorf("%s: %v, want %v", key, o[key], want)
		}
	}
	if r.Header.Get("Location") != self || sub(t, o, "author")["login"] != alice || len(subs(t, o, "assets")) != 0 || !strings.HasPrefix(str(t, o, "node_id"), "RE_") {
		t.Errorf("201: %v %v", r.Header, o)
	}
	// created_at is its commit's date, published_at when it was published.
	commit := f.get(alice, "/repos/acme/api/git/commits/"+main).object(t)
	if o["created_at"] != sub(t, commit, "committer")["date"] || o["published_at"] == o["created_at"] || o["published_at"] != o["updated_at"] {
		t.Errorf("created_at %v, published_at %v, updated_at %v; the commit's date %v", o["created_at"], o["published_at"], o["updated_at"], sub(t, commit, "committer")["date"])
	}
	if tag := f.get(alice, "/repos/acme/api/git/ref/tags/v1.0.0"); tag.Status != http.StatusOK || sub(t, tag.object(t), "object")["sha"] != main {
		t.Errorf("the tag: %d %s", tag.Status, tag.Raw)
	}
	for _, path := range []string{fmt.Sprintf("%s/%d", relPath, id), relPath + "/latest", relPath + "/tags/v1.0.0"} {
		// Anyone reads a published release of a public repository.
		for _, who := range []string{"", world.Erin} {
			got := f.get(who, path)
			if got.Status != http.StatusOK || releaseID(t, got) != id {
				t.Errorf("%s as %q: %d %s", path, who, got.Status, got.Raw)
			}
		}
	}
	if list := f.get("", relPath).list(t); len(list) != 1 || list[0]["tag_name"] != "v1.0.0" {
		t.Errorf("the list: %v", list)
	}
	// A second release of the tag, and what else GitHub refuses.
	for _, c := range []struct {
		name, login, path, body string
		status                  int
		message                 string
	}{
		{"the tag again", alice, relPath, `{"tag_name":"v1.0.0"}`, http.StatusUnprocessableEntity, msgValidationFailed},
		{"a target that isn't there", alice, relPath, `{"tag_name":"v2","target_commitish":"nope"}`, http.StatusUnprocessableEntity, msgValidationFailed},
		{"anonymous", "", relPath, `{"tag_name":"v2"}`, http.StatusUnauthorized, ""},
		{"a reader of a private repository", dana, "/repos/acme/ops/releases", `{"tag_name":"v2"}`, http.StatusNotFound, "Not Found"},
		{"somebody who can't see it", world.Erin, "/repos/acme/ops/releases", `{"tag_name":"v2"}`, http.StatusNotFound, "Not Found"},
		{"a reader of a public repository", dana, relPath, `{"tag_name":"v2"}`, http.StatusNotImplemented, ""},
		{"the read-only App", world.AppBot, relPath, `{"tag_name":"v2"}`, http.StatusForbidden, "Resource not accessible by integration"},
		{"generated notes", alice, relPath, `{"tag_name":"v2","generate_release_notes":true}`, http.StatusNotImplemented, ""},
		{"a discussion", alice, relPath, `{"tag_name":"v2","discussion_category_name":"Announcements"}`, http.StatusNotImplemented, ""},
		{"legacy", alice, relPath, `{"tag_name":"v2","make_latest":"legacy"}`, http.StatusNotImplemented, ""},
		{"a prerelease as the latest", alice, relPath, `{"tag_name":"v2","prerelease":true,"make_latest":"true"}`, http.StatusNotImplemented, ""},
		{"no tag name", alice, relPath, `{"tag_name":""}`, http.StatusNotImplemented, ""},
		{"a name git won't take", alice, relPath, `{"tag_name":"a..b"}`, http.StatusNotImplemented, ""},
		{"a draft of a released tag", alice, relPath, `{"tag_name":"v1.0.0","draft":true}`, http.StatusNotImplemented, ""},
		{"generating notes", alice, relPath + "/generate-notes", `{"tag_name":"v2"}`, http.StatusNotImplemented, ""},
	} {
		var got reply
		twintest.WantNothingAppended(t, f.tw, func() { got = f.send(http.MethodPost, c.login, c.path, c.body) })
		if got.Status != c.status || c.message != "" && got.object(t)["message"] != c.message {
			t.Errorf("%s: %d, want %d %q: %s", c.name, got.Status, c.status, c.message, got.Raw)
		}
	}
	taken := f.send(http.MethodPost, alice, relPath, `{"tag_name":"v1.0.0"}`)
	if want := `"errors":[{"resource":"Release","code":"already_exists","field":"tag_name"}]`; !strings.Contains(taken.Raw, want) {
		t.Errorf("the tag again: %s", taken.Raw)
	}
	// Deleting the tag of a published release isn't modelled.
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodDelete, alice, "/repos/acme/api/git/refs/tags/v1.0.0", ""), http.StatusNotImplemented, "")
	})
}

// A draft (card 357): only who can push sees it, it has no tag and isn't
// found by its tag_name; publishing it makes the tag and the latest release.
func TestDraftRelease(t *testing.T) { //nolint:funlen // one draft's life, step by step
	t.Parallel()
	f := newBase(t)
	first := releaseID(t, f.send(http.MethodPost, alice, relPath, `{"tag_name":"v1.0.0"}`))
	r := f.send(http.MethodPost, world.Bob, relPath, `{"tag_name":"v1.1.0","draft":true,"make_latest":"true"}`)
	wantStatus(t, r, http.StatusCreated, "")
	o, id := r.object(t), releaseID(t, r)
	one := fmt.Sprintf("%s/%d", relPath, id)
	if o["draft"] != true || o["published_at"] != nil || o["tarball_url"] != nil || o["zipball_url"] != nil || o["name"] != nil || o["body"] != nil ||
		!strings.HasPrefix(str(t, o, "html_url"), "https://github.com/acme/api/releases/tag/untagged-") {
		t.Errorf("a draft: %v", o)
	}
	wantStatus(t, f.get(alice, "/repos/acme/api/git/ref/tags/v1.1.0"), http.StatusNotFound, "")
	for who, sees := range map[string]bool{alice: true, world.Bob: true, dana: false, world.Erin: false, "": false} {
		want, listed := http.StatusNotFound, 1
		if sees {
			want, listed = http.StatusOK, 2
		}
		if got := f.get(who, one); got.Status != want {
			t.Errorf("the draft as %q: %d, want %d", who, got.Status, want)
		}
		if list := f.get(who, relPath).list(t); len(list) != listed {
			t.Errorf("the list as %q has %d, want %d", who, len(list), listed)
		}
		wantStatus(t, f.get(who, relPath+"/tags/v1.1.0"), http.StatusNotFound, "Not Found")
		if latest := f.get(who, relPath+"/latest"); releaseID(t, latest) != first {
			t.Errorf("the latest as %q: %s", who, latest.Raw)
		}
	}
	// An edit that restates the draft appends nothing; one that changes it, one event.
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPatch, world.Bob, one, `{"tag_name":"v1.1.0","draft":true,"prerelease":false,"make_latest":"true"}`), http.StatusOK, "")
	})
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, alice, one, `{"name":"One point one","body":"More."}`)
	}, twintest.Want{Actor: alice, Payload: prdomain.ReleaseEdited{Repo: "acme/api", Release: id, Name: new("One point one"), Body: new("More.")}})
	if o = r.object(t); o["name"] != "One point one" || o["body"] != "More." || o["draft"] != true || sub(t, o, "author")["login"] != world.Bob {
		t.Errorf("the edited draft: %v", o)
	}
	// Publishing with another change is the edit, then the publishing.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, alice, one, `{"draft":false,"name":"1.1"}`)
	}, twintest.Want{Actor: alice, Payload: prdomain.ReleaseEdited{Repo: "acme/api", Release: id, Name: new("1.1")}},
		twintest.Want{Actor: alice, Payload: prdomain.ReleasePublished{Repo: "acme/api", Release: id}})
	if o = r.object(t); o["draft"] != false || o["published_at"] == nil || o["name"] != "1.1" || o["html_url"] != "https://github.com/acme/api/releases/tag/v1.1.0" {
		t.Errorf("published: %v", o)
	}
	wantStatus(t, f.get("", "/repos/acme/api/git/ref/tags/v1.1.0"), http.StatusOK, "")
	if latest := f.get("", relPath+"/latest"); releaseID(t, latest) != id {
		t.Errorf("the latest: %s", latest.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPatch, alice, one, `{"draft":true}`), http.StatusNotImplemented, "")
		wantStatus(t, f.send(http.MethodPatch, alice, one, `{"tag_name":"v9"}`), http.StatusNotImplemented, "")
		wantStatus(t, f.send(http.MethodPatch, alice, one, `{"make_latest":"false"}`), http.StatusNotImplemented, "")
		wantStatus(t, f.send(http.MethodPatch, dana, one, `{"name":"x"}`), http.StatusNotImplemented, "")
		wantStatus(t, f.send(http.MethodDelete, dana, one, ""), http.StatusNotImplemented, "")
		wantStatus(t, f.send(http.MethodDelete, "", one, ""), http.StatusUnauthorized, "")
		wantStatus(t, f.send(http.MethodPatch, alice, relPath+"/1", `{"name":"x"}`), http.StatusNotFound, "Not Found")
	})
	// The latest made a prerelease gives the first its place back; deleted, it leaves its tag.
	wantStatus(t, f.send(http.MethodPatch, alice, one, `{"prerelease":true}`), http.StatusOK, "")
	if latest := f.get("", relPath+"/latest"); releaseID(t, latest) != first {
		t.Errorf("the latest after a prerelease: %s", latest.Raw)
	}
	twintest.WantAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodDelete, alice, one, ""), http.StatusNoContent, "")
	}, twintest.Want{Actor: alice, Payload: prdomain.ReleaseDeleted{Repo: "acme/api", Release: id}})
	wantStatus(t, f.get(alice, one), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get("", "/repos/acme/api/git/ref/tags/v1.1.0"), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodDelete, alice, one, ""), http.StatusNotFound, "Not Found")
}

// The list is newest first by created_at, which is the commit's date, and
// paged (card 357).
func TestListReleases(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pull := f.get(alice, "/repos/acme/api/pulls/3").object(t)
	head := str(t, sub(t, pull, "head"), "sha")
	// The older commit is released first, and still listed last.
	wantStatus(t, f.send(http.MethodPost, alice, relPath, `{"tag_name":"next","target_commitish":"`+head+`","prerelease":true}`), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPost, alice, relPath, `{"tag_name":"v1"}`), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPost, alice, relPath, `{"tag_name":"v2","target_commitish":"main"}`), http.StatusCreated, "")
	listed := f.get("", relPath).list(t)
	got := make([]string, 0, len(listed))
	for _, r := range listed {
		got = append(got, str(t, r, "tag_name"))
	}
	if want := "v2 v1 next"; strings.Join(got, " ") != want {
		t.Errorf("the list: %q, want %q", got, want)
	}
	page := f.get("", relPath+"?per_page=1&page=2")
	if list := page.list(t); len(list) != 1 || list[0]["tag_name"] != "v1" {
		t.Errorf("page 2: %s", page.Raw)
	}
	if link := page.Header.Get("Link"); !strings.Contains(link, `/releases?per_page=1&page=3>; rel="next"`) || !strings.Contains(link, "/repositories/") {
		t.Errorf("Link: %q", link)
	}
	// A prerelease is never the latest: v2 is, the last published.
	if latest := f.get("", relPath+"/latest").object(t); latest["tag_name"] != "v2" {
		t.Errorf("the latest: %v", latest["tag_name"])
	}
	wantStatus(t, f.get("", "/repos/acme/ops/releases"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(dana, "/repos/acme/ops/releases/latest"), http.StatusNotFound, "Not Found")
}
