package container_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestADeletedVersionIsGone from the registry, by its digest, its tags and the
// blobs only it named, and a restore brings all of it back.
func TestADeletedVersionIsGone(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	bearer := f.signIn("owen-packages", scope(world.PackageServer, "pull"))
	v2 := "/v2/" + world.PackageServer
	digest := f.with(bearer, http.MethodGet, v2+"/manifests/latest").header.Get("Docker-Content-Digest")
	layer := v2 + "/blobs/" + latestLayer(f)
	paths := []string{v2 + "/manifests/latest", v2 + "/manifests/1.1", v2 + "/manifests/" + digest, layer}
	ask := func(when string, want int) {
		t.Helper()
		for _, path := range paths {
			if a := f.with(bearer, http.MethodHead, path); a.status != want {
				t.Errorf("%s: %s: %s", when, path, a)
			}
		}
		tags := f.with(bearer, http.MethodGet, v2+"/tags/list")
		if tags.status != http.StatusOK || strings.Contains(tags.body, "latest") != (want == http.StatusOK) || !strings.Contains(tags.body, `"1.0"`) {
			t.Errorf("%s: %s", when, tags)
		}
	}
	ask("before", http.StatusOK)
	f.do(world.Owner, pkgdomain.PackageVersionDeleted{Kind: pkgdomain.Container, Package: world.PackageServer, Version: digest})
	ask("deleted", http.StatusNotFound)
	f.do(world.Owner, pkgdomain.PackageVersionRestored{Kind: pkgdomain.Container, Package: world.PackageServer, Version: digest})
	ask("restored", http.StatusOK)
}

// TestADeletedPackagesNameIsFree: to whoever may publish there it is a new
// package's, and to anybody else it was never there.
func TestADeletedPackagesNameIsFree(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	pulls := f.signIn("dana-packages", scope(world.PackageSigner, "pull"))
	m := f.with(pulls, http.MethodGet, manifest(world.PackageSigner))
	if m.status != http.StatusOK {
		t.Fatal(m)
	}
	f.do(world.Owner, pkgdomain.PackageDeleted{Kind: pkgdomain.Container, Package: world.PackageSigner})
	if a, missing := f.with(pulls, http.MethodGet, manifest(world.PackageSigner)), f.ask("dana-packages", scope(world.Org+"/nothing", "pull")); a.status != http.StatusForbidden || a.body != missing.body {
		t.Errorf("a deleted package %s, and one that never was %s", a, missing)
	}
	// Its blobs aren't dana's to name without bringing them.
	bearer := f.signIn("dana-packages", scope(world.PackageSigner, "pull,push"))
	if a := f.putBytes(bearer, world.PackageSigner, "1.0", m.header.Get("Content-Type"), []byte(m.body)); a.status != http.StatusBadRequest || a.body != saysNotThere {
		t.Errorf("its manifest alone: %s", a)
	}
	pushed := false
	for _, ev := range slices.Concat(twintest.Told(t, world.StoryPackages), f.twin.EventsAfter(0)) {
		if p, ok := ev.Payload.(pkgdomain.ContainerManifestPushed); ok && p.Package == world.PackageSigner && !pushed {
			for _, b := range p.Layers {
				at := "/v2/" + world.PackageSigner + "/blobs/uploads/"
				if a := f.put(bearer, http.MethodPost, at, "", ""); a.status != http.StatusAccepted {
					t.Fatal(a)
				} else if a = f.put(bearer, http.MethodPut, ending(a.header.Get("Location"), b.Digest), string(b.Data), ""); a.status != http.StatusCreated {
					t.Fatal(a)
				}
			}
			pushed = true
		}
	}
	if a := f.putBytes(bearer, world.PackageSigner, "1.0", m.header.Get("Content-Type"), []byte(m.body)); a.status != http.StatusCreated {
		t.Errorf("another package of the name: %s", a)
	}
	if a := f.ask("owen-packages", scope(world.PackageSigner, "pull")); a.status != http.StatusOK {
		t.Errorf("the organisation's owner: %s", a)
	}
}
