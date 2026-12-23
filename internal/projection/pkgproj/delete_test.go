package pkgproj_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestDeletedAndRestored: what is deleted is in no read but those of deleted
// versions, and a restore brings it back as it was. The domain and the projection
// agree on who may do what after each step.
func TestDeletedAndRestored(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	a, kind, ctx := newAccessWorld(t), pkgdomain.Container, t.Context()
	const name = "acme/web"
	web := mustName(t, name)
	shared, own := []byte("shared"), []byte("own")
	one := pkgtest.Image(name, "1", nil, shared, own)
	a.do(world.Alice, one)
	one.Tag = "latest"
	a.do(world.Alice, one)
	a.do(world.Alice, pkgtest.Image(name, "2", nil, shared))
	a.do(world.Alice, pkgdomain.PackageAccessGranted{Kind: kind, Package: name, User: world.Tom, Role: pkgdomain.RoleAdmin})
	version := one.Manifest.Digest.String()

	versions := func(list func() (projection.Paged[pkgproj.Version], error)) string {
		t.Helper()
		page, err := list()
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		for _, v := range page.Items {
			fmt.Fprint(&out, v.Tags)
		}
		return out.String()
	}
	want := func(when, live, deleted string) {
		t.Helper()
		all := projection.PageArgs{Size: 9}
		if got := versions(func() (projection.Paged[pkgproj.Version], error) {
			return a.reader.Versions(ctx, world.Alice, web, all)
		}); got != live {
			t.Errorf("%s: versions %s, want %s", when, got, live)
		}
		if got := versions(func() (projection.Paged[pkgproj.Version], error) {
			return a.reader.DeletedVersions(ctx, world.Alice, web, all)
		}); got != deleted {
			t.Errorf("%s: deleted %s, want %s", when, got, deleted)
		}
	}
	was, err := a.reader.VersionByName(ctx, world.Alice, web, version)
	if err != nil {
		t.Fatal(err)
	}
	pkg := a.pkg("web")

	// A version.
	remove := pkgdomain.PackageVersionDeleted{Kind: kind, Package: name, Version: version}
	restore := pkgdomain.PackageVersionRestored{Kind: kind, Package: name, Version: version}
	a.do(world.Tom, remove)
	want("deleted", "[2]", "[1 latest]")
	if p := a.pkg("web"); p.Versions != 1 || !p.UpdatedAt.Equal(pkg.UpdatedAt) {
		t.Errorf("the package has %+v", p)
	}
	_, byID := a.reader.VersionByID(ctx, world.Alice, web, was.ID)
	_, byName := a.reader.VersionByName(ctx, world.Alice, web, version)
	_, byTag := a.reader.VersionByTag(ctx, world.Alice, web, "latest")
	_, itsBlob := a.reader.Blob(ctx, world.Alice, web, digest.FromBytes(own))
	for what, err := range map[string]error{"by its ID": byID, "by its name": byName, "by its tag": byTag, "its blob": itsBlob} {
		if !errors.Is(err, pkgproj.ErrNotFound) {
			t.Errorf("a deleted version %s: %v", what, err)
		}
	}
	if _, err := a.reader.Blob(ctx, world.Alice, web, digest.FromBytes(shared)); err != nil {
		t.Errorf("a blob another version names: %v", err)
	}
	tags, _, err := a.reader.Tags(ctx, world.Alice, web, "", -1)
	if err != nil || len(tags) != 1 || tags[0].Name != "2" {
		t.Errorf("tags %v, %v", tags, err)
	}
	if v, err := a.reader.DeletedVersionByID(ctx, world.Alice, web, was.ID); err != nil || v.DeletedAt == nil || !v.DeletedAt.Equal(a.now) || !v.Restorable {
		t.Errorf("deleted %+v, %v", v, err)
	}
	a.do(world.Alice, restore)
	want("restored", "[2][1 latest]", "")
	if v, err := a.reader.VersionByTag(ctx, world.Alice, web, "latest"); err != nil || v.ID != was.ID || !slices.Equal(v.Tags, was.Tags) || !v.UpdatedAt.Equal(was.UpdatedAt) || v.DeletedAt != nil {
		t.Errorf("restored %+v, %v, want %+v", v, err, was)
	}

	// The package, with its grants. Its name is dana's to take, and tom's and
	// alice's to want back.
	a.do(world.Tom, remove)
	a.do(world.Alice, pkgdomain.PackageDeleted{Kind: kind, Package: name})
	if _, err := a.reader.Package(ctx, world.Alice, web); !errors.Is(err, pkgproj.ErrNotFound) {
		t.Errorf("a deleted package: %v", err)
	}
	page, err := a.reader.Packages(ctx, world.Owner, world.Org, pkgproj.PackageQuery{Page: projection.PageArgs{Size: 9}})
	if err != nil || page.Total != 0 {
		t.Errorf("acme's packages: %+v, %v", page, err)
	}
	a.do(world.Tom, pkgdomain.PackageRestored{Kind: kind, Package: name})
	if got := a.pkg("web"); got.ID != pkg.ID || got.Versions != 1 || a.pkgs.RoleOf(world.Tom, web) != pkgdomain.RoleAdmin {
		t.Errorf("restored %+v", got)
	}
	want("the package restored", "[2]", "[1 latest]")
	a.do(world.Alice, pkgdomain.PackageDeleted{Kind: kind, Package: name})
	a.do(world.Dana, one)
	if got := a.pkg("web"); got.ID == pkg.ID || got.Publisher.Login != world.Dana {
		t.Errorf("another package of the name: %+v", got)
	}
	a.do(world.Dana, pkgdomain.PackageDeleted{Kind: kind, Package: name})
	a.refused(world.Dana, pkgdomain.PackageRestored{Kind: kind, Package: name}, pkgdomain.ErrDeclined)

	// Time takes away what was deleted.
	a.now = a.now.Add(pkgdomain.RestoreWindow + time.Second)
	a.refused(world.Dana, pkgdomain.PackageRestored{Kind: kind, Package: name}, pkgdomain.ErrDeclined)
	a.checkReplay()
}

// TestDeletedVersionsExpire by the read clock, with no event.
func TestDeletedVersionsExpire(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	web, ids := w.pushed(nil)
	name := func(i int) string {
		t.Helper()
		v, err := w.reader.VersionByID(t.Context(), "alice", web, ids[i])
		if err != nil {
			t.Fatal(err)
		}
		return v.Name
	}
	w.do(pkgdomain.PackageVersionDeleted{Kind: pkgdomain.Container, Package: "acme/web", Version: name(0)})
	for after, want := range map[time.Duration]int{pkgdomain.RestoreWindow: 1, pkgdomain.RestoreWindow + time.Second: 0} {
		at := w.now
		w.now = at.Add(after)
		page, err := w.reader.DeletedVersions(t.Context(), "alice", web, projection.PageArgs{Size: 9})
		v, byID := w.reader.DeletedVersionByID(t.Context(), "alice", web, ids[0])
		if err != nil || page.Total != want || byID != nil || v.Restorable != (want == 1) {
			t.Errorf("after %s: %d deleted, restorable %t, %v %v", after, page.Total, v.Restorable, err, byID)
		}
		w.now = at
	}
	// The same digest twice: each is restored by its ID.
	again := pkgtest.Image("acme/web", "z", nil, nil, []byte("b"))
	second := w.do(again).Seq
	w.do(pkgdomain.PackageVersionDeleted{Kind: pkgdomain.Container, Package: "acme/web", Version: again.Manifest.Digest.String()})
	w.do(pkgdomain.PackageVersionRestored{Kind: pkgdomain.Container, Package: "acme/web", Version: again.Manifest.Digest.String(), VersionID: ids[0]})
	if v, err := w.reader.VersionByTag(t.Context(), "alice", web, "b"); err != nil || v.ID != ids[0] || second == ids[0] {
		t.Errorf("restored by its ID: %+v, %v", v, err)
	}
	w.checkReplay()
}
