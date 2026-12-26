package pkgproj_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgnpm"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestNPMStory: versions, tags that move, a deletion and its undoing, as each
// event leaves them, with the domain and the projection asked after each.
func TestNPMStory(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	a, ctx := newAccessWorld(t), t.Context()
	const name = "@acme/web"
	web := mustName(t, name)
	packument := func() pkgproj.Packument {
		t.Helper()
		p, err := a.reader.Packument(ctx, world.Owner, web)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	tags := func(when, want string) {
		t.Helper()
		all := packument().Tags
		got := make([]string, 0, len(all))
		for _, tag := range all {
			got = append(got, tag.Name+"="+tag.Version)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: tags %v, want %s", when, got, want)
		}
	}
	updated := func(when, version string, pkg, itself bool) {
		t.Helper()
		v, err := a.reader.VersionByName(ctx, world.Alice, web, version)
		if err != nil {
			t.Fatal(err)
		}
		if p := packument().Package; p.UpdatedAt.Equal(a.now) != pkg || v.UpdatedAt.Equal(a.now) != itself {
			t.Errorf("%s at %s: the package was updated at %s, and %s at %s", when, a.now, p.UpdatedAt, version, v.UpdatedAt)
		}
	}

	first, err := pkgnpm.Package{Name: name, Version: "1.0.0", Fields: []pkgnpm.Field{
		{Key: "description", Value: "<The> web"}, {Key: "license", Value: "MIT"}, {Key: "dependencies", Value: map[string]string{"left-pad": "^1.0.0"}},
	}}.Publish("next")
	if err != nil {
		t.Fatal(err)
	}
	a.do(world.Alice, first)
	published := a.now
	tags("the first, as next", "latest=1.0.0 next=1.0.0")
	a.do(world.Alice, pkgtest.NPM(name, "1.1.0", "https://github.com/acme/none", "b", "next"))
	tags("another, as next", "latest=1.0.0 next=1.1.0")
	updated("a publish", "1.1.0", true, true)
	updated("a publish", "1.0.0", true, false)

	p := packument()
	if p.Package.Kind != pkgdomain.NPM || p.Package.Name != "web" || p.Package.FullName() != web || p.Package.Visibility != pkgproj.Private ||
		p.Package.RepoID != nil || p.Package.Versions != 2 || p.Package.Publisher.Login != world.Alice {
		t.Errorf("package %+v", p.Package)
	}
	if len(p.Versions) != 2 || p.Versions[0].Name != "1.0.0" || p.Versions[1].Name != "1.1.0" {
		t.Fatalf("versions %+v", p.Versions)
	}
	one := p.Versions[0]
	var sent, kept any
	if err := errors.Join(json.Unmarshal(first.Manifest, &sent), json.Unmarshal(one.Manifest, &kept)); err != nil || !reflect.DeepEqual(sent, kept) {
		t.Errorf("manifest %s, want %s, %v", one.Manifest, first.Manifest, err)
	}
	if !one.PublishedAt.Equal(published) || one.Publisher.Login != world.Alice || one.Tarball.Digest != first.Tarball.Digest || one.Tarball.Size != first.Tarball.Size {
		t.Errorf("version %+v", one)
	}
	v, err := a.reader.VersionByTag(ctx, world.Alice, web, "latest")
	if err != nil || v.Name != "1.0.0" || v.Container != nil || v.NPM == nil || *v.NPM != one.Tarball ||
		v.Description == nil || *v.Description != "<The> web" || v.License == nil || *v.License != "MIT" || !slices.Equal(v.Tags, []string{"latest"}) {
		t.Errorf("version by its tag %+v, %v", v, err)
	}

	a.do(world.Alice, pkgdomain.NPMTagSet{Package: name, Tag: "latest", Version: "1.1.0"})
	tags("latest moved", "latest=1.1.0 next=1.1.0")
	updated("a tag", "1.1.0", true, true)
	updated("a tag", "1.0.0", true, false)
	a.do(world.Alice, pkgdomain.NPMTagSet{Package: name, Tag: "latest", Version: "1.1.0"})
	updated("a tag as it was", "1.1.0", false, false)
	a.do(world.Alice, pkgdomain.NPMTagRemoved{Package: name, Tag: "next"})
	tags("next removed", "latest=1.1.0")
	updated("a tag removed", "1.1.0", true, false)

	a.do(world.Alice, pkgdomain.NPMTagSet{Package: name, Tag: "old", Version: "1.0.0"})
	a.do(world.Alice, pkgdomain.PackageVersionDeleted{Kind: pkgdomain.NPM, Package: name, Version: "1.0.0"})
	tags("a version deleted", "latest=1.1.0")
	if got := packument().Versions; len(got) != 1 || got[0].Name != "1.1.0" {
		t.Errorf("versions after a delete: %+v", got)
	}
	a.do(world.Alice, pkgdomain.PackageVersionRestored{Kind: pkgdomain.NPM, Package: name, Version: "1.0.0"})
	tags("and restored", "latest=1.1.0 old=1.0.0")
	a.do(world.Alice, pkgdomain.PackageDeleted{Kind: pkgdomain.NPM, Package: name})
	a.do(world.Dana, pkgtest.NPM(name, "9.0.0", "", "dana's"))
	tags("another package of the name", "latest=9.0.0")

	for what, n := range map[string]pkgdomain.Name{"no package": mustName(t, "@acme/none"), "a container": {Kind: pkgdomain.Container, Owner: "acme", Name: "web"}} {
		if _, err := a.reader.Packument(ctx, world.Alice, n); !errors.Is(err, pkgproj.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := a.reader.Packument(ctx, world.Bob, web); !errors.Is(err, pkgproj.ErrNotFound) {
		t.Errorf("bob: %v", err)
	}
	a.checkReplay()
}

// TestNPMAccess: each rule reads npm's packages as it does containers, but that
// nobody gets a public one without a token (docs/packages.md#who-may-do-what). An
// npm package and a container of one name are two packages.
func TestNPMAccess(t *testing.T) {
	t.Parallel()
	a := newAccessWorld(t)
	names := []string{"private", "internal", "public", "billed", "granted"}
	for _, kind := range []pkgdomain.Kind{pkgdomain.Container, pkgdomain.NPM} {
		full := func(name string) string { return pkgdomain.Name{Kind: kind, Owner: "acme", Name: name}.String() }
		for _, name := range names {
			from := ""
			if name == "billed" {
				from = "https://github.com/" + world.RepoBilling
			}
			if kind == pkgdomain.NPM {
				a.do(world.Owner, pkgtest.NPM(full(name), "1.0.0", from, "a", "latest", "rc"))
				continue
			}
			a.do(world.Owner, pkgtest.Image(full(name), "rc", map[string]string{"org.opencontainers.image.source": from}))
		}
		a.do(world.Owner, pkgdomain.PackageVisibilityChanged{Kind: kind, Package: full("internal"), Visibility: pkgdomain.Internal})
		a.do(world.Owner, pkgdomain.PackageVisibilityChanged{Kind: kind, Package: full("public"), Visibility: pkgdomain.Public})
		a.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: kind, Package: full("granted"), User: world.Dana, Role: pkgdomain.RoleWrite})
		a.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: kind, Package: full("granted"), Team: world.TeamEng, Role: pkgdomain.RoleRead})
	}
	for _, c := range a.callers() {
		for _, name := range append(names, "missing") {
			want := a.can(c, pkgproj.ViaRegistry, "acme/"+name)
			if c.cred.Viewer == "" && name == "public" {
				want = strings.Replace(want, "ok", "anon", 1)
			}
			if got := a.can(c, pkgproj.ViaRegistry, "@acme/"+name); got != want {
				t.Errorf("%s on @acme/%s: %q, want %q", c.name, name, got, want)
			}
			// REST has no such rule: it takes a credential for either kind.
			if got, want := a.can(c, pkgproj.ViaREST, "@acme/"+name), a.can(c, pkgproj.ViaREST, "acme/"+name); got != want || c.cred.Viewer == "" && got != "anon/anon/anon/anon" {
				t.Errorf("%s on @acme/%s over REST: %q, and %q of a container", c.name, name, got, want)
			}
		}
	}
	page, err := a.reader.Packages(t.Context(), orgproj.Viewer(world.Owner), "acme", pkgproj.PackageQuery{Kind: pkgdomain.NPM, Page: projection.PageArgs{Size: 9}})
	if err != nil || page.Total != len(names) {
		t.Errorf("acme's npm packages: %+v, %v", page, err)
	}
	a.checkReplay()
}
