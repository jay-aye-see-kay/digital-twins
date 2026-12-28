package rest

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The notes of the base world's API, whose merged pull requests are #1 and #2,
// then #6, #8, #9 and #10, on main (card 361): a first release's, the next's
// since the release before it, a range that is named, a configuration, and a
// release made with them.
func TestGenerateReleaseNotes(t *testing.T) { //nolint:funlen // one repository's releases, one after another
	t.Parallel()
	f := newBase(t)
	const notes, page = relPath + "/generate-notes", "https://github.com/acme/api"
	second := str(t, f.get(alice, "/repos/acme/api/pulls/2").object(t), "merge_commit_sha")
	generate := func(body string) map[string]any {
		t.Helper()
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, alice, notes, body) })
		wantStatus(t, r, http.StatusOK, "")
		return r.object(t)
	}
	first := generate(`{"tag_name":"v0.1.0","target_commitish":"` + second + `"}`)
	if want := "## What's Changed\n" +
		"* Add a health check endpoint by @alice in " + page + "/pull/1\n" +
		"* Fix the pagination off-by-one by @bob in " + page + "/pull/2\n\n" +
		"## New Contributors\n" +
		"* @alice made their first contribution in " + page + "/pull/1\n" +
		"* @bob made their first contribution in " + page + "/pull/2\n\n" +
		"**Full Changelog**: " + page + "/commits/v0.1.0"; first["body"] != want || first["name"] != "v0.1.0" {
		t.Errorf("a first release's notes: %q\n%s\nwant:\n%s", first["name"], first["body"], want)
	}
	wantStatus(t, f.send(http.MethodPost, alice, relPath, `{"tag_name":"v0.1.0","target_commitish":"`+second+`"}`), http.StatusCreated, "")
	since := "## What's Changed\n" +
		"* Update the README badges by @bob in " + page + "/pull/6\n" +
		"* Fix a typo in the README by @bob in " + page + "/pull/8\n" +
		"* Refactor the handlers by @alice in " + page + "/pull/9\n" +
		"* Add the OpenAPI spec by @bob in " + page + "/pull/10\n\n" +
		"**Full Changelog**: " + page + "/compare/v0.1.0...v0.2.0"
	// The target is the default branch unless it is named, and the tag before is found.
	for _, body := range []string{`{"tag_name":"v0.2.0"}`, `{"tag_name":"v0.2.0","target_commitish":"main"}`, `{"tag_name":"v0.2.0","previous_tag_name":"v0.1.0"}`} {
		if got := generate(body); got["body"] != since || got["name"] != "v0.2.0" {
			t.Errorf("%s: %q\n%s\nwant:\n%s", body, got["name"], got["body"], since)
		}
	}
	// A configuration on the default branch, the repository's own or one that is named.
	wantStatus(t, f.send(http.MethodDelete, owen, "/repos/acme/api/branches/main/protection", ""), http.StatusNoContent, "")
	config := func(path, text string) {
		t.Helper()
		wantStatus(t, f.send(http.MethodPut, alice, "/repos/acme/api/contents/"+path,
			`{"message":"Configure the notes","content":"`+base64.StdEncoding.EncodeToString([]byte(text))+`"}`), http.StatusCreated, "")
	}
	config(".github/notes.yml", "changelog:\n  exclude:\n    authors: [bob]\n")
	if got, want := generate(`{"tag_name":"v0.2.0","configuration_file_path":".github/notes.yml"}`)["body"], "## What's Changed\n"+
		"* Refactor the handlers by @alice in "+page+"/pull/9\n\n**Full Changelog**: "+page+"/compare/v0.1.0...v0.2.0"; got != want {
		t.Errorf("without bob's:\n%s\nwant:\n%s", got, want)
	}
	config(".github/release.yml", "changelog:\n  categories:\n    - title: Everything\n      labels: ['*']\n      exclude:\n        authors: [alice]\n")
	if got := str(t, generate(`{"tag_name":"v0.2.0"}`), "body"); !strings.HasPrefix(got, "## What's Changed\n### Everything\n* Update the README badges by @bob in ") || strings.Contains(got, "@alice") {
		t.Errorf("by the repository's own configuration:\n%s", got)
	}

	// A release made with generated notes has them, after the body it was given.
	made := f.send(http.MethodPost, alice, relPath, `{"tag_name":"v0.2.0","body":"Thanks, everyone.","generate_release_notes":true}`)
	wantStatus(t, made, http.StatusCreated, "")
	if o := made.object(t); o["name"] != "v0.2.0" || !strings.HasPrefix(str(t, o, "body"), "Thanks, everyone.\n## What's Changed\n### Everything\n") {
		t.Errorf("a release with generated notes: %v\n%s", o["name"], o["body"])
	}
	named := f.send(http.MethodPost, alice, relPath, `{"tag_name":"v0.2.1","name":"Patch","generate_release_notes":true}`)
	if o := named.object(t); o["name"] != "Patch" || o["body"] != "**Full Changelog**: "+page+"/compare/v0.2.0...v0.2.1" {
		t.Errorf("a release of nothing new: %v\n%s", o["name"], o["body"])
	}

	for _, c := range []struct {
		name, login, body string
		status            int
	}{
		{"anonymous", "", `{"tag_name":"v9"}`, http.StatusUnauthorized},
		{"a reader of a public repository", dana, `{"tag_name":"v9"}`, http.StatusNotImplemented},
		{"the read-only App", world.AppBot, `{"tag_name":"v9"}`, http.StatusForbidden},
		{"a target that isn't there", alice, `{"tag_name":"v9","target_commitish":"nope"}`, http.StatusUnprocessableEntity},
		{"a previous tag that isn't there", alice, `{"tag_name":"v9","previous_tag_name":"v8"}`, http.StatusNotImplemented},
		{"a configuration that isn't there", alice, `{"tag_name":"v9","configuration_file_path":"nope.yml"}`, http.StatusNotImplemented},
		{"no tag", alice, `{"tag_name":""}`, http.StatusNotImplemented},
	} {
		var got reply
		twintest.WantNothingAppended(t, f.tw, func() { got = f.send(http.MethodPost, c.login, notes, c.body) })
		if got.Status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.name, got.Status, c.status, got.Raw)
		}
	}
	config(".github/bad.yml", "changelog:\n  categories:\n    - title: No labels\n")
	wantStatus(t, f.send(http.MethodPost, alice, notes, `{"tag_name":"v9","configuration_file_path":".github/bad.yml"}`), http.StatusNotImplemented, "")
}
