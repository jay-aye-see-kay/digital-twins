package prproj_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
)

// TestViewedFiles: a changed file's viewed state is the viewer's own (card
// 125): VIEWED at the blob marked, DISMISSED once a push changes the file,
// UNVIEWED never marked or taken back (believed, from FileViewedState).
// In the story, carol marks greet.go and README.md and takes README.md back,
// erin marks README.md, then bob's push changes greet.go.
func TestViewedFiles(t *testing.T) {
	t.Parallel()
	events, err := prtest.Story(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	w.replay(events, nil)
	r := prproj.NewReader(w.proj, orgproj.NewReader(w.proj))
	ctx := t.Context()
	p := mustPull(t, r, "alice", "acme/api", 1)
	for _, c := range []struct {
		viewer prproj.Viewer
		want   map[string]string
	}{
		{"carol", map[string]string{"greet.go": "DISMISSED", "README.md": "UNVIEWED"}},
		{"erin", map[string]string{"greet.go": "UNVIEWED", "README.md": "VIEWED"}},
		{"alice", map[string]string{"greet.go": "UNVIEWED", "README.md": "UNVIEWED"}},
		{"", map[string]string{"greet.go": "UNVIEWED", "README.md": "UNVIEWED"}},
	} {
		files := must(r.Files(ctx, c.viewer, p.ID, projection.PageArgs{Size: 100}))(t)
		if len(files.Items) != len(c.want) {
			t.Fatalf("%q: %d files, want %d", c.viewer, len(files.Items), len(c.want))
		}
		for _, f := range files.Items {
			if f.ViewedState != c.want[f.Path] {
				t.Errorf("%q's %s: %s, want %s", c.viewer, f.Path, f.ViewedState, c.want[f.Path])
			}
			at, err := r.FileAt(ctx, c.viewer, p.ID, f.Path)
			if err != nil || at != f {
				t.Errorf("%q's FileAt(%s) = %+v, %v; want %+v", c.viewer, f.Path, at, err, f)
			}
		}
	}
	if _, err := r.FileAt(ctx, "carol", p.ID, "nope.go"); err == nil {
		t.Error("FileAt of a path that isn't a changed file: no error")
	}
}
