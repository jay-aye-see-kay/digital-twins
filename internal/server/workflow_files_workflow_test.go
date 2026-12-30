package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestConsumerKeepsWorkflows: a backend that keeps an inventory of a repository's
// workflows reads the list again as people add, rename and delete workflow files over the
// API, and knows each by its ID. No file has run. Offline; the documentation is
// https://docs.github.com/en/rest/actions/workflows
func TestConsumerKeepsWorkflows(t *testing.T) { //nolint:funlen // one inventory, change by change
	t.Parallel()
	c := newLifecycleClient(t)
	var made struct {
		FullName string `json:"full_name"`
	}
	readerDecode(t, c.do(http.MethodPost, "/user/repos", `{"name":"pipelines","auto_init":true}`), http.StatusCreated, &made)
	if r := c.do(http.MethodPost, "/__control/clock", `{"advance":"1m"}`); r.status != http.StatusOK { // GitHub sets it up
		t.Fatalf("the clock: %d %s", r.status, r.body)
	}
	name := made.FullName
	repo := "/repos/" + name
	type workflow struct {
		ID                int64
		Name, Path, State string
		HTMLURL           string `json:"html_url"`
	}
	inventory := func() map[string]workflow {
		t.Helper()
		var page struct {
			TotalCount int `json:"total_count"`
			Workflows  []workflow
		}
		readerDecode(t, c.do(http.MethodGet, repo+"/actions/workflows?per_page=100", ""), http.StatusOK, &page)
		if len(page.Workflows) != page.TotalCount {
			t.Errorf("%d workflows of %d", len(page.Workflows), page.TotalCount)
		}
		out := map[string]workflow{}
		for _, w := range page.Workflows {
			out[strings.TrimPrefix(w.Path, ".github/workflows/")] = w
		}
		return out
	}
	shas := map[string]string{}
	write := func(method, file, text string) {
		t.Helper()
		body := map[string]string{"message": "Change " + file}
		if text != "" {
			body["content"] = base64.StdEncoding.EncodeToString([]byte(text))
		}
		if sha := shas[file]; sha != "" {
			body["sha"] = sha
		}
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := c.do(method, repo+"/contents/.github/workflows/"+file, string(b))
		var done struct{ Content *struct{ SHA string } }
		want := http.StatusOK
		if method == http.MethodPut && shas[file] == "" {
			want = http.StatusCreated
		}
		readerDecode(t, r, want, &done)
		shas[file] = ""
		if done.Content != nil {
			shas[file] = done.Content.SHA
		}
	}
	const release = "name: %s\non:\n  workflow_dispatch:\n  push:\n    tags: ['v*']\njobs:\n  ship:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@v6\n"
	was := inventory()
	write(http.MethodPut, "release.yml", fmt.Sprintf(release, "Release"))
	added := inventory()
	if w := added["release.yml"]; len(added) != len(was)+1 || w.Name != "Release" || w.State != "active" || w.HTMLURL != "https://github.com/"+name+"/blob/main/.github/workflows/release.yml" {
		t.Fatalf("a new file: %+v", added)
	}
	write(http.MethodPut, "release.yml", fmt.Sprintf(release, "Ship it"))
	if w := inventory()["release.yml"]; w.ID != added["release.yml"].ID || w.Name != "Ship it" {
		t.Errorf("a new name: %+v", w)
	}
	write(http.MethodDelete, "release.yml", "")
	write(http.MethodPut, "ship.yml", fmt.Sprintf(release, "Ship it"))
	moved := inventory()
	if old, now := moved["release.yml"], moved["ship.yml"]; old.State != "deleted" || now.State != "active" || now.ID == old.ID || now.Name != "Ship it" {
		t.Errorf("a new path: %+v, then %+v", old, now)
	}
	// Nothing ran: no tag was pushed, and nobody dispatched it.
	var one struct {
		TotalCount int `json:"total_count"`
	}
	readerDecode(t, c.do(http.MethodGet, repo+"/actions/workflows/ship.yml/runs", ""), http.StatusOK, &one)
	if one.TotalCount != 0 {
		t.Errorf("%d runs", one.TotalCount)
	}
}

// TestDisabledWorkflowFiles: a workflow that never ran is turned off by its file. It reads
// deleted while its file is gone, and off again, under its old ID, once it is back; both
// APIs say the same. Offline: the states are documented, which of them wins is believed
// (docs/actions.md, open question A31).
// https://docs.github.com/en/rest/actions/workflows#disable-a-workflow
func TestDisabledWorkflowFiles(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	var made struct {
		FullName string `json:"full_name"`
	}
	readerDecode(t, c.do(http.MethodPost, "/user/repos", `{"name":"tidied","auto_init":true}`), http.StatusCreated, &made)
	c.object(c.do(http.MethodPost, "/__control/clock", `{"advance":"1m"}`), http.StatusOK) // GitHub sets it up
	repo, file := "/repos/"+made.FullName, "/contents/.github/workflows/tidy.yml"
	flow := repo + "/actions/workflows/tidy.yml"
	content := base64.StdEncoding.EncodeToString([]byte("name: Tidy\non: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make tidy\n"))
	put := func() (sha string) {
		t.Helper()
		var done struct{ Content struct{ SHA string } }
		readerDecode(t, c.do(http.MethodPut, repo+file, `{"message":"Tidy","content":"`+content+`","branch":"main"}`), http.StatusCreated, &done)
		return done.Content.SHA
	}
	var id int64
	state := func(want string) {
		t.Helper()
		var w struct {
			ID        int64
			NodeID    string `json:"node_id"`
			State     string
			DeletedAt *string `json:"deleted_at"`
		}
		readerDecode(t, c.do(http.MethodGet, flow, ""), http.StatusOK, &w)
		var data struct{ Node struct{ State string } }
		c.graphql(fmt.Sprintf(`{ node(id: %q) { ... on Workflow { state } } }`, w.NodeID), &data)
		if w.State != want || data.Node.State != strings.ToUpper(want) || (w.DeletedAt != nil) != (want == "deleted") || id != 0 && w.ID != id {
			t.Errorf("%+v, and %s over GraphQL, want %s", w, data.Node.State, want)
		}
		id = w.ID
	}
	turn := func(way string, status int) {
		t.Helper()
		if r := c.do(http.MethodPut, flow+"/"+way, ""); r.status != status {
			t.Fatalf("%s: %d %s", way, r.status, r.body)
		}
	}
	sha := put()
	state("active")
	turn("disable", http.StatusNoContent)
	state("disabled_manually")
	if r := c.do(http.MethodDelete, repo+file, `{"message":"Gone","sha":"`+sha+`","branch":"main"}`); r.status != http.StatusOK {
		t.Fatalf("delete: %d %s", r.status, r.body)
	}
	state("deleted")
	turn("enable", http.StatusNotImplemented)
	turn("disable", http.StatusNotImplemented)
	put()
	state("disabled_manually")
	turn("enable", http.StatusNoContent)
	state("active")
}
