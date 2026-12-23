package story_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// publishes are the npm versions a story published.
func publishes(t *testing.T, w *story.World) []pkgdomain.NPMVersionPublished {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	var out []pkgdomain.NPMVersionPublished
	for _, ev := range events {
		if p, ok := ev.Payload.(pkgdomain.NPMVersionPublished); ok {
			out = append(out, p)
		}
	}
	return out
}

// A tarball is a function of its parts, whenever it is published: the digest is a
// literal, so that a change of Go or of the builder that moves it is noticed. It
// would move the packages story's, and each integrity that a lockfile has.
func TestNPMTarballs(t *testing.T) {
	t.Parallel()
	w := acmeWithAPI()
	web := w.Repo("acme/api").By("alice").NPM("web")
	long := strings.Repeat("more than one of gzip's blocks holds\n", 1000)
	tell := func(version string) {
		web.Publish(version, story.NPMField("main", "index.js"), story.NPMFile("index.js", "module.exports = 1\n"), story.NPMFile("lib/long.txt", long))
	}
	tell("1.0.0")
	w.Wait(time.Hour)
	web.Delete()
	again := acmeWithAPI()
	again.Repo("acme/api").By("alice").NPM("web").Publish(
		"1.0.0", story.NPMTag("next"), story.NPMField("main", "index.js"), story.NPMFile("index.js", "module.exports = 1\n"), story.NPMFile("lib/long.txt", long),
	)
	w.Check(t)
	again.Check(t)

	p := publishes(t, w)[0]
	if want := "sha256:9e3ad336797eea5b6120e6d5c376b25f5a5373f5c1d9868cd1638866f1f16657"; p.Tarball.Digest.String() != want {
		t.Errorf("the tarball is %s, want %s", p.Tarball.Digest, want)
	}
	other := publishes(t, again)[0]
	if other.Tarball.Digest != p.Tarball.Digest || strings.Join(p.Tags, " ") != "latest" || strings.Join(other.Tags, " ") != "next" {
		t.Errorf("told again: %s as %v, and %s as %v", p.Tarball.Digest, p.Tags, other.Tarball.Digest, other.Tags)
	}
	contents, err := pkgdomain.ReadNPM(p.Package, p.Version, p.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if source, _ := contents.SourceRepo(); p.Package != "@acme/web" || source != "acme/api" {
		t.Errorf("%s from %q", p.Package, source)
	}

	files := untar(t, p.Tarball.Data)
	if len(files) != 3 || files["package/index.js"] != "module.exports = 1\n" || files["package/lib/long.txt"] != long {
		t.Errorf("%d files, and index.js is %q", len(files), files["package/index.js"])
	}
	if got := files["package/package.json"]; !strings.HasPrefix(got, `{"name":"@acme/web","version":"1.0.0","main":"index.js"`) {
		t.Errorf("package.json %s", got)
	}
}

// untar is the files in a tarball, by their names.
func untar(t *testing.T, tarball []byte) map[string]string {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for r := tar.NewReader(z); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name] = string(data)
	}
	if err := z.Close(); err != nil { // the checksum is right
		t.Fatal(err)
	}
	return files
}

func TestNPMRefusals(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		tell func(p *story.NPM)
		want error
	}{
		"no actor":          {func(p *story.NPM) { p.By("").Publish("1.0.0") }, eventlog.ErrInvalid},
		"a field of no use": {func(p *story.NPM) { p.Publish("1.0.0", story.NPMField("x", func() {})) }, story.ErrStory},
		"a path too long":   {func(p *story.NPM) { p.Publish("1.0.0", story.NPMFile(strings.Repeat("a", 300), "")) }, story.ErrStory},
		"a file too large":  {func(p *story.NPM) { p.Publish("1.0.0", story.NPMFile("a", strings.Repeat("a", blob.InlineMax))) }, blob.ErrMissing},
		"twice":             {func(p *story.NPM) { p.Publish("1.0.0").Publish("1.0.0") }, eventlog.ErrExists},
	} {
		w := acmeWithAPI()
		tt.tell(w.NPM("@acme/web").By("alice"))
		if err := w.Err(); !errors.Is(err, story.ErrStory) || !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
}

// Each step is one event, by whoever the handle acts as.
func TestNPMSteps(t *testing.T) {
	t.Parallel()
	w := acmeWithAPI()
	before, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	w.NPM("@acme/web").By("alice").Publish("1.0.0").Publish("1.1.0").Tag("old", "1.0.0").Untag("old").
		DeleteVersion("1.0.0").RestoreVersion("1.0.0").Downloads("1.0.0", 7).Internal().Grant("alice", pkgdomain.RoleRead).Delete().Restore()
	w.Check(t)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(events)-len(before))
	for _, ev := range events[len(before):] {
		got = append(got, string(ev.Type()))
	}
	const published = "npm_version_published"
	want := []string{
		published, published, "npm_tag_set", "npm_tag_removed", "package_version_deleted", "package_version_restored",
		"package_downloads_recorded", "package_visibility_changed", "package_access_granted", "package_deleted", "package_restored",
	}
	if !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
}
