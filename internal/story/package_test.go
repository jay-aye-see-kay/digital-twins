package story_test

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// pushes are the images a story pushed.
func pushes(t *testing.T, w *story.World) []pkgdomain.ContainerManifestPushed {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	var out []pkgdomain.ContainerManifestPushed
	for _, ev := range events {
		if p, ok := ev.Payload.(pkgdomain.ContainerManifestPushed); ok {
			out = append(out, p)
		}
	}
	return out
}

// An image's digest is a function of its parts: these are literals, so that a
// change of Go, of image-spec or of the builder that moves one is noticed. It
// would move every digest in the packages story too.
func TestImageDigestsNeverChange(t *testing.T) {
	t.Parallel()
	w := acmeWithAPI()
	web := w.Repo("acme/api").By("alice").Package("web")
	amd := web.Image("1.0", story.File("bin/web", "amd64\n"))
	arm := web.Image("", story.File("bin/web", "arm64\n"), story.Platform("linux/arm/v7"), story.Label(v1.AnnotationLicenses, "MIT"))
	index := web.Index("1.0", amd, arm)
	w.Wait(time.Hour)
	again := web.Image("again", story.File("bin/web", "amd64\n"))
	w.Check(t)

	for name, tt := range map[string]struct {
		image *story.Image
		want  string
	}{
		"image":              {amd, "sha256:2826b631fd67503bf28ad11bb925a8730269e526c444696007fe48e8a7135ad8"},
		"another platform's": {arm, "sha256:43f17b5fa397528c50194756504baa2907c1fdcf5b4d6a1b20330619803aa53b"},
		"index":              {index, "sha256:60d8100fbf1ffc4d0292c5893a5b38eb49e1119d1deb84bb191ea8add5086fd3"},
		"an hour later":      {again, "sha256:2826b631fd67503bf28ad11bb925a8730269e526c444696007fe48e8a7135ad8"},
	} {
		if got := tt.image.Digest().String(); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}

// What a client reads out of an image: its config, and the files in its layers.
func TestImageContents(t *testing.T) {
	t.Parallel()
	w := acmeWithAPI()
	web := w.Repo("acme/api").By("alice").Package("web")
	shared := story.File("etc/base", "base\n")
	arm := web.Image("1", shared, story.File("bin/web", "web\n"), shared, story.Platform("linux/arm64"), story.Label("a", "b"))
	other := web.Image("", shared)
	web.Index("2", arm, other)
	web.Tag("latest", arm)
	w.Check(t)

	got := pushes(t, w)
	if len(got) != 4 {
		t.Fatalf("%d pushes, want one a step", len(got))
	}
	if p := got[0]; p.Package != "acme/api/web" || p.Tag != "1" || len(p.Layers) != 3 {
		t.Errorf("pushed %s:%s with %d blobs, want acme/api/web:1 with a config and two layers, one there twice", p.Package, p.Tag, len(p.Layers))
	}
	var m v1.Manifest
	decode(t, got[0].Manifest.Data, &m)
	var config v1.Image
	decode(t, got[0].Layers[0].Data, &config)
	if len(m.Layers) != 3 || m.Layers[0].Digest != m.Layers[2].Digest || len(config.RootFS.DiffIDs) != 3 || config.RootFS.DiffIDs[1] != m.Layers[1].Digest {
		t.Errorf("layers %+v, diff IDs %v", m.Layers, config.RootFS.DiffIDs)
	}
	if config.OS != "linux" || config.Architecture != "arm64" || config.Config.Labels["a"] != "b" || config.Config.Labels[v1.AnnotationSource] != "https://github.com/acme/api" {
		t.Errorf("config %+v", config)
	}
	r := tar.NewReader(bytes.NewReader(got[0].Layers[2].Data))
	h, err := r.Next()
	if err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(r); err != nil || h.Name != "bin/web" || string(data) != "web\n" || !h.ModTime.Equal(time.Unix(0, 0)) {
		t.Errorf("%s of %s: %q, %v", h.Name, h.ModTime, data, err)
	}
	if got[0].Layers[1].Digest != got[1].Layers[1].Digest {
		t.Error("images with the same file don't share its layer")
	}
	var index v1.Index
	decode(t, got[2].Manifest.Data, &index)
	if len(index.Manifests) != 2 || index.Manifests[0].Digest != arm.Digest() || index.Manifests[0].Platform.Architecture != "arm64" || index.Manifests[1].Platform.Architecture != "amd64" {
		t.Errorf("index %+v", index.Manifests)
	}
	if p := got[3]; p.Tag != "latest" || p.Manifest.Digest != arm.Digest() {
		t.Errorf("latest is on %s, want %s", p.Manifest.Digest, arm.Digest())
	}
}

func decode(t *testing.T, data []byte, into any) {
	t.Helper()
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatal(err)
	}
}

func TestImageRefusals(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		tell func(w *story.World)
		want error
	}{
		"no actor":       {func(w *story.World) { w.Package("acme/web").Image("1") }, eventlog.ErrInvalid},
		"a bad platform": {func(w *story.World) { w.Package("acme/web").By("alice").Image("1", story.Platform("arm64")) }, story.ErrStory},
		"a path too long": {func(w *story.World) {
			w.Package("acme/web").By("alice").Image("1", story.File(strings.Repeat("a", 300), ""))
		}, story.ErrStory},
		"a file too large": {func(w *story.World) {
			w.Package("acme/web").By("alice").Image("1", story.File("a", strings.Repeat("a", blob.InlineMax)))
		}, blob.ErrMissing},
		"another package's image in an index": {func(w *story.World) {
			w.Package("acme/web").By("alice").Index("1", w.Package("acme/tool").By("alice").Image("1"))
		}, pkgdomain.ErrManifestUnknown},
	} {
		w := acmeWithAPI()
		tt.tell(w)
		if err := w.Err(); !errors.Is(err, story.ErrStory) || !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
}

// Each step of a package's settings is one event, by whoever the handle acts as.
func TestPackageSettings(t *testing.T) {
	t.Parallel()
	w := acmeWithAPI()
	web := w.Package("acme/web").By("alice")
	first := web.Image("1")
	web.Image("2", story.File("a", "a"))
	before, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	web.Internal().Private().Grant("alice", pkgdomain.RoleWrite).Revoke("alice").Public()
	api := w.Repo("acme/api").By("alice").Package("api")
	api.Image("1")
	api.Inherit(false).Inherit(true)
	web.DeleteVersion(first).RestoreVersion(first).Delete().Restore().Downloads(first, 5001)
	w.Check(t)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(events)-len(before))
	for _, ev := range events[len(before):] {
		got = append(got, string(ev.Type()))
	}
	const visibility, inheritance = "package_visibility_changed", "package_inheritance_changed"
	want := strings.Join([]string{
		visibility, visibility, "package_access_granted", "package_access_removed", visibility,
		"container_manifest_pushed", inheritance, inheritance,
		"package_version_deleted", "package_version_restored", "package_deleted", "package_restored", "package_downloads_recorded",
	}, " ")
	if strings.Join(got, " ") != want {
		t.Errorf("told %s, want %s", strings.Join(got, " "), want)
	}
}
