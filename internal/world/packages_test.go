package world_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// packageSays is a package as docs/base-world.md#packages has it: its linked
// repository, and each version's tags, newest first.
func packageSays(ctx context.Context, tw *twintest.Twin, owner orgproj.Viewer, name string) (string, error) {
	n, err := pkgdomain.ParseName(pkgdomain.Container, name)
	if err != nil {
		return "", err //nolint:wrapcheck // for the test to report
	}
	p, err := tw.Packages().Package(ctx, owner, n)
	if err != nil {
		return "", err //nolint:wrapcheck // for the test to report
	}
	versions, err := tw.Packages().Versions(ctx, owner, n, projection.PageArgs{Size: 10})
	if err != nil {
		return "", err //nolint:wrapcheck // for the test to report
	}
	var out []string
	for _, v := range versions.Items {
		kind := "image"
		if strings.Contains(v.Container.MediaType, "index") {
			kind = "index"
		}
		out = append(out, fmt.Sprintf("%s %v", kind, v.Tags))
	}
	return fmt.Sprintf("linked %v: %s", p.RepoID != nil, strings.Join(out, ", ")), nil
}

// readers are the viewers of the base world that can read a package, nobody
// ("anonymous") among them.
func readers(ctx context.Context, tw *twintest.Twin, kind pkgdomain.Kind, name string) (string, error) {
	n, err := pkgdomain.ParseName(kind, name)
	if err != nil {
		return "", err //nolint:wrapcheck // for the test to report
	}
	var out []string
	for _, v := range world.Viewers() {
		if v.Login == world.AppBot {
			continue // it has no packages permission
		}
		switch _, err := tw.Packages().Package(ctx, orgproj.Viewer(v.Login), n); {
		case err == nil:
			out = append(out, cmp.Or(v.Login, "anonymous"))
		case !errors.Is(err, pkgproj.ErrNotFound):
			return "", err //nolint:wrapcheck // for the test to report
		}
	}
	return strings.Join(out, " "), nil
}

// packagesTwin is a twin of the committed seed alone, with no blobs beside it.
func packagesTwin(t *testing.T) *twintest.Twin {
	t.Helper()
	seed, err := world.StoryJSONL(world.StoryPackages)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(afterStories(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return tw
}

// TestPackagesStory is what the packages story holds, as each package's owner
// reads it, and who else can, from the committed seed alone: every blob is in it.
func TestPackagesStory(t *testing.T) {
	t.Parallel()
	tw := packagesTwin(t)
	if err := tw.Exclusive(func() error {
		for _, c := range []struct {
			name  string
			owner orgproj.Viewer
			want  string
			read  string
		}{
			{world.PackageServer, world.Owner, "linked true: image [1.1 latest nightly], image [], image [1.0]", "owen alice bob dana mia tom"},
			{world.PackageSigner, world.Owner, "linked false: image [1.0]", "owen dana"},
			{world.PackageCLI, world.Owner, "linked false: index [1.0 latest], image [], image []", "owen alice bob dana mia tom carol dave erin frank anonymous"},
			{world.PackageShell, world.Frank, "linked false: image [latest]", "frank"},
			{world.PackageHandbook, world.Owner, "linked false: image [1.0]", "owen alice bob dana mia tom"},
		} {
			if got, err := packageSays(t.Context(), tw, c.owner, c.name); err != nil || got != c.want {
				t.Errorf("%s: %s, %v, want %s", c.name, got, err, c.want)
			}
			if got, err := readers(t.Context(), tw, pkgdomain.Container, c.name); err != nil || got != c.read {
				t.Errorf("%s is read by %s, %v, want %s", c.name, got, err, c.read)
			}
		}
		server := pkgdomain.Name{Kind: pkgdomain.Container, Owner: world.Org, Name: "depot/server"}
		v, err := tw.Packages().VersionByTag(t.Context(), world.Owner, server, "latest")
		if err != nil {
			return err //nolint:wrapcheck // for the test to report
		}
		// A literal, so a change to the story's images is noticed.
		if want := "sha256:9d7fb5bc03dff2a4c000a2beea16b0c946617f70868390ed0868946470560182"; v.Name != want || v.Description == nil || *v.Description != "The depot's server" || v.License == nil || *v.License != "MIT" {
			t.Errorf("latest: %+v, want %s", v, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Every blob is inline, so the story is one file.
func TestPackagesStoryIsOneFile(t *testing.T) {
	t.Parallel()
	w, err := world.Tell(world.StoryPackages)
	if err != nil {
		t.Fatal(err)
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, ev := range events {
		if p, ok := ev.Payload.(blob.Namer); ok {
			named++
			if slices.ContainsFunc(p.Blobs(), func(r blob.Ref) bool { return len(r.Data) == 0 }) {
				t.Errorf("event %d names a blob that isn't in it", ev.Seq)
			}
		}
	}
	if named == 0 {
		t.Error("no event names a blob")
	}
}
