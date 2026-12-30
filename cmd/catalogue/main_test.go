package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	bktwin "github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	npmtwin "github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// TestCataloguesAreCurrent: each is what the payloads and the seeds say now, and has every
// type that its twin's log takes.
func TestCataloguesAreCurrent(t *testing.T) {
	t.Parallel()
	docs, err := render("../..")
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 3 {
		t.Errorf("%d catalogues", len(docs))
	}
	for path, want := range docs {
		if got, err := os.ReadFile(filepath.Join("../..", path)); err != nil || string(got) != string(want) { //nolint:gosec // G304: the documents this writes
			t.Errorf("%s isn't what the payloads say (%v): run mise run gen", path, err)
		}
	}
	for path, all := range map[string][]projection.Module{
		"docs/events-github.md": domains.Modules(blob.InlineOnly{}), "docs/events-buildkite.md": bktwin.Modules(blob.InlineOnly{}), "docs/events-npm.md": npmtwin.Modules(nil),
	} {
		for _, d := range all {
			for _, p := range d.Payloads {
				if heading := "\n### `" + string(p.EventType()) + "`\n"; strings.Count(string(docs[path]), heading) != 1 {
					t.Errorf("%s doesn't have %s, once", path, p.EventType())
				}
			}
		}
	}
}

// TestRunNeedsTheRepository: it says so where there is no source to read.
func TestRunNeedsTheRepository(t *testing.T) {
	t.Parallel()
	if err := run(t.TempDir()); err == nil {
		t.Error("it wrote catalogues of a directory with no source")
	}
}
