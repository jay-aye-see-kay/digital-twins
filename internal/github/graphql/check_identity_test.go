package graphql

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

func TestCheckAnnotationFullDatabaseID(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	// Identical annotations are distinct objects, within a single batch as
	// well as across successive batches and different runs.
	const annotation = `{"path":"config.yml","start_line":1,"end_line":1,"annotation_level":"notice","message":"Review config"}`
	const report = `"output":{"title":"CI","summary":"Review","annotations":[` + annotation + `,` + annotation + `]}`
	checkRun(f, "acme/api", head, "build", ","+report)
	build := buildRunID(f)
	read := func() map[string][]string {
		t.Helper()
		r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun {
			name annotations(first: 10) { nodes { fullDatabaseId } } } } } } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("read annotations: %s", r.Raw)
		}
		runs := arr(obj(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["statusCheckRollup"])["contexts"])["nodes"])
		out := map[string][]string{}
		for _, n := range runs {
			run := obj(n)
			for _, a := range arr(obj(run["annotations"])["nodes"]) {
				id := str(obj(a)["fullDatabaseId"])
				if v, err := strconv.ParseInt(id, 10, 64); err != nil || v <= 0 {
					t.Fatalf("expected a positive BigInt string, got %v", obj(a)["fullDatabaseId"])
				}
				name := str(run["name"])
				out[name] = append(out[name], id)
			}
		}
		return out
	}
	before := read()["build"]
	if len(before) != 2 {
		t.Fatalf("initial build annotations: %v", before)
	}
	f.append(eventlog.By("acme-ci[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: build, Output: &prdomain.CheckOutput{Title: new("CI"), Summary: new("Review"), Annotations: []prdomain.CheckAnnotation{{Path: "config.yml", StartLine: 1, EndLine: 1, Level: prdomain.AnnotationNotice, Message: "Review config"}, {Path: "config.yml", StartLine: 1, EndLine: 1, Level: prdomain.AnnotationNotice, Message: "Review config"}}}}))
	checkRun(f, "acme/api", head, "lint", ","+report)
	after := read()
	if len(after["build"]) != 4 || len(after["lint"]) != 2 {
		t.Fatalf("expected four build and two lint annotations, got %v", after)
	}
	if !slices.Equal(after["build"][:len(before)], before) {
		t.Errorf("appending a batch changed existing IDs: before %v, after %v", before, after["build"])
	}
	seen := map[string]bool{}
	for _, name := range []string{"build", "lint"} {
		for _, id := range after[name] {
			if seen[id] {
				t.Errorf("duplicate annotation ID %s: %v", id, after)
			}
			seen[id] = true
		}
	}
}

func TestCheckSuiteWebLinks(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"success"`)
	build := buildRunID(f)
	r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun {
		databaseId checkSuite { id databaseId url resourcePath } } } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("read suite via run: %s", r.Raw)
	}
	runs := arr(obj(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["statusCheckRollup"])["contexts"])["nodes"])
	var suite map[string]any
	for _, n := range runs {
		if num(obj(n)["databaseId"]) == float64(build) {
			suite = obj(obj(n)["checkSuite"])
			break
		}
	}
	if suite == nil {
		t.Fatalf("no suite for build: %s", r.Raw)
	}
	id, databaseID := str(suite["id"]), int64(num(suite["databaseId"]))
	if id == "" || databaseID <= 0 {
		t.Fatalf("suite has no IDs: %v", suite)
	}
	path := fmt.Sprintf("/acme/api/commit/%s/checks?check_suite_id=%d", head, databaseID)
	want := fmt.Sprintf(`{"id":%q,"url":%q,"resourcePath":%q}`, id, "https://github.com"+path, path)
	delete(suite, "databaseId")
	reply{Data: suite}.wantData(t, want)
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on CheckSuite { id url resourcePath } } }`, id)).
		want(t, `{"node":`+want+`}`)
	// A check suite read from the commit has the same links.
	r = f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) {
		... on Commit { checkSuites(first: 100) { nodes { id url resourcePath } } } } } }`, head))
	if len(r.Errors) != 0 {
		t.Fatalf("read suites via commit: %s", r.Raw)
	}
	for _, n := range arr(obj(obj(obj(obj(r.Data)["repository"])["object"])["checkSuites"])["nodes"]) {
		if str(obj(n)["id"]) == id {
			reply{Data: n}.wantData(t, want)
			return
		}
	}
	t.Errorf("commit list is missing suite %s: %s", id, r.Raw)
}
