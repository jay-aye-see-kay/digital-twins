package pkgdomain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestDeletesAndRestores is the rules of deleting and restoring, in one story:
// what each write is refused for as it goes.
func TestDeletesAndRestores(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	w := newWorld(t)
	const kind, web = pkgdomain.Container, "acme/web"
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	try := func(actor string, p write.Payload) (int64, error) {
		wr, err := w.state.Tell(write.Draft{Actor: actor, At: now, Payload: p})
		return wr.Seq, err //nolint:wrapcheck // the check's own, looked at by the test
	}
	do := func(p write.Payload) int64 {
		t.Helper()
		seq, err := try("alice", p)
		if err != nil {
			t.Fatalf("%+v: %v", p, err)
		}
		return seq
	}
	refused := func(actor string, p write.Payload, want error) {
		t.Helper()
		if _, err := try(actor, p); !errors.Is(err, want) {
			t.Errorf("%s %+v: %v, want %v", actor, p, err, want)
		}
	}
	push := func(tag, layer string) (string, pkgdomain.ContainerManifestPushed) {
		p := pkgtest.Image(web, tag, nil, []byte(layer))
		return p.Manifest.Digest.String(), p
	}
	remove := func(version string) pkgdomain.PackageVersionDeleted {
		return pkgdomain.PackageVersionDeleted{Kind: kind, Package: web, Version: version}
	}
	restore := func(version string) pkgdomain.PackageVersionRestored {
		return pkgdomain.PackageVersionRestored{Kind: kind, Package: web, Version: version}
	}
	gone, back := pkgdomain.PackageDeleted{Kind: kind, Package: web}, pkgdomain.PackageRestored{Kind: kind, Package: web}
	one, pushOne := push("1", "one")
	two, pushTwo := push("", "two")
	index := pkgtest.Index(web, "", nil, pushOne)

	refused("alice", gone, write.ErrReference)
	refused("alice", back, write.ErrReference)
	firstID := do(pushOne)
	refused("alice", remove(one), pkgdomain.ErrDeclined) // the only version (K3)
	refused("alice", remove(two), write.ErrReference)
	do(pushTwo)
	refused("alice", remove(one), pkgdomain.ErrDeclined) // the last tagged one (K3)
	refused("bob", remove(two), write.ErrNotAllowed)
	refused("alice", restore(two), pkgdomain.ErrDeclined) // it isn't deleted
	refused("alice", back, pkgdomain.ErrDeclined)
	refused("bob", back, write.ErrNotAllowed)
	do(remove(two)) // an untagged one goes while the tags stay
	refused("alice", remove(two), write.ErrReference)
	refused("bob", restore(two), write.ErrNotAllowed)
	do(restore(two))

	// Its tag taken meanwhile, a version can't be restored (K32), nor once its
	// digest is a version again; an index can't name it until then.
	pushTwo.Tag = "2"
	do(pushTwo)
	do(remove(one))
	refused("alice", index, pkgdomain.ErrManifestUnknown)
	pushTwo.Tag = "1"
	do(pushTwo)
	refused("alice", restore(one), pkgdomain.ErrDeclined)
	pushOne.Tag = "again"
	secondID := do(pushOne)
	refused("alice", restore(one), pkgdomain.ErrDeclined)
	do(remove(one))
	refused("alice", restore(one), write.ErrInvalid) // two have the name
	byID := restore(one)
	byID.VersionID = 1
	refused("alice", byID, write.ErrReference)
	byID.VersionID = firstID
	refused("alice", byID, pkgdomain.ErrDeclined) // the tag it had
	byID.VersionID = secondID
	do(byID)

	// More than 5,000 downloads keep what is public.
	downloads := func(n int64) pkgdomain.PackageDownloadsRecorded {
		return pkgdomain.PackageDownloadsRecorded{Kind: kind, Package: web, Version: two, Downloads: n}
	}
	count := func(n int64) {
		t.Helper()
		if _, err := try(orgdomain.HarnessActor, downloads(n)); err != nil {
			t.Fatal(err)
		}
	}
	refused("alice", downloads(1), write.ErrNotAllowed)
	count(5000)
	refused(orgdomain.HarnessActor, downloads(5000), write.ErrInvalid)
	do(pkgdomain.PackageVisibilityChanged{Kind: kind, Package: web, Visibility: pkgdomain.Public})
	do(remove(two))
	do(restore(two))
	count(5001)
	refused("alice", remove(two), pkgdomain.ErrDeclined)
	refused("alice", gone, pkgdomain.ErrDeclined)
	do(remove(one)) // another version isn't kept by it

	// The last second of the 30 days, and the next.
	now = now.Add(pkgdomain.RestoreWindow)
	do(byID)
	do(remove(one))
	now = now.Add(pkgdomain.RestoreWindow + time.Second)
	refused("alice", byID, pkgdomain.ErrDeclined)
}

// TestPackageNamesAreFreed: a deleted package's name is anybody's who may
// publish there, and a restore needs it back.
func TestPackageNamesAreFreed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const kind, web = pkgdomain.Container, "acme/web"
	gone, back := pkgdomain.PackageDeleted{Kind: kind, Package: web}, pkgdomain.PackageRestored{Kind: kind, Package: web}
	refused := func(actor string, p write.Payload, want error) {
		t.Helper()
		if err := w.try(actor, p); !errors.Is(err, want) {
			t.Errorf("%s %+v: %v, want %v", actor, p, err, want)
		}
	}
	first := pkgtest.Image(web, "1", nil)
	w.do("alice", first)
	w.do("alice", gone)
	refused("alice", pkgdomain.PackageVisibilityChanged{Kind: kind, Package: web, Visibility: pkgdomain.Public}, write.ErrReference)
	refused("bob", back, write.ErrNotAllowed) // alice's, though bob may take the name
	w.do("alice", back)
	w.do("alice", gone)

	w.do("bob", pkgtest.Image(web, "2", nil, []byte("bob's")))
	refused("alice", back, pkgdomain.ErrDeclined) // taken
	refused("alice", pkgdomain.PackageVersionRestored{Kind: kind, Package: web, Version: first.Manifest.Digest.String()}, write.ErrReference)
	w.do("bob", gone)
	refused("alice", back, pkgdomain.ErrDeclined) // which of the two (K31)
}
